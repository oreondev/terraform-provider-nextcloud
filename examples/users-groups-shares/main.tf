# Users, groups, group folders and a few server settings for a small team.
# See README.md in this folder for how to run it against a local test server.

terraform {
  required_version = ">= 1.11" # write-only attributes (password_wo)

  required_providers {
    nextcloud = {
      source  = "oreondev/nextcloud"
      version = ">= 0.1.1"
    }
    random = {
      source  = "hashicorp/random"
      version = ">= 3.7.0" # ephemeral random_password
    }
  }
}

# Connection settings come from NEXTCLOUD_URL, NEXTCLOUD_USERNAME and
# NEXTCLOUD_PASSWORD. Use an administrator's app password.
provider "nextcloud" {}

locals {
  groups = {
    staff       = "All staff"
    engineering = "Engineering"
    finance     = "Finance"
  }

  # Leavers: set enabled = false. The account and its files stay, but it can
  # no longer log in. Removing an entry deletes the account and its files.
  users = {
    alice = { name = "Alice Smith", email = "alice@example.com", groups = ["staff", "engineering"], enabled = true }
    bob   = { name = "Bob Jones", email = "bob@example.com", groups = ["staff", "finance"], enabled = true }
    carol = { name = "Carol White", email = "carol@example.com", groups = ["staff"], enabled = false } # left 2026-11
  }

  # One folder per team, owned by the provider's account and shared with
  # the group.
  team_folders = {
    engineering = "/Teams/Engineering"
    finance     = "/Teams/Finance"
  }
}

resource "nextcloud_group" "this" {
  for_each     = local.groups
  group_id     = each.key
  display_name = each.value
}

# A random first password that is never written to the plan or the state.
# Nobody knows it: people set their own with "Forgot password?" on the login
# page (or drop password_wo and Nextcloud mails a set-up link, if mail is
# configured).
ephemeral "random_password" "initial" {
  for_each = local.users
  length   = 24
}

resource "nextcloud_user" "this" {
  for_each     = local.users
  user_id      = each.key
  display_name = each.value.name
  email        = each.value.email
  quota        = "10 GB"
  enabled      = each.value.enabled
  groups       = [for g in each.value.groups : nextcloud_group.this[g].group_id]

  password_wo         = ephemeral.random_password.initial[each.key].result
  password_wo_version = 1 # bump to set a new random password
}

resource "nextcloud_folder" "team" {
  for_each = local.team_folders
  path     = each.value
}

resource "nextcloud_share" "team" {
  for_each    = local.team_folders
  path        = nextcloud_folder.team[each.key].path
  share_type  = "group"
  share_with  = nextcloud_group.this[each.key].group_id
  permissions = ["read", "update", "create", "delete"]
}

# Audit log of logins, file and sharing events (data/audit.log by default).
resource "nextcloud_app" "admin_audit" {
  app_id = "admin_audit"
}

# New public links expire after 14 days unless the sharer picks a date.
resource "nextcloud_app_config" "link_expiry" {
  app   = "core"
  key   = "shareapi_default_expire_date"
  value = "yes"
}

resource "nextcloud_app_config" "link_expiry_days" {
  app   = "core"
  key   = "shareapi_expire_after_n_days"
  value = "14"
}
