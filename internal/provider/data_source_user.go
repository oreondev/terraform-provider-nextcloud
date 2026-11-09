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

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func newUserDataSource() datasource.DataSource { return &userDataSource{} }

type userDataSource struct{ c *nextcloud.Client }

type userDataModel struct {
	ID          types.String `tfsdk:"id"`
	UserID      types.String `tfsdk:"user_id"`
	DisplayName types.String `tfsdk:"display_name"`
	Email       types.String `tfsdk:"email"`
	Quota       types.String `tfsdk:"quota"`
	QuotaUsed   types.Int64  `tfsdk:"quota_used"`
	Language    types.String `tfsdk:"language"`
	Enabled     types.Bool   `tfsdk:"enabled"`
	Groups      types.Set    `tfsdk:"groups"`
	Backend     types.String `tfsdk:"backend"`
}

func (d *userDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (d *userDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "An existing user, including users from LDAP or other backends.",
		Attributes: map[string]schema.Attribute{
			"id":           schema.StringAttribute{Computed: true},
			"user_id":      schema.StringAttribute{Required: true, MarkdownDescription: "Login name."},
			"display_name": schema.StringAttribute{Computed: true},
			"email":        schema.StringAttribute{Computed: true},
			"quota":        schema.StringAttribute{Computed: true, MarkdownDescription: "Quota, such as `none` or `5 GB`."},
			"quota_used":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Bytes in use."},
			"language":     schema.StringAttribute{Computed: true},
			"enabled":      schema.BoolAttribute{Computed: true},
			"groups":       schema.SetAttribute{ElementType: types.StringType, Computed: true},
			"backend":      schema.StringAttribute{Computed: true, MarkdownDescription: "User backend, such as `Database` or `LDAP`."},
		},
	}
}

func (d *userDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = configureDataSource(req, resp)
}

func (d *userDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var m userDataModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	u, err := d.c.GetUser(ctx, m.UserID.ValueString())
	if err != nil {
		apiError(&resp.Diagnostics, "read user "+m.UserID.ValueString(), err)
		return
	}
	groups, diags := types.SetValueFrom(ctx, types.StringType, u.Groups)
	resp.Diagnostics.Append(diags...)
	m.ID, m.UserID = types.StringValue(u.ID), types.StringValue(u.ID)
	m.DisplayName, m.Email = types.StringValue(u.DisplayName), types.StringValue(u.Email)
	m.Quota, m.QuotaUsed = types.StringValue(formatQuota(u.Quota.Bytes)), types.Int64Value(u.Quota.Used)
	m.Language, m.Enabled, m.Groups = types.StringValue(u.Language), types.BoolValue(u.Enabled), groups
	m.Backend = types.StringValue(u.Backend)
	resp.Diagnostics.Append(resp.State.Set(ctx, m)...)
}
