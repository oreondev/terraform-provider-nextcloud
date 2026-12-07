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
	"fmt"
	"net/http"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func newUserResource() resource.Resource { return &userResource{} }

type userResource struct {
	c  *nextcloud.Client
	pd *providerData
}

type userModel struct {
	ID                types.String `tfsdk:"id"`
	UserID            types.String `tfsdk:"user_id"`
	Password          types.String `tfsdk:"password"`
	PasswordWO        types.String `tfsdk:"password_wo"`
	PasswordWOVersion types.Int64  `tfsdk:"password_wo_version"`
	DisplayName       types.String `tfsdk:"display_name"`
	Email             types.String `tfsdk:"email"`
	Quota             types.String `tfsdk:"quota"`
	Language          types.String `tfsdk:"language"`
	Enabled           types.Bool   `tfsdk:"enabled"`
	Groups            types.Set    `tfsdk:"groups"`
}

func (r *userResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A Nextcloud user account. Needs an administrator (or a group admin for their groups). " +
			"Destroying the resource deletes the account and its files.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "The user ID.",
				PlanModifiers: keep},
			"user_id": schema.StringAttribute{Required: true, MarkdownDescription: "Login name; cannot be changed.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"password": schema.StringAttribute{Optional: true, Sensitive: true,
				Validators: []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("password_wo"))},
				MarkdownDescription: "Initial or new password. Nextcloud never returns it, so changes made outside " +
					"Terraform are not detected. Leave it unset with `email` set to have Nextcloud mail a link to set one. " +
					"The value is stored in the Terraform state; prefer `password_wo`. Conflicts with `password_wo`."},
			"password_wo": schema.StringAttribute{Optional: true, Sensitive: true, WriteOnly: true,
				Validators: []validator.String{stringvalidator.ConflictsWith(path.MatchRoot("password"))},
				MarkdownDescription: "Write-only password: sent to Nextcloud but never stored in the plan or state. " +
					"Set on create, and on update only when `password_wo_version` changes. Needs Terraform 1.11 or " +
					"later. Conflicts with `password`."},
			"password_wo_version": schema.Int64Attribute{Optional: true,
				Validators: []validator.Int64{int64validator.AlsoRequires(path.MatchRoot("password_wo"))},
				MarkdownDescription: "Change this number to send `password_wo` again, for example to rotate the " +
					"password. Terraform cannot see changes to a write-only value by itself."},
			"display_name": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Full name shown in Nextcloud. Defaults to the user ID."},
			"email": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Primary e-mail address."},
			"quota": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Storage quota: `none`, a byte count, or a size such as `5 GB` (binary units, as in Nextcloud)."},
			"language": schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: keep,
				MarkdownDescription: "Language code such as `en` or `de`. Defaults to the server's default language."},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Whether the account can log in. Default `true`."},
			"groups": schema.SetAttribute{ElementType: types.StringType, Optional: true, Computed: true,
				PlanModifiers: []planmodifier.Set{setplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "Groups the user belongs to. When set, Terraform adds and removes memberships to " +
					"match; when unset, memberships are left alone."},
		},
	}
}

func (r *userResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if r.pd = dataFrom(req.ProviderData, &resp.Diagnostics); r.pd != nil {
		r.c = r.pd.client
	}
}

func (r *userResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	groups := setStrings(ctx, plan.Groups, &resp.Diagnostics)
	if !plan.Quota.IsUnknown() && !plan.Quota.IsNull() {
		if _, err := parseQuota(plan.Quota.ValueString()); err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("quota"), "Invalid quota", err.Error())
			return
		}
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
	id := plan.UserID.ValueString()
	r.pd.userCreate.Lock()
	resp.Diagnostics.Append(createUser(ctx, r.c, nextcloud.UserCreate{ID: id, Password: password,
		DisplayName: known(plan.DisplayName), Email: known(plan.Email), Quota: known(plan.Quota),
		Language: known(plan.Language), Groups: groups})...)
	r.pd.userCreate.Unlock()
	if resp.Diagnostics.HasError() {
		return
	}
	if !plan.Enabled.ValueBool() {
		if err := r.c.SetUserEnabled(ctx, id, false); err != nil {
			apiError(&resp.Diagnostics, "disable user "+id, err)
		}
	}
	plan.ID = types.StringValue(id)
	r.refresh(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if gone := r.refresh(ctx, &state, &resp.Diagnostics); gone {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// refresh reads the user into m and reports whether it no longer exists.
func (r *userResource) refresh(ctx context.Context, m *userModel, diags *diag.Diagnostics) bool {
	id := m.UserID.ValueString()
	if id == "" {
		id = m.ID.ValueString()
	}
	u, err := r.c.GetUser(ctx, id)
	if nextcloud.IsNotFound(err) {
		return true
	}
	if err != nil {
		apiError(diags, "read user "+id, err)
		return false
	}
	m.ID, m.UserID = types.StringValue(u.ID), types.StringValue(u.ID)
	m.DisplayName, m.Email = types.StringValue(u.DisplayName), types.StringValue(u.Email)
	m.Language, m.Enabled = types.StringValue(u.Language), types.BoolValue(u.Enabled)
	// Keep the configured spelling of an equal quota ("1 GB" vs 1073741824).
	if b, err := parseQuota(m.Quota.ValueString()); m.Quota.IsNull() || m.Quota.IsUnknown() || err != nil || b != u.Quota.Bytes {
		m.Quota = types.StringValue(formatQuota(u.Quota.Bytes))
	}
	g := slices.Clone(u.Groups)
	if g == nil {
		g = []string{}
	}
	set, d := types.SetValueFrom(ctx, types.StringType, g)
	diags.Append(d...)
	m.Groups = set
	return false
}

func (r *userResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	upd := func(key string, p, s types.String) {
		if p.IsUnknown() || p.IsNull() || p.Equal(s) || resp.Diagnostics.HasError() {
			return
		}
		if err := r.c.UpdateUser(ctx, id, key, p.ValueString()); err != nil {
			apiError(&resp.Diagnostics, "set "+key+" of user "+id, err)
		}
	}
	upd("displayname", plan.DisplayName, state.DisplayName)
	upd("email", plan.Email, state.Email)
	upd("language", plan.Language, state.Language)
	if !plan.Quota.IsUnknown() && !plan.Quota.IsNull() {
		pb, err := parseQuota(plan.Quota.ValueString())
		if err != nil {
			resp.Diagnostics.AddAttributeError(path.Root("quota"), "Invalid quota", err.Error())
			return
		}
		if sb, err := parseQuota(state.Quota.ValueString()); err != nil || sb != pb {
			upd("quota", plan.Quota, types.StringNull())
		}
	}
	upd("password", plan.Password, state.Password)
	if !plan.PasswordWOVersion.IsNull() && !plan.PasswordWOVersion.Equal(state.PasswordWOVersion) {
		var wo types.String
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("password_wo"), &wo)...)
		upd("password", wo, types.StringNull())
	}
	if !plan.Enabled.Equal(state.Enabled) {
		if err := r.c.SetUserEnabled(ctx, id, plan.Enabled.ValueBool()); err != nil {
			apiError(&resp.Diagnostics, "enable or disable user "+id, err)
		}
	}
	if !plan.Groups.IsUnknown() && !plan.Groups.IsNull() {
		want := setStrings(ctx, plan.Groups, &resp.Diagnostics)
		have := setStrings(ctx, state.Groups, &resp.Diagnostics)
		for _, g := range want {
			if !slices.Contains(have, g) {
				if err := r.c.AddUserToGroup(ctx, id, g); err != nil {
					apiError(&resp.Diagnostics, "add user "+id+" to group "+g, err)
				}
			}
		}
		for _, g := range have {
			if !slices.Contains(want, g) {
				if err := r.c.RemoveUserFromGroup(ctx, id, g); err != nil {
					apiError(&resp.Diagnostics, "remove user "+id+" from group "+g, err)
				}
			}
		}
	}
	if resp.Diagnostics.HasError() {
		return
	}
	r.refresh(ctx, &plan, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *userResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.c.DeleteUser(ctx, state.ID.ValueString()); err != nil && !nextcloud.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete user "+state.ID.ValueString(), err)
	}
}

func (r *userResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("user_id"), req, resp)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
}

// createUser creates the account u. It must run under providerData.userCreate.
//
// Nextcloud writes the account row (with the password) first and then runs
// post-create listeners, groups, display name, quota, language and e-mail.
// When a listener fails (seen on Nextcloud 35 with PostgreSQL: SQLSTATE
// 3B001 in the DAV address-book sync) the API answers OCS 101 although the
// account exists, and a retried POST fails with OCS 102. So the create is
// sent once; after an ambiguous failure (OCS 101, a 5xx or a transport
// error) the user is read back, and if the account now exists, having not
// existed just before, the remaining settings are applied with the same
// update calls Nextcloud would have made and the account is adopted.
func createUser(ctx context.Context, c *nextcloud.Client, u nextcloud.UserCreate) diag.Diagnostics {
	var diags diag.Diagnostics
	importCmd := fmt.Sprintf("terraform import '<resource address>' %s", u.ID)
	importHint := "To manage it with Terraform, import it: " + importCmd
	_, err := c.GetUser(ctx, u.ID)
	switch {
	case err == nil:
		diags.AddError("Nextcloud: user "+u.ID+" already exists",
			"An account with this user ID exists already. "+importHint)
		return diags
	case !nextcloud.IsNotFound(err):
		apiError(&diags, "look up user "+u.ID, err)
		return diags
	}
	err = c.CreateUser(ctx, u)
	if err == nil {
		return diags
	}
	if nextcloud.OCSCode(err) == 102 {
		diags.AddError("Nextcloud: user "+u.ID+" already exists", err.Error()+"\n\n"+importHint)
		return diags
	}
	if !ambiguousCreateError(err) {
		apiError(&diags, "create user "+u.ID, err)
		return diags
	}
	if _, gerr := c.GetUser(ctx, u.ID); gerr != nil {
		apiError(&diags, "create user "+u.ID, err) // the account was not created
		return diags
	}
	if aerr := finishUser(ctx, c, u); aerr != nil {
		diags.AddError("Nextcloud: user "+u.ID+" was only partly created",
			fmt.Sprintf("Nextcloud reported %v, but the account exists. Completing its settings then failed: %v\n\n"+
				"Check the Nextcloud log, then either delete the account in Nextcloud and apply again, or import "+
				"it and apply again to finish its settings: %s",
				err, aerr, importCmd))
		return diags
	}
	diags.AddWarning("Nextcloud: user "+u.ID+" needed completing",
		fmt.Sprintf("Nextcloud reported %v, but the account had been created. The provider applied the remaining "+
			"settings (display name, e-mail, quota, language, groups) and manages the account as planned. "+
			"Check the Nextcloud log for the cause.", err))
	return diags
}

// ambiguousCreateError reports whether a failed POST /cloud/users may still
// have created the account: Nextcloud's catch-all OCS 101 ("Bad request"),
// a server error, or no answer at all.
func ambiguousCreateError(err error) bool {
	var e *nextcloud.APIError
	if !errors.As(err, &e) {
		return true
	}
	return e.OCSCode == 101 || e.StatusCode >= http.StatusInternalServerError
}

// finishUser applies what POST /cloud/users does after writing the account
// row. The password is not sent again: the user backend stores it with the
// row, and a password-history policy would reject the same value.
func finishUser(ctx context.Context, c *nextcloud.Client, u nextcloud.UserCreate) error {
	for _, g := range u.Groups {
		if err := c.AddUserToGroup(ctx, u.ID, g); err != nil {
			return err
		}
	}
	for _, f := range []struct{ key, value string }{
		{"displayname", u.DisplayName}, {"quota", u.Quota}, {"language", u.Language}, {"email", u.Email},
	} {
		if f.value == "" {
			continue
		}
		if err := c.UpdateUser(ctx, u.ID, f.key, f.value); err != nil {
			return err
		}
	}
	// Without a password Nextcloud set a random one and would have mailed a
	// set-up link; the resent welcome mail has none, but "Forgot password"
	// works once the e-mail address is set.
	if u.Password == "" && u.Email != "" {
		_ = c.ResendWelcome(ctx, u.ID) // best effort: mail is often not configured
	}
	return nil
}

// known returns the value of v, or "" when it is null or unknown.
func known(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}

func setStrings(ctx context.Context, v types.Set, diags *diag.Diagnostics) []string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	var out []string
	diags.Append(v.ElementsAs(ctx, &out, false)...)
	return out
}
