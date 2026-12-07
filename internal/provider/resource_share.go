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
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func newShareResource() resource.Resource { return &shareResource{} }

type shareResource struct{ c *nextcloud.Client }

type shareModel struct {
	ID          types.String `tfsdk:"id"`
	Path        types.String `tfsdk:"path"`
	ShareType   types.String `tfsdk:"share_type"`
	ShareWith   types.String `tfsdk:"share_with"`
	Permissions types.Set    `tfsdk:"permissions"`
	Password    types.String `tfsdk:"password"`
	PasswordWO  types.String `tfsdk:"password_wo"`
	// PasswordWOVersion triggers sending PasswordWO again.
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	Expiration        types.String `tfsdk:"expiration"`
	Note              types.String `tfsdk:"note"`
	Label             types.String `tfsdk:"label"`
	Token             types.String `tfsdk:"token"`
	URL               types.String `tfsdk:"url"`
}

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

var shareTypes = map[string]int{
	"user": nextcloud.ShareUser, "group": nextcloud.ShareGroup,
	"link": nextcloud.ShareLink, "email": nextcloud.ShareEmail,
}

// permissionBits are the sharing API's permission flags, in display order.
var permissionBits = []struct {
	name string
	bit  int
}{{"read", 1}, {"update", 2}, {"create", 4}, {"delete", 8}, {"share", 16}}

// shareBit is the reshare flag. Nextcloud sets it on every link share.
const shareBit = 16

func permissionNames() []string {
	out := make([]string, 0, len(permissionBits))
	for _, p := range permissionBits {
		out = append(out, p.name)
	}
	return out
}

func permissionsToBits(names []string) int {
	n := 0
	for _, p := range permissionBits {
		if slices.Contains(names, p.name) {
			n |= p.bit
		}
	}
	return n
}

func bitsToPermissions(n int) types.Set {
	var out []attr.Value
	for _, p := range permissionBits {
		if n&p.bit != 0 {
			out = append(out, types.StringValue(p.name))
		}
	}
	return types.SetValueMust(types.StringType, out)
}

func (r *shareResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_share"
}

func (r *shareResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A share of a file or folder owned by the provider's user: with a user, a group, " +
			"an e-mail address, or as a public link.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "Share ID."},
			"path": schema.StringAttribute{Required: true, PlanModifiers: replace,
				MarkdownDescription: "Path of the file or folder, such as `/Projects/Website`."},
			"share_type": schema.StringAttribute{Required: true, PlanModifiers: replace,
				Validators:          []validator.String{stringvalidator.OneOf("user", "group", "link", "email")},
				MarkdownDescription: "`user`, `group`, `link` or `email`."},
			"share_with": schema.StringAttribute{Optional: true, PlanModifiers: replace,
				MarkdownDescription: "User ID, group ID or e-mail address. Required unless `share_type` is `link`."},
			"permissions": schema.SetAttribute{ElementType: types.StringType, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				Validators: []validator.Set{setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(permissionNames()...))},
				MarkdownDescription: "Any of `read`, `update`, `create`, `delete` and `share`. Defaults to what " +
					"Nextcloud gives a new share. Nextcloud adds `share` to every link share by itself, so it is " +
					"not shown or managed for links."},
			"password": schema.StringAttribute{Optional: true, Sensitive: true,
				Validators: []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("password_wo"))},
				MarkdownDescription: "Password for a `link` or `email` share. Nextcloud never returns it, so changes " +
					"made outside Terraform are not detected. The value is stored in the Terraform state; prefer " +
					"`password_wo`. Conflicts with `password_wo`."},
			"password_wo": schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true,
				Validators: []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("password"))},
				MarkdownDescription: "Write-only password for a `link` or `email` share: sent to Nextcloud but never " +
					"stored in the plan or state. Set on create, and on update only when `password_wo_version` " +
					"changes. Needs Terraform 1.11 or later. Conflicts with `password`."},
			"password_wo_version": schema.Int64Attribute{Optional: true,
				Validators: []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("password_wo"))},
				MarkdownDescription: "Change this number to send `password_wo` again, for example to rotate the " +
					"link password."},
			"expiration": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				Validators:          []validator.String{stringvalidator.RegexMatches(dateRe, "must be YYYY-MM-DD")},
				MarkdownDescription: "Last day the share works, `YYYY-MM-DD`. The server may enforce a default or maximum."},
			"note": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				MarkdownDescription: "Note shown to the recipient."},
			"label": schema.StringAttribute{Optional: true, Computed: true, Default: stringdefault.StaticString(""),
				MarkdownDescription: "Label of a link share, shown in the owner's sharing list."},
			"token": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				MarkdownDescription: "Link token. Sensitive: anyone with it can open the share."},
			"url": schema.StringAttribute{Computed: true, Sensitive: true, PlanModifiers: keep,
				MarkdownDescription: "Public URL of a link share. Sensitive: anyone with it can open the share, so an " +
					"output that references it needs `sensitive = true`."},
		},
	}
}

func (r *shareResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var m shareModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() || m.ShareType.IsUnknown() || m.ShareWith.IsUnknown() {
		return
	}
	t := m.ShareType.ValueString()
	switch {
	case t == "link" && !m.ShareWith.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("share_with"), "Not used for links", "remove share_with from a link share")
	case t != "link" && m.ShareWith.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("share_with"), "Missing share_with", "a "+t+" share needs share_with")
	case t == "link" && slices.Contains(setStrings(ctx, m.Permissions, &resp.Diagnostics), "share"):
		resp.Diagnostics.AddAttributeError(path.Root("permissions"), "Not managed for links",
			"Nextcloud adds share to every link share; remove it from permissions")
	case (t == "user" || t == "group") && !m.Password.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("password"), "Not supported", "only link and email shares have a password")
	case (t == "user" || t == "group") && !m.PasswordWO.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("password_wo"), "Not supported", "only link and email shares have a password")
	}
}

func (r *shareResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configureResource(req, resp)
}

func (r *shareResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	password := known(plan.Password)
	var wo types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &wo)...)
	if !wo.IsNull() && !wo.IsUnknown() {
		password = wo.ValueString()
	}
	if resp.Diagnostics.HasError() {
		return
	}
	p := cleanPath(plan.Path.ValueString())
	s, err := r.c.CreateShare(ctx, nextcloud.ShareCreate{
		Path:        p,
		ShareType:   shareTypes[plan.ShareType.ValueString()],
		ShareWith:   known(plan.ShareWith),
		Permissions: permissionsToBits(setStrings(ctx, plan.Permissions, &resp.Diagnostics)),
		Password:    password,
		Expiration:  known(plan.Expiration),
		Note:        known(plan.Note),
		Label:       known(plan.Label),
	})
	if err != nil {
		apiError(&resp.Diagnostics, "share "+p, err)
		return
	}
	// Some fields are only taken on update; read back what the server has.
	r.fill(&plan, s)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// fill copies the server's view into m. The password is never returned.
func (r *shareResource) fill(m *shareModel, s *nextcloud.Share) {
	m.ID = types.StringValue(s.ID)
	m.Path = types.StringValue(s.Path)
	for name, n := range shareTypes {
		if n == s.ShareType {
			m.ShareType = types.StringValue(name)
		}
	}
	if s.ShareType != nextcloud.ShareLink {
		m.ShareWith = types.StringValue(s.ShareWith)
	}
	perms := s.Permissions
	if s.ShareType == nextcloud.ShareLink {
		perms &^= shareBit // always set on links
	}
	m.Permissions = bitsToPermissions(perms)
	m.Expiration = types.StringValue(shareDate(s.Expiration))
	m.Note, m.Label = types.StringValue(s.Note), types.StringValue(s.Label)
	m.Token, m.URL = types.StringValue(s.Token), types.StringValue(s.URL)
	if !s.HasPassword {
		m.Password = types.StringNull()
	}
}

// shareDate turns "2027-01-31 00:00:00" into "2027-01-31".
func shareDate(s string) string {
	d, _, _ := strings.Cut(s, " ")
	return d
}

func (r *shareResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state shareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.c.GetShare(ctx, state.ID.ValueString())
	if nextcloud.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		apiError(&resp.Diagnostics, "read share "+state.ID.ValueString(), err)
		return
	}
	r.fill(&state, s)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *shareResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state shareModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	var wo types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &wo)...)
	// One field per request: older servers apply only the first.
	changes := shareChanges(ctx, plan, state, wo, &resp.Diagnostics)
	s, err := r.c.GetShare(ctx, id)
	for _, f := range changes {
		if err != nil {
			break
		}
		s, err = r.c.UpdateShare(ctx, id, f)
	}
	if err != nil {
		apiError(&resp.Diagnostics, "update share "+id, err)
		return
	}
	r.fill(&plan, s)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

// shareChanges lists the updates that turn state into plan. wo is the
// configured password_wo, which is only sent when password_wo_version changes.
func shareChanges(ctx context.Context, plan, state shareModel, wo types.String, diags *diag.Diagnostics) []url.Values {
	var out []url.Values
	one := func(k, v string) { out = append(out, url.Values{k: {v}}) }
	if !plan.Permissions.IsUnknown() && !plan.Permissions.Equal(state.Permissions) {
		one("permissions", strconv.Itoa(permissionsToBits(setStrings(ctx, plan.Permissions, diags))))
	}
	sendWO := !plan.PasswordWOVersion.IsNull() && !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) &&
		!wo.IsNull() && !wo.IsUnknown()
	switch {
	case sendWO:
		one("password", wo.ValueString())
	case !plan.Password.Equal(state.Password) && (!plan.Password.IsNull() || wo.IsNull()):
		// Empty removes it, unless the password moved to password_wo:
		// then the old one stays until password_wo_version is set.
		one("password", known(plan.Password))
	}
	if !plan.Expiration.IsUnknown() && !plan.Expiration.Equal(state.Expiration) {
		one("expireDate", known(plan.Expiration))
	}
	if !plan.Note.Equal(state.Note) {
		one("note", known(plan.Note))
	}
	if !plan.Label.Equal(state.Label) {
		one("label", known(plan.Label))
	}
	return out
}

func (r *shareResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state shareModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteShare(ctx, state.ID.ValueString()); err != nil && !nextcloud.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete share "+state.ID.ValueString(), err)
	}
}

func (r *shareResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
