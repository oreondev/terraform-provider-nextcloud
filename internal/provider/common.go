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
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

// providerData is what Configure hands to resources and data sources: one
// per provider configuration.
type providerData struct {
	client *nextcloud.Client
	// userCreate serialises user creation. Nextcloud 35 on PostgreSQL can
	// fail parallel POST /cloud/users calls in the DAV address-book sync
	// that runs after the account row is written (SQLSTATE 3B001), leaving
	// a half-created account. Other operations stay parallel.
	userCreate sync.Mutex
}

// dataFrom takes the provider data out of a Configure request.
func dataFrom(data any, diags *diag.Diagnostics) *providerData {
	if data == nil {
		return nil // not configured yet (validation)
	}
	pd, ok := data.(*providerData)
	if !ok {
		diags.AddError("Unexpected provider data", fmt.Sprintf("got %T", data))
	}
	return pd
}

// clientFrom takes the configured client out of provider data.
func clientFrom(data any, diags *diag.Diagnostics) *nextcloud.Client {
	if pd := dataFrom(data, diags); pd != nil {
		return pd.client
	}
	return nil
}

func configureResource(req resource.ConfigureRequest, resp *resource.ConfigureResponse) *nextcloud.Client {
	return clientFrom(req.ProviderData, &resp.Diagnostics)
}

func configureDataSource(req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) *nextcloud.Client {
	return clientFrom(req.ProviderData, &resp.Diagnostics)
}

func apiError(diags *diag.Diagnostics, what string, err error) {
	diags.AddError("Nextcloud: "+what, err.Error())
}

var units = []struct {
	suffix string
	mult   int64
}{
	{"pb", 1 << 50}, {"tb", 1 << 40}, {"gb", 1 << 30}, {"mb", 1 << 20}, {"kb", 1 << 10},
	{"p", 1 << 50}, {"t", 1 << 40}, {"g", 1 << 30}, {"m", 1 << 20}, {"k", 1 << 10}, {"b", 1},
}

// parseQuota converts a quota as Nextcloud accepts it ("none", "1 GB",
// "512MB", "1.5 GB", a byte count) to bytes; "none" is nextcloud.Unlimited.
// Units are binary, as in Nextcloud.
func parseQuota(s string) (int64, error) {
	t := strings.ToLower(strings.TrimSpace(s))
	if t == "none" || t == "default" {
		return nextcloud.Unlimited, nil
	}
	mult := int64(1)
	for _, u := range units {
		if rest, ok := strings.CutSuffix(t, u.suffix); ok {
			mult, t = u.mult, strings.TrimSpace(rest)
			break
		}
	}
	f, err := strconv.ParseFloat(t, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("quota %q: want none, a byte count, or a number with B, KB, MB, GB, TB or PB", s)
	}
	return int64(f * float64(mult)), nil
}

// formatQuota renders bytes the way a person would write them.
func formatQuota(b int64) string {
	if b == nextcloud.Unlimited || b < 0 {
		return "none"
	}
	for _, u := range []struct {
		name string
		mult int64
	}{{"TB", 1 << 40}, {"GB", 1 << 30}, {"MB", 1 << 20}, {"KB", 1 << 10}} {
		if b >= u.mult && b%u.mult == 0 {
			return fmt.Sprintf("%d %s", b/u.mult, u.name)
		}
	}
	return fmt.Sprintf("%d B", b)
}
