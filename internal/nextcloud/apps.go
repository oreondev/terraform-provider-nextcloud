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
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// EnabledApps calls GET /cloud/apps?filter=enabled.
func (c *Client) EnabledApps(ctx context.Context) ([]string, error) {
	var out struct {
		Apps []string `json:"apps"`
	}
	if err := c.ocs(ctx, http.MethodGet, "/cloud/apps", url.Values{"filter": {"enabled"}}, &out); err != nil {
		return nil, err
	}
	return out.Apps, nil
}

// AppEnabled reports whether app is installed and enabled.
func (c *Client) AppEnabled(ctx context.Context, app string) (bool, error) {
	apps, err := c.EnabledApps(ctx)
	if err != nil {
		return false, err
	}
	return slices.Contains(apps, app), nil
}

// AppInfo calls GET /cloud/apps/{id}; it fails with 404 for an app that is
// not installed.
func (c *Client) AppInfo(ctx context.Context, app string) (map[string]any, error) {
	var out map[string]any
	if err := c.ocs(ctx, http.MethodGet, "/cloud/apps/"+seg(app), nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// EnableApp calls POST /cloud/apps/{id}.
func (c *Client) EnableApp(ctx context.Context, app string) error {
	return c.ocs(ctx, http.MethodPost, "/cloud/apps/"+seg(app), url.Values{}, nil)
}

// DisableApp calls DELETE /cloud/apps/{id}.
func (c *Client) DisableApp(ctx context.Context, app string) error {
	return c.ocs(ctx, http.MethodDelete, "/cloud/apps/"+seg(app), nil, nil)
}

func appConfigPath(app, key string) string {
	return "/apps/provisioning_api/api/v1/config/apps/" + seg(app) + "/" + seg(key)
}

// GetAppConfig reads one app config value. ok is false when the key is not set.
func (c *Client) GetAppConfig(ctx context.Context, app, key string) (value string, ok bool, err error) {
	// The value endpoint answers "" for a missing key, so check the key list.
	var keys struct {
		Data []string `json:"data"`
	}
	if err := c.ocs(ctx, http.MethodGet, "/apps/provisioning_api/api/v1/config/apps/"+seg(app), nil, &keys); err != nil {
		return "", false, err
	}
	if !slices.Contains(keys.Data, key) {
		return "", false, nil
	}
	var out struct {
		Data any `json:"data"`
	}
	if err := c.ocs(ctx, http.MethodGet, appConfigPath(app, key), nil, &out); err != nil {
		return "", false, err
	}
	switch v := out.Data.(type) {
	case string:
		return v, true, nil
	case nil:
		return "", true, nil
	default:
		b, _ := json.Marshal(v)
		return string(b), true, nil
	}
}

// SetAppConfig calls POST on the app config value.
func (c *Client) SetAppConfig(ctx context.Context, app, key, value string) error {
	return c.ocs(ctx, http.MethodPost, appConfigPath(app, key), url.Values{"value": {value}}, nil)
}

// DeleteAppConfig calls DELETE on the app config value.
func (c *Client) DeleteAppConfig(ctx context.Context, app, key string) error {
	return c.ocs(ctx, http.MethodDelete, appConfigPath(app, key), nil, nil)
}

// Server describes the instance.
type Server struct {
	Version struct {
		Major   int    `json:"major"`
		Minor   int    `json:"minor"`
		Micro   int    `json:"micro"`
		String  string `json:"string"`
		Edition string `json:"edition"`
	} `json:"version"`
	Capabilities map[string]any `json:"capabilities"`
}

// Capabilities calls GET /cloud/capabilities.
func (c *Client) Capabilities(ctx context.Context) (*Server, error) {
	var s Server
	if err := c.ocs(ctx, http.MethodGet, "/cloud/capabilities", nil, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// Share types of the sharing API.
const (
	ShareUser  = 0
	ShareGroup = 1
	ShareLink  = 3
	ShareEmail = 4
)

// Share is one share as the sharing API returns it.
type Share struct {
	ID          string `json:"id"`
	ShareType   int    `json:"share_type"`
	Path        string `json:"path"`
	ShareWith   string `json:"share_with"`
	Permissions int    `json:"permissions"`
	Expiration  string `json:"expiration"`
	Note        string `json:"note"`
	Label       string `json:"label"`
	Token       string `json:"token"`
	URL         string `json:"url"`
	ItemType    string `json:"item_type"`
	HasPassword bool   `json:"-"`
}

// UnmarshalJSON accepts the id as a number or a string and reads password.
func (s *Share) UnmarshalJSON(b []byte) error {
	type plain Share
	var aux struct {
		plain
		ID       json.RawMessage `json:"id"`
		Password any             `json:"password"`
	}
	if err := json.Unmarshal(b, &aux); err != nil {
		return err
	}
	*s = Share(aux.plain)
	s.ID = string(json.RawMessage(trimQuotes(aux.ID)))
	if p, ok := aux.Password.(string); ok && p != "" {
		s.HasPassword = true
	}
	return nil
}

func trimQuotes(b []byte) []byte {
	if len(b) >= 2 && b[0] == '"' && b[len(b)-1] == '"' {
		return b[1 : len(b)-1]
	}
	return b
}

// ShareCreate is a new share. Expiration is YYYY-MM-DD.
type ShareCreate struct {
	Path        string
	ShareType   int
	ShareWith   string
	Permissions int
	Password    string
	Expiration  string
	Note        string
	Label       string
}

const sharesPath = "/apps/files_sharing/api/v1/shares"

// CreateShare calls POST /shares.
func (c *Client) CreateShare(ctx context.Context, s ShareCreate) (*Share, error) {
	f := url.Values{"path": {s.Path}, "shareType": {strconv.Itoa(s.ShareType)}}
	set(f, "shareWith", s.ShareWith)
	if s.Permissions != 0 {
		f.Set("permissions", strconv.Itoa(s.Permissions))
	}
	set(f, "password", s.Password)
	set(f, "expireDate", s.Expiration)
	set(f, "note", s.Note)
	set(f, "label", s.Label)
	var out Share
	if err := c.ocs(ctx, http.MethodPost, sharesPath, f, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetShare calls GET /shares/{id}.
func (c *Client) GetShare(ctx context.Context, id string) (*Share, error) {
	var out []Share
	if err := c.ocs(ctx, http.MethodGet, sharesPath+"/"+seg(id), nil, &out); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, &APIError{Method: http.MethodGet, Path: sharesPath + "/" + id, StatusCode: http.StatusNotFound,
			Message: "share not found"}
	}
	return &out[0], nil
}

// UpdateShare calls PUT /shares/{id} with one or more of permissions,
// password, expireDate, note and label.
func (c *Client) UpdateShare(ctx context.Context, id string, f url.Values) (*Share, error) {
	var out Share
	if err := c.ocs(ctx, http.MethodPut, sharesPath+"/"+seg(id), f, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteShare calls DELETE /shares/{id}.
func (c *Client) DeleteShare(ctx context.Context, id string) error {
	return c.ocs(ctx, http.MethodDelete, sharesPath+"/"+seg(id), nil, nil)
}

// FolderExists reports whether path is a folder in the client user's files.
func (c *Client) FolderExists(ctx context.Context, path string) (bool, error) {
	status, _, err := c.dav(ctx, "PROPFIND", path, http.Header{"Depth": {"0"}})
	switch {
	case err != nil:
		return false, err
	case status == http.StatusMultiStatus:
		return true, nil // a file of that name also answers 207; MKCOL then fails
	case status == http.StatusNotFound:
		return false, nil
	default:
		return false, &APIError{Method: "PROPFIND", Path: path, StatusCode: status}
	}
}

// FolderEntries returns the number of files and folders directly in path.
func (c *Client) FolderEntries(ctx context.Context, path string) (int, error) {
	status, b, err := c.dav(ctx, "PROPFIND", path, http.Header{"Depth": {"1"}})
	if err != nil {
		return 0, err
	}
	if status != http.StatusMultiStatus {
		return 0, &APIError{Method: "PROPFIND", Path: path, StatusCode: status, Message: davMessage(b)}
	}
	return max(strings.Count(string(b), "<d:response>")-1, 0), nil
}

// CreateFolder creates path and any missing parents in the client user's files.
func (c *Client) CreateFolder(ctx context.Context, path string) error {
	parts := splitPath(path)
	for i := range parts {
		p := joinPath(parts[:i+1])
		status, b, err := c.dav(ctx, "MKCOL", p, nil)
		if err != nil {
			return err
		}
		// 405: it exists already.
		if status != http.StatusCreated && status != http.StatusMethodNotAllowed {
			return &APIError{Method: "MKCOL", Path: p, StatusCode: status, Message: davMessage(b)}
		}
	}
	return nil
}

// DeleteFolder deletes path (into the trash bin when the app is enabled).
func (c *Client) DeleteFolder(ctx context.Context, path string) error {
	status, b, err := c.dav(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return err
	}
	if status != http.StatusNoContent && status != http.StatusNotFound {
		return &APIError{Method: http.MethodDelete, Path: path, StatusCode: status, Message: davMessage(b)}
	}
	return nil
}

func davMessage(b []byte) string {
	const open, closeTag = "<s:message>", "</s:message>"
	s := string(b)
	if i := strings.Index(s, open); i >= 0 {
		if j := strings.Index(s[i:], closeTag); j >= 0 {
			return s[i+len(open) : i+j]
		}
	}
	return clip(s)
}

// splitPath returns the non-empty segments of p.
func splitPath(p string) []string {
	return slices.DeleteFunc(strings.Split(p, "/"), func(s string) bool { return s == "" })
}

func joinPath(parts []string) string { return "/" + strings.Join(parts, "/") }
