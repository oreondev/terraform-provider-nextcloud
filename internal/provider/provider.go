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

// Package provider implements the Nextcloud Terraform provider.
package provider

import (
	"context"
	"os"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

// New returns the provider factory for version.
func New(version string) func() provider.Provider {
	return func() provider.Provider { return &ncProvider{version: version} }
}

type ncProvider struct{ version string }

type providerModel struct {
	URL                types.String `tfsdk:"url"`
	Username           types.String `tfsdk:"username"`
	Password           types.String `tfsdk:"password"`
	InsecureSkipVerify types.Bool   `tfsdk:"insecure_skip_verify"`
}

func (p *ncProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "nextcloud"
	resp.Version = p.version
}

func (p *ncProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manage a Nextcloud instance through its REST APIs (OCS and WebDAV): users, groups, apps, " +
			"app configuration, folders and shares. Every setting can also come from an environment variable.",
		Attributes: map[string]schema.Attribute{
			"url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Base URL of the Nextcloud, for example `https://cloud.example.com`. Env: `NEXTCLOUD_URL`.",
			},
			"username": schema.StringAttribute{
				Optional: true,
				MarkdownDescription: "The account the provider acts as; users, groups, apps and app config need an " +
					"administrator. Folders and shares belong to this account. Env: `NEXTCLOUD_USERNAME`.",
			},
			"password": schema.StringAttribute{
				Optional:  true,
				Sensitive: true,
				MarkdownDescription: "The account's password or an app password (Personal settings, Security). " +
					"Env: `NEXTCLOUD_PASSWORD`.",
			},
			"insecure_skip_verify": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Skip TLS certificate verification. Only for test instances. Env: `NEXTCLOUD_INSECURE_SKIP_VERIFY`.",
			},
		},
	}
}

func (p *ncProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var m providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &m)...)
	if resp.Diagnostics.HasError() {
		return
	}
	pick := func(v types.String, env string) string {
		if !v.IsNull() && !v.IsUnknown() {
			return v.ValueString()
		}
		return os.Getenv(env)
	}
	o := nextcloud.Options{
		URL:       pick(m.URL, "NEXTCLOUD_URL"),
		Username:  pick(m.Username, "NEXTCLOUD_USERNAME"),
		Password:  pick(m.Password, "NEXTCLOUD_PASSWORD"),
		UserAgent: "terraform-provider-nextcloud/" + p.version,
	}
	if !m.InsecureSkipVerify.IsNull() {
		o.InsecureSkipVerify = m.InsecureSkipVerify.ValueBool()
	} else {
		o.InsecureSkipVerify = os.Getenv("NEXTCLOUD_INSECURE_SKIP_VERIFY") == "true"
	}
	if o.URL == "" || o.Username == "" || o.Password == "" {
		resp.Diagnostics.AddError("Missing Nextcloud configuration",
			"Set url, username and password in the provider block or as NEXTCLOUD_URL, NEXTCLOUD_USERNAME and NEXTCLOUD_PASSWORD.")
		return
	}
	c, err := nextcloud.New(o)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Nextcloud configuration", err.Error())
		return
	}
	pd := &providerData{client: c}
	resp.ResourceData = pd
	resp.DataSourceData = pd
}

func (p *ncProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{
		newUserResource, newGroupResource, newAppResource, newAppConfigResource, newFolderResource, newShareResource,
	}
}

func (p *ncProvider) DataSources(context.Context) []func() datasource.DataSource {
	return []func() datasource.DataSource{newServerDataSource, newUserDataSource}
}
