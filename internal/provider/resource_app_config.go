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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func newAppConfigResource() resource.Resource { return &appConfigResource{} }

type appConfigResource struct{ c *nextcloud.Client }

type appConfigModel struct {
	ID    types.String `tfsdk:"id"`
	App   types.String `tfsdk:"app"`
	Key   types.String `tfsdk:"key"`
	Value types.String `tfsdk:"value"`
}

func (r *appConfigResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_config"
}

func (r *appConfigResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "One app configuration value, as `occ config:app:set` sets it, for example " +
			"`core/shareapi_default_expire_date`. Needs an administrator. Destroying the resource deletes the key, " +
			"so the app falls back to its default. Nextcloud does not allow some keys to be changed over the API.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, MarkdownDescription: "`<app>/<key>`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}},
			"app":   schema.StringAttribute{Required: true, PlanModifiers: replace, MarkdownDescription: "App ID, such as `core` or `files_sharing`."},
			"key":   schema.StringAttribute{Required: true, PlanModifiers: replace, MarkdownDescription: "Config key."},
			"value": schema.StringAttribute{Required: true, MarkdownDescription: "Value; Nextcloud stores every value as a string."},
		},
	}
}

func (r *appConfigResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configureResource(req, resp)
}

func (r *appConfigResource) write(ctx context.Context, m *appConfigModel, fail func(string, string)) {
	app, key := m.App.ValueString(), m.Key.ValueString()
	if err := r.c.SetAppConfig(ctx, app, key, m.Value.ValueString()); err != nil {
		fail("Nextcloud: set app config "+app+"/"+key, err.Error())
		return
	}
	m.ID = types.StringValue(app + "/" + key)
}

func (r *appConfigResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, resp.Diagnostics.AddError)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *appConfigResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, key, ok := strings.Cut(state.ID.ValueString(), "/")
	if !ok {
		resp.Diagnostics.AddError("Invalid ID", "want <app>/<key>, got "+state.ID.ValueString())
		return
	}
	v, found, err := r.c.GetAppConfig(ctx, app, key)
	if err != nil {
		apiError(&resp.Diagnostics, "read app config "+app+"/"+key, err)
		return
	}
	if !found {
		resp.State.RemoveResource(ctx)
		return
	}
	if !sameConfigValue(state.Value.ValueString(), v) {
		state.Value = types.StringValue(v)
	}
	state.App, state.Key = types.StringValue(app), types.StringValue(key)
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *appConfigResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan appConfigModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.write(ctx, &plan, resp.Diagnostics.AddError)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *appConfigResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appConfigModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	app, key := state.App.ValueString(), state.Key.ValueString()
	if err := r.c.DeleteAppConfig(ctx, app, key); err != nil && !nextcloud.IsNotFound(err) {
		apiError(&resp.Diagnostics, "delete app config "+app+"/"+key, err)
	}
}

func (r *appConfigResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if _, _, ok := strings.Cut(req.ID, "/"); !ok {
		resp.Diagnostics.AddError("Invalid import ID", "want <app>/<key>, such as core/shareapi_allow_links")
		return
	}
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// sameConfigValue reports whether Nextcloud's value is the configured one.
// Nextcloud 29 and later store some keys as typed booleans and return "yes"
// as "1", so booleans compare by meaning.
func sameConfigValue(configured, server string) bool {
	if configured == server {
		return true
	}
	a, aok := configBool(configured)
	b, bok := configBool(server)
	return aok && bok && a == b
}

func configBool(s string) (value, ok bool) {
	switch strings.ToLower(s) {
	case "1", "yes", "true", "on":
		return true, true
	case "0", "no", "false", "off":
		return false, true
	}
	return false, false
}
