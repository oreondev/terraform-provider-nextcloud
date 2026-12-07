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
	"net/http"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/oreondev/terraform-provider-nextcloud/internal/nextcloud"
)

func acc(t *testing.T, steps ...resource.TestStep) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testPreCheck(t) },
		ProtoV6ProviderFactories: testProviders,
		Steps:                    steps,
	})
}

func val(addr, attr string, v knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(addr, tfjsonpath.New(attr), v)
}

// Terraform creates these in parallel. On a fresh Nextcloud 35 with
// PostgreSQL, parallel creates used to fail one of them halfway (OCS 101,
// SQLSTATE 3B001 in the DAV address-book sync, account without display
// name). Keep this the first test so it runs against a fresh server in CI.
func TestAccUsersParallel(t *testing.T) {
	const n = 5
	prefix, g := acctest.RandomWithPrefix("tf-par"), acctest.RandomWithPrefix("tf-grp")
	checks := make([]statecheck.StateCheck, 0, 3*n)
	for i := range n {
		addr := fmt.Sprintf("nextcloud_user.u[%d]", i)
		checks = append(checks,
			val(addr, "display_name", knownvalue.StringExact(fmt.Sprintf("Parallel %d", i))),
			val(addr, "email", knownvalue.StringExact(fmt.Sprintf("par%d@example.com", i))),
			val(addr, "groups", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact(g)})))
	}
	c := testClient(t)
	acc(t, resource.TestStep{
		Config: fmt.Sprintf(`
resource "nextcloud_group" "g" {
  group_id = %q
}
resource "nextcloud_user" "u" {
  count        = %d
  user_id      = "%s-${count.index}"
  password     = "Acc-test-%s-${count.index}"
  display_name = "Parallel ${count.index}"
  email        = "par${count.index}@example.com"
  quota        = "1 GB"
  groups       = [nextcloud_group.g.group_id]
}
`, g, n, prefix, prefix),
		ConfigStateChecks: checks,
		Check: func(*terraform.State) error {
			for i := range n {
				id := fmt.Sprintf("%s-%d", prefix, i)
				u, err := c.GetUser(context.Background(), id)
				if err != nil {
					return err
				}
				if u.DisplayName != fmt.Sprintf("Parallel %d", i) {
					return fmt.Errorf("user %s: display name %q on the server", id, u.DisplayName)
				}
			}
			return nil
		},
	})
}

func TestAccUserAndGroup(t *testing.T) {
	g, u := acctest.RandomWithPrefix("tf-grp"), acctest.RandomWithPrefix("tf-usr")
	cfg := func(user string) string {
		return fmt.Sprintf(`
resource "nextcloud_group" "g" {
  group_id     = %q
  display_name = "Terraform test"
}
resource "nextcloud_user" "u" {
  user_id  = %q
  password = "Acc-test-%s"
  %s
}
data "nextcloud_user" "u" {
  user_id    = nextcloud_user.u.user_id
  depends_on = [nextcloud_user.u]
}
`, g, u, u, user)
	}
	acc(t,
		resource.TestStep{
			Config: cfg(`display_name = "Test User"
  email = "test@example.com"
  quota = "1 GB"
  groups = [nextcloud_group.g.group_id]`),
			ConfigStateChecks: []statecheck.StateCheck{
				val("nextcloud_group.g", "display_name", knownvalue.StringExact("Terraform test")),
				val("nextcloud_user.u", "quota", knownvalue.StringExact("1 GB")),
				val("nextcloud_user.u", "enabled", knownvalue.Bool(true)),
				val("nextcloud_user.u", "language", knownvalue.NotNull()),
				val("data.nextcloud_user.u", "groups", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact(g)})),
				val("data.nextcloud_user.u", "email", knownvalue.StringExact("test@example.com")),
				val("data.nextcloud_user.u", "backend", knownvalue.StringExact("Database")),
			},
		},
		resource.TestStep{
			Config: cfg(`display_name = "Renamed"
  email = "other@example.com"
  quota = "none"
  enabled = false
  groups = []`),
			ConfigStateChecks: []statecheck.StateCheck{
				val("nextcloud_user.u", "display_name", knownvalue.StringExact("Renamed")),
				val("data.nextcloud_user.u", "quota", knownvalue.StringExact("none")),
				val("data.nextcloud_user.u", "enabled", knownvalue.Bool(false)),
				val("data.nextcloud_user.u", "groups", knownvalue.SetSizeExact(0)),
			},
		},
		resource.TestStep{ResourceName: "nextcloud_user.u", ImportState: true, ImportStateVerify: true,
			ImportStateId: u, ImportStateVerifyIgnore: []string{"password"}},
		resource.TestStep{ResourceName: "nextcloud_group.g", ImportState: true, ImportStateVerify: true, ImportStateId: g},
	)
}

func TestAccUserQuotaInvalid(t *testing.T) {
	acc(t, resource.TestStep{
		Config: `resource "nextcloud_user" "u" {
  user_id = "tf-bad-quota"
  quota   = "lots"
}`,
		ExpectError: regexp.MustCompile(`quota "lots"`),
	})
}

func TestAccApp(t *testing.T) {
	cfg := func(on bool) string {
		return fmt.Sprintf(`resource "nextcloud_app" "a" {
  app_id  = "admin_audit"
  enabled = %t
}`, on)
	}
	acc(t,
		resource.TestStep{Config: cfg(true), ConfigStateChecks: []statecheck.StateCheck{
			val("nextcloud_app.a", "enabled", knownvalue.Bool(true)),
			val("nextcloud_app.a", "version", knownvalue.NotNull()),
			val("nextcloud_app.a", "name", knownvalue.StringExact("Auditing / Logging")),
		}},
		resource.TestStep{ResourceName: "nextcloud_app.a", ImportState: true, ImportStateVerify: true, ImportStateId: "admin_audit"},
		resource.TestStep{Config: cfg(false), ConfigStateChecks: []statecheck.StateCheck{
			val("nextcloud_app.a", "enabled", knownvalue.Bool(false)),
		}},
	)
}

func TestAccAppMissing(t *testing.T) {
	acc(t, resource.TestStep{
		Config:      `resource "nextcloud_app" "a" { app_id = "no_such_app_tf" }`,
		ExpectError: regexp.MustCompile(`installed`),
	})
}

func TestAccAppConfig(t *testing.T) {
	key := acctest.RandomWithPrefix("tf_acc")
	cfg := func(v string) string {
		return fmt.Sprintf(`resource "nextcloud_app_config" "c" {
  app   = "files_sharing"
  key   = %q
  value = %q
}`, key, v)
	}
	acc(t,
		resource.TestStep{Config: cfg("one"), ConfigStateChecks: []statecheck.StateCheck{
			val("nextcloud_app_config.c", "id", knownvalue.StringExact("files_sharing/"+key)),
		}},
		resource.TestStep{Config: cfg("two"), ConfigStateChecks: []statecheck.StateCheck{
			val("nextcloud_app_config.c", "value", knownvalue.StringExact("two")),
		}},
		resource.TestStep{ResourceName: "nextcloud_app_config.c", ImportState: true, ImportStateVerify: true,
			ImportStateId: "files_sharing/" + key},
	)
}

// Nextcloud returns "yes" for typed boolean keys as "1"; the plan must stay empty.
func TestAccAppConfigBoolean(t *testing.T) {
	acc(t, resource.TestStep{Config: `resource "nextcloud_app_config" "c" {
  app   = "core"
  key   = "shareapi_default_expire_date"
  value = "yes"
}`, ConfigStateChecks: []statecheck.StateCheck{
		val("nextcloud_app_config.c", "value", knownvalue.StringExact("yes")),
	}})
}

func TestAccFolderAndShares(t *testing.T) {
	dir, u := "/"+acctest.RandomWithPrefix("tf-dir")+"/Sub folder", acctest.RandomWithPrefix("tf-usr")
	exp := time.Now().AddDate(0, 1, 0).Format(time.DateOnly)
	cfg := func(link string) string {
		return fmt.Sprintf(`
resource "nextcloud_user" "u" {
  user_id  = %q
  password = "Acc-test-%s"
}
resource "nextcloud_folder" "f" {
  path = %q
}
resource "nextcloud_share" "user" {
  path        = nextcloud_folder.f.path
  share_type  = "user"
  share_with  = nextcloud_user.u.user_id
  permissions = ["read", "update"]
  note        = "for you"
}
resource "nextcloud_share" "link" {
  path       = nextcloud_folder.f.path
  share_type = "link"
  %s
}
`, u, u, dir, link)
	}
	acc(t,
		resource.TestStep{
			Config: cfg(fmt.Sprintf(`password = "Link-pass-%s"
  expiration = %q
  label = "public"`, u, exp)),
			ConfigStateChecks: []statecheck.StateCheck{
				val("nextcloud_folder.f", "owner", knownvalue.NotNull()),
				val("nextcloud_share.user", "permissions", knownvalue.SetExact([]knownvalue.Check{
					knownvalue.StringExact("read"), knownvalue.StringExact("update")})),
				val("nextcloud_share.user", "note", knownvalue.StringExact("for you")),
				val("nextcloud_share.link", "expiration", knownvalue.StringExact(exp)),
				val("nextcloud_share.link", "label", knownvalue.StringExact("public")),
				val("nextcloud_share.link", "url", knownvalue.StringRegexp(regexp.MustCompile(`/s/`))),
			},
		},
		resource.TestStep{
			Config: cfg(`permissions = ["read"]
  note = "changed"`),
			ConfigStateChecks: []statecheck.StateCheck{
				val("nextcloud_share.link", "permissions", knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("read")})),
				val("nextcloud_share.link", "note", knownvalue.StringExact("changed")),
				val("nextcloud_share.link", "label", knownvalue.StringExact("")),
				val("nextcloud_share.link", "password", knownvalue.Null()),
			},
		},
		resource.TestStep{ResourceName: "nextcloud_share.user", ImportState: true, ImportStateVerify: true},
		resource.TestStep{ResourceName: "nextcloud_folder.f", ImportState: true, ImportStateVerify: true,
			ImportStateId: dir, ImportStateVerifyIgnore: []string{"force_destroy"}},
	)
}

func TestAccShareValidation(t *testing.T) {
	acc(t, resource.TestStep{
		Config: `resource "nextcloud_share" "s" {
  path       = "/x"
  share_type = "user"
}`,
		ExpectError: regexp.MustCompile(`needs share_with`),
	})
}

func TestAccServer(t *testing.T) {
	acc(t, resource.TestStep{
		Config: `data "nextcloud_server" "s" {}`,
		ConfigStateChecks: []statecheck.StateCheck{
			val("data.nextcloud_server.s", "major", knownvalue.NotNull()),
			val("data.nextcloud_server.s", "version", knownvalue.StringRegexp(regexp.MustCompile(`^\d+\.\d+`))),
		},
	})
}

// testClient is a client for the test server, as the admin.
func testClient(t *testing.T) *nextcloud.Client {
	t.Helper()
	c, err := nextcloud.New(nextcloud.Options{URL: os.Getenv("NEXTCLOUD_URL"),
		Username: os.Getenv("NEXTCLOUD_USERNAME"), Password: os.Getenv("NEXTCLOUD_PASSWORD")})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// canLogIn checks that user can authenticate with password.
func canLogIn(user, password string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet,
			os.Getenv("NEXTCLOUD_URL")+"/ocs/v2.php/cloud/user?format=json", nil)
		if err != nil {
			return err
		}
		req.SetBasicAuth(user, password)
		req.Header.Set("OCS-APIRequest", "true")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("log in as %s: HTTP %d", user, resp.StatusCode)
		}
		return nil
	}
}

func TestAccUserPasswordWriteOnly(t *testing.T) {
	u := acctest.RandomWithPrefix("tf-wo")
	cfg := func(password string, version int) string {
		return fmt.Sprintf(`
resource "nextcloud_user" "u" {
  user_id             = %q
  password_wo         = %q
  password_wo_version = %d
}
`, u, password, version)
	}
	first, second := "Wo-first-"+u, "Wo-second-"+u
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testPreCheck(t) },
		ProtoV6ProviderFactories: testProviders,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		Steps: []resource.TestStep{
			{
				Config: cfg(first, 1),
				Check:  canLogIn(u, first),
				ConfigStateChecks: []statecheck.StateCheck{
					val("nextcloud_user.u", "password_wo", knownvalue.Null()),
					val("nextcloud_user.u", "password", knownvalue.Null()),
					val("nextcloud_user.u", "password_wo_version", knownvalue.Int64Exact(1)),
				},
			},
			{
				// A new value alone is not sent: write-only values are not compared.
				Config: cfg(second, 1),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				Check: canLogIn(u, first),
			},
			{
				Config: cfg(second, 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("nextcloud_user.u", plancheck.ResourceActionUpdate)},
				},
				Check: canLogIn(u, second),
			},
			{ResourceName: "nextcloud_user.u", ImportState: true, ImportStateVerify: true, ImportStateId: u,
				ImportStateVerifyIgnore: []string{"password_wo_version"}},
		},
	})
}

func TestAccSharePasswordWriteOnly(t *testing.T) {
	dir := "/" + acctest.RandomWithPrefix("tf-wo-dir")
	cfg := func(version int) string {
		return fmt.Sprintf(`
resource "nextcloud_folder" "f" {
  path = %q
}
resource "nextcloud_share" "link" {
  path                = nextcloud_folder.f.path
  share_type          = "link"
  password_wo         = "Link-wo-%d-%s"
  password_wo_version = %d
}
`, dir, version, dir[1:], version)
	}
	c := testClient(t)
	hasPassword := func(s *terraform.State) error {
		sh, err := c.GetShare(context.Background(), s.RootModule().Resources["nextcloud_share.link"].Primary.ID)
		if err != nil {
			return err
		}
		if !sh.HasPassword {
			return fmt.Errorf("share %s has no password", sh.ID)
		}
		return nil
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testPreCheck(t) },
		ProtoV6ProviderFactories: testProviders,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_11_0)},
		Steps: []resource.TestStep{
			{Config: cfg(1), Check: hasPassword, ConfigStateChecks: []statecheck.StateCheck{
				val("nextcloud_share.link", "password_wo", knownvalue.Null()),
				val("nextcloud_share.link", "password", knownvalue.Null()),
			}},
			{Config: cfg(2), Check: hasPassword, ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("nextcloud_share.link", plancheck.ResourceActionUpdate)},
			}},
		},
	})
}
