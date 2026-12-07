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
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// User is a Nextcloud account as the provisioning API returns it.
type User struct {
	ID          string   `json:"id"`
	Enabled     bool     `json:"enabled"`
	Email       string   `json:"email"`
	DisplayName string   `json:"displayname"`
	Language    string   `json:"language"`
	Groups      []string `json:"groups"`
	Quota       Quota    `json:"quota"`
	Backend     string   `json:"backend"`
}

// Quota is a user's storage quota. Bytes is -3 when unlimited ("none").
type Quota struct {
	Bytes int64 `json:"-"`
	Used  int64 `json:"-"`
}

// UnmarshalJSON reads {"quota": <bytes or "none">, "used": <bytes>}; Nextcloud
// sends numbers, strings or an empty array depending on the state.
func (q *Quota) UnmarshalJSON(b []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil // [] for a user who never logged in
	}
	q.Bytes = number(raw["quota"], Unlimited)
	q.Used = number(raw["used"], 0)
	return nil
}

// Unlimited is the quota bytes Nextcloud reports for "none".
const Unlimited = -3

func number(b json.RawMessage, def int64) int64 {
	var n json.Number
	if json.Unmarshal(b, &n) == nil {
		if v, err := n.Int64(); err == nil {
			return v
		}
		if f, err := n.Float64(); err == nil {
			return int64(f)
		}
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil {
			return v
		}
	}
	return def
}

// UserCreate is the body of a new user. Password may be empty when Email is
// set: Nextcloud then mails a link to set one.
type UserCreate struct {
	ID          string
	Password    string
	DisplayName string
	Email       string
	Groups      []string
	Quota       string
	Language    string
}

// GetUser calls GET /cloud/users/{id}.
func (c *Client) GetUser(ctx context.Context, id string) (*User, error) {
	var u User
	if err := c.ocs(ctx, http.MethodGet, "/cloud/users/"+seg(id), nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// CreateUser calls POST /cloud/users.
func (c *Client) CreateUser(ctx context.Context, u UserCreate) error {
	f := url.Values{"userid": {u.ID}}
	set(f, "password", u.Password)
	set(f, "displayName", u.DisplayName)
	set(f, "email", u.Email)
	set(f, "quota", u.Quota)
	set(f, "language", u.Language)
	for _, g := range u.Groups {
		f.Add("groups[]", g)
	}
	return c.ocs(ctx, http.MethodPost, "/cloud/users", f, nil)
}

// UpdateUser calls PUT /cloud/users/{id} for one field: email, displayname,
// quota, language or password.
func (c *Client) UpdateUser(ctx context.Context, id, key, value string) error {
	return c.ocs(ctx, http.MethodPut, "/cloud/users/"+seg(id), url.Values{"key": {key}, "value": {value}}, nil)
}

// SetUserEnabled calls PUT /cloud/users/{id}/enable or /disable.
func (c *Client) SetUserEnabled(ctx context.Context, id string, enabled bool) error {
	action := "disable"
	if enabled {
		action = "enable"
	}
	return c.ocs(ctx, http.MethodPut, "/cloud/users/"+seg(id)+"/"+action, url.Values{}, nil)
}

// DeleteUser calls DELETE /cloud/users/{id}.
func (c *Client) DeleteUser(ctx context.Context, id string) error {
	return c.ocs(ctx, http.MethodDelete, "/cloud/users/"+seg(id), nil, nil)
}

// ResendWelcome calls POST /cloud/users/{id}/welcome, which mails the user
// the new-account message. The user needs an e-mail address.
func (c *Client) ResendWelcome(ctx context.Context, id string) error {
	return c.ocs(ctx, http.MethodPost, "/cloud/users/"+seg(id)+"/welcome", url.Values{}, nil)
}

// AddUserToGroup calls POST /cloud/users/{id}/groups.
func (c *Client) AddUserToGroup(ctx context.Context, id, group string) error {
	return c.ocs(ctx, http.MethodPost, "/cloud/users/"+seg(id)+"/groups", url.Values{"groupid": {group}}, nil)
}

// RemoveUserFromGroup calls DELETE /cloud/users/{id}/groups.
func (c *Client) RemoveUserFromGroup(ctx context.Context, id, group string) error {
	return c.ocs(ctx, http.MethodDelete, "/cloud/users/"+seg(id)+"/groups", url.Values{"groupid": {group}}, nil)
}

// Group is a Nextcloud group.
type Group struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayname"`
	UserCount   int64  `json:"usercount"`
}

// GetGroup finds a group by ID through GET /cloud/groups/details, which is
// the only endpoint that returns the display name.
func (c *Client) GetGroup(ctx context.Context, id string) (*Group, error) {
	for offset := 0; ; offset += 100 {
		var out struct {
			Groups []Group `json:"groups"`
		}
		q := url.Values{"search": {id}, "limit": {"100"}, "offset": {strconv.Itoa(offset)}}
		if err := c.ocs(ctx, http.MethodGet, "/cloud/groups/details", q, &out); err != nil {
			return nil, err
		}
		for _, g := range out.Groups {
			if g.ID == id {
				return &g, nil
			}
		}
		if len(out.Groups) < 100 {
			return nil, &APIError{Method: http.MethodGet, Path: "/cloud/groups/details", StatusCode: http.StatusNotFound,
				Message: fmt.Sprintf("group %q not found", id)}
		}
	}
}

// CreateGroup calls POST /cloud/groups.
func (c *Client) CreateGroup(ctx context.Context, id, displayName string) error {
	f := url.Values{"groupid": {id}}
	set(f, "displayname", displayName)
	return c.ocs(ctx, http.MethodPost, "/cloud/groups", f, nil)
}

// SetGroupDisplayName calls PUT /cloud/groups/{id}.
func (c *Client) SetGroupDisplayName(ctx context.Context, id, displayName string) error {
	return c.ocs(ctx, http.MethodPut, "/cloud/groups/"+seg(id), url.Values{"key": {"displayname"}, "value": {displayName}}, nil)
}

// DeleteGroup calls DELETE /cloud/groups/{id}.
func (c *Client) DeleteGroup(ctx context.Context, id string) error {
	return c.ocs(ctx, http.MethodDelete, "/cloud/groups/"+seg(id), nil, nil)
}

func set(f url.Values, k, v string) {
	if v != "" {
		f.Set(k, v)
	}
}
