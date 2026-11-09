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
	"fmt"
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

func newFolderResource() resource.Resource { return &folderResource{} }

type folderResource struct{ c *nextcloud.Client }

type folderModel struct {
	ID           types.String `tfsdk:"id"`
	Path         types.String `tfsdk:"path"`
	Owner        types.String `tfsdk:"owner"`
	ForceDestroy types.Bool   `tfsdk:"force_destroy"`
}

func (r *folderResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_folder"
}

func (r *folderResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keep := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: "A folder in the files of the provider's user, created with WebDAV together with any " +
			"missing parent folders. Use it as the `path` of a `nextcloud_share`. A folder that exists already is " +
			"adopted. Destroy refuses a folder that is not empty unless `force_destroy` is set; deleted folders go " +
			"to the trash bin when that app is enabled.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "The path."},
			"path": schema.StringAttribute{Required: true, MarkdownDescription: "Path such as `/Projects/Website`.",
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}},
			"owner": schema.StringAttribute{Computed: true, PlanModifiers: keep, MarkdownDescription: "The user that owns the folder."},
			"force_destroy": schema.BoolAttribute{Optional: true, Computed: true, Default: booldefault.StaticBool(false),
				MarkdownDescription: "Delete the folder on destroy even when it has content. Default `false`."},
		},
	}
}

func (r *folderResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.c = configureResource(req, resp)
}

func cleanPath(p string) string { return "/" + strings.Trim(p, "/") }

func (r *folderResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan folderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p := cleanPath(plan.Path.ValueString())
	if p == "/" {
		resp.Diagnostics.AddAttributeError(path.Root("path"), "Invalid path", "the root folder cannot be managed")
		return
	}
	if err := r.c.CreateFolder(ctx, p); err != nil {
		apiError(&resp.Diagnostics, "create folder "+p, err)
		return
	}
	plan.ID, plan.Owner = types.StringValue(p), types.StringValue(r.c.Username())
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *folderResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state folderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p := cleanPath(state.ID.ValueString())
	ok, err := r.c.FolderExists(ctx, p)
	if err != nil {
		apiError(&resp.Diagnostics, "read folder "+p, err)
		return
	}
	if !ok {
		resp.State.RemoveResource(ctx)
		return
	}
	if state.Path.IsNull() || cleanPath(state.Path.ValueString()) != p {
		state.Path = types.StringValue(p) // import
	}
	if state.ForceDestroy.IsNull() {
		state.ForceDestroy = types.BoolValue(false)
	}
	state.Owner = types.StringValue(r.c.Username())
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// Update only changes force_destroy, which lives in state.
func (r *folderResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan folderModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if !resp.Diagnostics.HasError() {
		resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	}
}

func (r *folderResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state folderModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p := cleanPath(state.ID.ValueString())
	if !state.ForceDestroy.ValueBool() {
		n, err := r.c.FolderEntries(ctx, p)
		if nextcloud.IsNotFound(err) {
			return
		}
		if err != nil {
			apiError(&resp.Diagnostics, "list folder "+p, err)
			return
		}
		if n > 0 {
			resp.Diagnostics.AddError("Folder is not empty",
				fmt.Sprintf("%s has content (%d top-level items). Empty it, or set force_destroy = true and apply before destroying.", p, n))
			return
		}
	}
	if err := r.c.DeleteFolder(ctx, p); err != nil {
		apiError(&resp.Diagnostics, "delete folder "+p, err)
	}
}

func (r *folderResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
