/*
Copyright 2026 Oreon IT.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package nextcloud

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(Options{URL: srv.URL, Username: "admin", Password: "s3cret-test"})
	if err != nil {
		t.Fatal(err)
	}
	old := retryDelays
	retryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { retryDelays = old })
	return c
}

func ocsReply(w http.ResponseWriter, status, code int, data string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"x","statuscode":`+strconv.Itoa(code)+`,"message":"m"},"data":`+data+`}}`)
}

func TestRetryTransient(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("OCS-APIRequest") != "true" {
			t.Error("missing OCS-APIRequest header")
		}
		body, _ := io.ReadAll(r.Body)
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if !strings.Contains(string(body), "groupid=dev") {
			t.Errorf("retried body = %q", body)
		}
		ocsReply(w, 200, 200, `[]`)
	})
	if err := c.CreateGroup(context.Background(), "dev", ""); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 {
		t.Errorf("calls = %d, want 2", calls.Load())
	}
}

func TestNoRetryForPostOnGatewayTimeout(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusGatewayTimeout)
	})
	if err := c.CreateGroup(context.Background(), "dev", ""); err == nil {
		t.Fatal("want an error")
	}
	if calls.Load() != 1 {
		t.Errorf("calls = %d, want 1", calls.Load())
	}
}

func TestErrorsAndNotFound(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		ocsReply(w, 404, 404, `[]`)
	})
	_, err := c.GetUser(context.Background(), "nobody")
	if !IsNotFound(err) {
		t.Fatalf("IsNotFound(%v) = false", err)
	}
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.OCSCode != 404 {
		t.Errorf("err = %#v", err)
	}
	if strings.Contains(err.Error(), "s3cret-test") {
		t.Error("password in error")
	}
}

func TestShareJSON(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		ocsReply(w, 200, 200, `[{"id":"7","share_type":3,"path":"/A","permissions":17,`+
			`"expiration":"2027-01-31 00:00:00","password":"redacted","token":"tok","url":"https://x/s/tok"}]`)
	})
	s, err := c.GetShare(context.Background(), "7")
	if err != nil {
		t.Fatal(err)
	}
	if s.ID != "7" || !s.HasPassword || s.Permissions != 17 || s.Token != "tok" {
		t.Errorf("share = %+v", s)
	}
}

func TestQuotaJSON(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, _ *http.Request) {
		ocsReply(w, 200, 100, `{"id":"a","enabled":true,"quota":{"quota":"none","used":12}}`)
	})
	u, err := c.GetUser(context.Background(), "a")
	if err != nil {
		t.Fatal(err)
	}
	if u.Quota.Bytes != Unlimited || u.Quota.Used != 12 {
		t.Errorf("quota = %+v", u.Quota)
	}
}
