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

// Package nextcloud is a small client for the Nextcloud APIs the provider
// uses: OCS (provisioning, apps, app config, sharing, capabilities) and
// WebDAV for folders.
package nextcloud

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Options configure a Client. Password is a secret: never log it.
type Options struct {
	URL                string
	Username           string
	Password           string
	InsecureSkipVerify bool
	UserAgent          string
	HTTPClient         *http.Client
}

// Client talks to one Nextcloud as one user.
type Client struct {
	base     *url.URL
	username string
	password string
	ua       string
	http     *http.Client
}

// New returns a client for o.URL.
func New(o Options) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(o.URL, "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return nil, fmt.Errorf("nextcloud url %q: want http(s)://host[/path]", o.URL)
	}
	hc := o.HTTPClient
	if hc == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		if o.InsecureSkipVerify {
			tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // opt-in for test instances
		}
		hc = &http.Client{Transport: tr, Timeout: 2 * time.Minute}
	}
	ua := o.UserAgent
	if ua == "" {
		ua = "terraform-provider-nextcloud"
	}
	return &Client{base: u, username: o.Username, password: o.Password, ua: ua, http: hc}, nil
}

// Username is the user the client acts as.
func (c *Client) Username() string { return c.username }

// APIError is a failed request: the HTTP status, the OCS status code when the
// body was an OCS response, and Nextcloud's message.
type APIError struct {
	Method     string
	Path       string
	StatusCode int
	OCSCode    int
	Message    string
}

func (e *APIError) Error() string {
	msg := fmt.Sprintf("nextcloud %s %s: HTTP %d", e.Method, e.Path, e.StatusCode)
	if e.OCSCode != 0 && e.OCSCode != e.StatusCode {
		msg += fmt.Sprintf(" (OCS %d)", e.OCSCode)
	}
	if e.Message != "" {
		msg += ": " + e.Message
	}
	return msg
}

// IsNotFound reports whether err is a 404 from Nextcloud.
func IsNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && (e.StatusCode == http.StatusNotFound || e.OCSCode == http.StatusNotFound)
}

// OCSCode returns the OCS status code of an APIError, or 0 for any other error.
func OCSCode(err error) int {
	if e, ok := errors.AsType[*APIError](err); ok {
		return e.OCSCode
	}
	return 0
}

type ocsEnvelope struct {
	OCS struct {
		Meta struct {
			Status     string `json:"status"`
			StatusCode int    `json:"statuscode"`
			Message    string `json:"message"`
		} `json:"meta"`
		Data json.RawMessage `json:"data"`
	} `json:"ocs"`
}

// ocs calls an OCS v2 endpoint (path relative to /ocs/v2.php) and decodes
// data into out when out is not nil. form is sent as the body for POST, PUT
// and DELETE, and as the query for GET.
func (c *Client) ocs(ctx context.Context, method, path string, form url.Values, out any) error {
	q := url.Values{"format": {"json"}}
	var body io.Reader
	if method == http.MethodGet {
		maps.Copy(q, form)
	} else if form != nil {
		body = strings.NewReader(form.Encode())
	}
	// path is already escaped segment by segment (see seg).
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+"/ocs/v2.php"+path+"?"+q.Encode(), body)
	if err != nil {
		return err
	}
	req.Header.Set("OCS-APIRequest", "true")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	b, status, err := c.send(req)
	if err != nil {
		return err
	}
	var env ocsEnvelope
	if jerr := json.Unmarshal(b, &env); jerr != nil || env.OCS.Meta.StatusCode == 0 {
		if status >= 300 {
			return &APIError{Method: method, Path: path, StatusCode: status, Message: clip(string(b))}
		}
		return fmt.Errorf("nextcloud %s %s: not an OCS response (HTTP %d)", method, path, status)
	}
	meta := env.OCS.Meta
	if status >= 300 || (meta.StatusCode != 100 && meta.StatusCode != 200) {
		return &APIError{Method: method, Path: path, StatusCode: status, OCSCode: meta.StatusCode, Message: meta.Message}
	}
	if out == nil || len(env.OCS.Data) == 0 {
		return nil
	}
	if err := json.Unmarshal(env.OCS.Data, out); err != nil {
		return fmt.Errorf("nextcloud %s %s: decode: %w", method, path, err)
	}
	return nil
}

// dav sends a WebDAV request for the client user's files.
func (c *Client) dav(ctx context.Context, method, p string, header http.Header) (int, []byte, error) {
	u := c.base.JoinPath("remote.php", "dav", "files", c.username)
	u = u.JoinPath(strings.Split(strings.Trim(p, "/"), "/")...)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), nil)
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(req.Header, header)
	b, status, err := c.send(req)
	return status, b, err
}

// retryDelays are the waits before each retry of a request that failed
// with a transient status (see retryable).
var retryDelays = []time.Duration{time.Second, 3 * time.Second, 8 * time.Second}

// retryable reports whether status means the server did not act on the
// request, so sending it again is safe. Nextcloud answers 423 while a file
// lock is held and 503 in maintenance mode or under load; 502 and 504 come
// from proxies and may hide a request that ran, so only idempotent methods
// retry them.
func retryable(method string, status int) bool {
	switch status {
	case http.StatusLocked, http.StatusTooManyRequests, http.StatusServiceUnavailable:
		return true
	case http.StatusBadGateway, http.StatusGatewayTimeout:
		return method != http.MethodPost
	}
	return false
}

func (c *Client) send(req *http.Request) ([]byte, int, error) {
	req.SetBasicAuth(c.username, c.password)
	req.Header.Set("User-Agent", c.ua)
	for attempt := 0; ; attempt++ {
		b, status, err := c.do(req)
		if err != nil || attempt == len(retryDelays) || !retryable(req.Method, status) {
			return b, status, err
		}
		select {
		case <-req.Context().Done():
			return b, status, nil
		case <-time.After(retryDelays[attempt]):
		}
		if req.GetBody != nil {
			if req.Body, err = req.GetBody(); err != nil {
				return nil, 0, err
			}
		}
	}
}

func (c *Client) do(req *http.Request) ([]byte, int, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("nextcloud %s %s: %w", req.Method, req.URL.Path, scrub(err, c.password))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, 0, err
	}
	return b, resp.StatusCode, nil
}

// scrub removes the password from an error, in case a URL carried it.
func scrub(err error, secret string) error {
	if secret == "" || !strings.Contains(err.Error(), secret) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), secret, "[redacted]"))
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		return s[:300] + "..."
	}
	return s
}

// seg escapes one path segment (user and group IDs may contain spaces, @ and dots).
func seg(s string) string { return url.PathEscape(s) }
