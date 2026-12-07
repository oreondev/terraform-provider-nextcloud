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

package provider

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

// validate runs ValidateResourceConfig for typeName with the given
// attributes set and every other attribute null, and returns the error
// summaries and details.
func validate(t *testing.T, typeName string, attrs map[string]tftypes.Value, writeOnlyOK bool) string {
	t.Helper()
	ctx := context.Background()
	srv := providerserver.NewProtocol6(New("test")())()
	sch, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	typ := sch.ResourceSchemas[typeName].ValueType().(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	for name, v := range attrs {
		if _, ok := vals[name]; !ok {
			t.Fatalf("%s has no attribute %s", typeName, name)
		}
		vals[name] = v
	}
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, vals))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.ValidateResourceConfig(ctx, &tfprotov6.ValidateResourceConfigRequest{
		TypeName: typeName, Config: &dv,
		ClientCapabilities: &tfprotov6.ValidateResourceConfigClientCapabilities{WriteOnlyAttributesAllowed: writeOnlyOK},
	})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range resp.Diagnostics {
		if d.Severity == tfprotov6.DiagnosticSeverityError {
			out = append(out, d.Summary+": "+d.Detail)
		}
	}
	return strings.Join(out, "\n")
}

func str(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
func num(n int64) tftypes.Value  { return tftypes.NewValue(tftypes.Number, n) }

func TestUserPasswordValidation(t *testing.T) {
	for _, c := range []struct {
		name        string
		attrs       map[string]tftypes.Value
		writeOnlyOK bool
		want        string // substring of the errors; "" means valid
	}{
		{"password only", map[string]tftypes.Value{"password": str("a")}, true, ""},
		{"password_wo only", map[string]tftypes.Value{"password_wo": str("a")}, true, ""},
		{"password_wo with version", map[string]tftypes.Value{"password_wo": str("a"), "password_wo_version": num(2)}, true, ""},
		{"both passwords", map[string]tftypes.Value{"password": str("a"), "password_wo": str("b")}, true, "password_wo"},
		{"version without password_wo", map[string]tftypes.Value{"password_wo_version": num(1)}, true, "password_wo"},
		{"old Terraform", map[string]tftypes.Value{"password_wo": str("a")}, false, "rite-only"},
	} {
		t.Run(c.name, func(t *testing.T) {
			attrs := map[string]tftypes.Value{"user_id": str("jane")}
			maps.Copy(attrs, c.attrs)
			got := validate(t, "nextcloud_user", attrs, c.writeOnlyOK)
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Errorf("errors = %q, want %q", got, c.want)
			}
		})
	}
}

func TestSharePasswordValidation(t *testing.T) {
	for _, c := range []struct {
		name  string
		attrs map[string]tftypes.Value
		want  string
	}{
		{"link with password_wo", map[string]tftypes.Value{"share_type": str("link"), "password_wo": str("a"),
			"password_wo_version": num(1)}, ""},
		{"link with both", map[string]tftypes.Value{"share_type": str("link"), "password_wo": str("a"),
			"password": str("b")}, "password_wo"},
		{"group with password_wo", map[string]tftypes.Value{"share_type": str("group"), "share_with": str("g"),
			"password_wo": str("a")}, "only link and email shares have a password"},
		{"version without password_wo", map[string]tftypes.Value{"share_type": str("link"),
			"password_wo_version": num(1)}, "password_wo"},
	} {
		t.Run(c.name, func(t *testing.T) {
			attrs := map[string]tftypes.Value{"path": str("/x")}
			maps.Copy(attrs, c.attrs)
			got := validate(t, "nextcloud_share", attrs, true)
			if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
				t.Errorf("errors = %q, want %q", got, c.want)
			}
		})
	}
}

func TestShareSecretsSensitive(t *testing.T) {
	srv := providerserver.NewProtocol6(New("test")())()
	sch, err := srv.GetProviderSchema(context.Background(), &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range sch.ResourceSchemas["nextcloud_share"].Block.Attributes {
		if (a.Name == "token" || a.Name == "url") && !a.Sensitive {
			t.Errorf("%s is not sensitive", a.Name)
		}
		if a.Name == "password_wo" && !a.WriteOnly {
			t.Error("password_wo is not write-only")
		}
	}
}

// fakeUsers is a provisioning API that holds accounts in memory. failCreate
// makes POST /cloud/users write the account and then answer OCS 101, as
// Nextcloud does when a post-create listener fails.
type fakeUsers struct {
	mu         sync.Mutex
	users      map[string]url.Values
	failCreate bool
	keepUser   bool // with failCreate: whether the account stays
	posts      int
	updates    []string
}

func (f *fakeUsers) client(t *testing.T) *nextcloud.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	c, err := nextcloud.New(nextcloud.Options{URL: srv.URL, Username: "admin", Password: "x"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (f *fakeUsers) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	reply := func(status, code int, data string) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, `{"ocs":{"meta":{"status":"x","statuscode":`+strconv.Itoa(code)+
			`,"message":"Bad request"},"data":`+data+`}}`)
	}
	_ = r.ParseForm()
	rest := strings.TrimPrefix(r.URL.Path, "/ocs/v2.php/cloud/users")
	id, sub, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	switch {
	case r.Method == http.MethodGet && id != "":
		if _, ok := f.users[id]; !ok {
			reply(404, 404, `[]`)
			return
		}
		reply(200, 200, `{"id":"`+id+`","enabled":true}`)
	case r.Method == http.MethodPost && rest == "":
		f.posts++
		uid := r.PostForm.Get("userid")
		if _, ok := f.users[uid]; ok {
			reply(400, 102, `[]`)
			return
		}
		if f.failCreate {
			if f.keepUser {
				f.users[uid] = url.Values{}
			}
			reply(400, 101, `[]`)
			return
		}
		f.users[uid] = r.PostForm
		reply(200, 200, `{"id":"`+uid+`"}`)
	case r.Method == http.MethodPut && sub == "":
		f.updates = append(f.updates, r.PostForm.Get("key")+"="+r.PostForm.Get("value"))
		reply(200, 200, `[]`)
	case r.Method == http.MethodPost && sub == "groups":
		f.updates = append(f.updates, "group="+r.PostForm.Get("groupid"))
		reply(200, 200, `[]`)
	case r.Method == http.MethodPost && sub == "welcome":
		f.updates = append(f.updates, "welcome")
		reply(200, 200, `[]`)
	default:
		reply(404, 404, `[]`)
	}
}

func TestCreateUser(t *testing.T) {
	ctx := context.Background()
	u := nextcloud.UserCreate{ID: "jane", Password: "pw", DisplayName: "Jane", Email: "j@example.com",
		Quota: "1 GB", Groups: []string{"staff"}}

	t.Run("ok", func(t *testing.T) {
		f := &fakeUsers{users: map[string]url.Values{}}
		if d := createUser(ctx, f.client(t), u); d.HasError() || d.WarningsCount() != 0 {
			t.Fatal(d)
		}
		if f.posts != 1 || len(f.updates) != 0 {
			t.Errorf("posts = %d, updates = %v", f.posts, f.updates)
		}
	})

	t.Run("exists before", func(t *testing.T) {
		f := &fakeUsers{users: map[string]url.Values{"jane": {}}}
		d := createUser(ctx, f.client(t), u)
		if !d.HasError() || !strings.Contains(d.Errors()[0].Detail(), "terraform import '<resource address>' jane") {
			t.Fatal(d)
		}
		if f.posts != 0 {
			t.Errorf("posts = %d, want 0", f.posts)
		}
	})

	t.Run("half created is adopted", func(t *testing.T) {
		f := &fakeUsers{users: map[string]url.Values{}, failCreate: true, keepUser: true}
		d := createUser(ctx, f.client(t), u)
		if d.HasError() || d.WarningsCount() != 1 {
			t.Fatal(d)
		}
		want := []string{"group=staff", "displayname=Jane", "quota=1 GB", "email=j@example.com"}
		if strings.Join(f.updates, ",") != strings.Join(want, ",") {
			t.Errorf("updates = %v, want %v", f.updates, want)
		}
		if f.posts != 1 {
			t.Errorf("posts = %d, want 1 (no retry)", f.posts)
		}
	})

	t.Run("half created without password resends welcome", func(t *testing.T) {
		f := &fakeUsers{users: map[string]url.Values{}, failCreate: true, keepUser: true}
		nu := u
		nu.Password = ""
		if d := createUser(ctx, f.client(t), nu); d.HasError() {
			t.Fatal(d)
		}
		if f.updates[len(f.updates)-1] != "welcome" {
			t.Errorf("updates = %v", f.updates)
		}
	})

	t.Run("real failure", func(t *testing.T) {
		f := &fakeUsers{users: map[string]url.Values{}, failCreate: true}
		d := createUser(ctx, f.client(t), u)
		if !d.HasError() || !strings.Contains(d.Errors()[0].Detail(), "OCS 101") {
			t.Fatal(d)
		}
		if f.posts != 1 || len(f.updates) != 0 {
			t.Errorf("posts = %d, updates = %v", f.posts, f.updates)
		}
	})
}

func TestAmbiguousCreateError(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{errors.New("connection reset"), true},
		{&nextcloud.APIError{StatusCode: 400, OCSCode: 101}, true},
		{&nextcloud.APIError{StatusCode: 500}, true},
		{&nextcloud.APIError{StatusCode: 400, OCSCode: 102}, false},
		{&nextcloud.APIError{StatusCode: 403, OCSCode: 403}, false},
		{&nextcloud.APIError{StatusCode: 400, OCSCode: 107}, false},
	} {
		if got := ambiguousCreateError(c.err); got != c.want {
			t.Errorf("ambiguousCreateError(%v) = %v", c.err, got)
		}
	}
}
