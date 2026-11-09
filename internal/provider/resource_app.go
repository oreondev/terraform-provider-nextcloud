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
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func newAppResource() resource.Resource { return &appResource{} }

type appResource struct{ c *nextcloud.Client }

type appModel struct {
	ID      types.String `tfsdk:"id"`
	AppID   types.String `tfsdk:"app_id"`
	Enabled types.Bool   `tfsdk:"enabled"`
	Version types.String `tfsdk:"version"`
	Name    types.String `tfsdk:"name"`
}

func (r *appResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app"
}

func (r *appResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Enables or disables an installed Nextcloud app, such as `files_external`, `admin_audit` " +
			"or `user_ldap`. Needs an administrator. Destroying a resource with `enabled = true` disables the app " +
			"again; with `enabled = false` it leaves the app as it is.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"app_id": schema.StringAttribute{Required: true, MarkdownDescription: "App ID, as in the app's URL in the app store.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"enabled": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(true),
				MarkdownDescription: "Default `true`."},
			"version": schema.StringAttribute{Computed: true, MarkdownDescription: "Installed version."},
			"name":    schema.StringAttribute{Computed: true, MarkdownDescription: "App name."},
		},
	}
}

func (r *appResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configureResource(req, resp)
}

func (r *appResource) apply(ctx context.Context, m *appModel, fail func(string, string)) {
	id := m.AppID.ValueString()
	var err error
	if m.Enabled.ValueBool() {
		err = r.c.EnableApp(ctx, id)
	} else {
		err = r.c.DisableApp(ctx, id)
	}
	if err != nil {
		fail("Nextcloud: enable or disable app "+id, err.Error()+
			". Only apps that are installed on the server can be enabled; install others from the app store first.")
		return
	}
	m.ID = types.StringValue(id)
	r.read(ctx, m, fail)
}

// read fills m and reports whether the app is installed.
func (r *appResource) read(ctx context.Context, m *appModel, fail func(string, string)) bool {
	id := m.AppID.ValueString()
	info, err := r.c.AppInfo(ctx, id)
	if nextcloud.IsNotFound(err) {
		return false
	}
	if err == nil {
		var on bool
		on, err = r.c.AppEnabled(ctx, id)
		m.Enabled = types.BoolValue(on)
	}
	if err != nil {
		fail("Nextcloud: read app "+id, err.Error())
		return false
	}
	str := func(k string) types.String {
		s, _ := info[k].(string)
		return types.StringValue(strings.TrimSpace(s))
	}
	m.ID, m.Version, m.Name = types.StringValue(id), str("version"), str("name")
	return true
}

func (r *appResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, resp.Diagnostics.AddError)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *appResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !r.read(ctx, &state, resp.Diagnostics.AddError) {
		if !resp.Diagnostics.HasError() {
			resp.State.RemoveResource(ctx)
		}
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *appResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan appModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, &plan, resp.Diagnostics.AddError)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *appResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() || !state.Enabled.ValueBool() {
		return
	}
	if err := r.c.DisableApp(ctx, state.AppID.ValueString()); err != nil && !nextcloud.IsNotFound(err) {
		apiError(&resp.Diagnostics, "disable app "+state.AppID.ValueString(), err)
	}
}

func (r *appResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("app_id"), req, resp)
}
