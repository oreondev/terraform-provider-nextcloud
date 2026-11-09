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

func newServerDataSource() datasource.DataSource { return &serverDataSource{} }

type serverDataSource struct{ c *nextcloud.Client }

type serverModel struct {
	Version types.String `tfsdk:"version"`
	Major   types.Int64  `tfsdk:"major"`
	Minor   types.Int64  `tfsdk:"minor"`
	Micro   types.Int64  `tfsdk:"micro"`
	Edition types.String `tfsdk:"edition"`
}

func (d *serverDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_server"
}

func (d *serverDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "The Nextcloud version. Works for any user.",
		Attributes: map[string]schema.Attribute{
			"version": schema.StringAttribute{Computed: true, MarkdownDescription: "Version string, such as `32.0.1`."},
			"major":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Major version."},
			"minor":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Minor version."},
			"micro":   schema.Int64Attribute{Computed: true, MarkdownDescription: "Patch version."},
			"edition": schema.StringAttribute{Computed: true, MarkdownDescription: "Edition; empty for the community edition."},
		},
	}
}

func (d *serverDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.c = configureDataSource(req, resp)
}

func (d *serverDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	s, err := d.c.Capabilities(ctx)
	if err != nil {
		apiError(&resp.Diagnostics, "read capabilities", err)
		return
	}
	v := s.Version
	resp.Diagnostics.Append(resp.State.Set(ctx, serverModel{
		Version: types.StringValue(v.String),
		Major:   types.Int64Value(int64(v.Major)),
		Minor:   types.Int64Value(int64(v.Minor)),
		Micro:   types.Int64Value(int64(v.Micro)),
		Edition: types.StringValue(v.Edition),
	})...)
}
