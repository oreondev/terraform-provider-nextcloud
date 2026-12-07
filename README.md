# Terraform provider for Nextcloud

Manage a running Nextcloud with Terraform or OpenTofu: users, groups, apps,
app configuration, folders and shares, through Nextcloud's own REST APIs (OCS
and WebDAV). No `occ`, no SSH, no database access.

```hcl
terraform {
  required_providers {
    nextcloud = {
      source = "oreondev/nextcloud"
    }
  }
}

provider "nextcloud" {
  url      = "https://cloud.example.com"
  username = "admin"
  password = var.nextcloud_app_password # an app password, not the login password
}

resource "nextcloud_group" "engineering" {
  group_id     = "engineering"
  display_name = "Engineering"
}

resource "nextcloud_user" "jane" {
  user_id      = "jane"
  display_name = "Jane Doe"
  email        = "jane@example.com"
  quota        = "10 GB"
  groups       = [nextcloud_group.engineering.group_id]
}

resource "nextcloud_folder" "handbook" {
  path = "/Shared/Handbook"
}

resource "nextcloud_share" "handbook" {
  path        = nextcloud_folder.handbook.path
  share_type  = "group"
  share_with  = nextcloud_group.engineering.group_id
  permissions = ["read", "update", "create", "delete"]
}
```

## Resources and data sources

| Name | What it manages |
| --- | --- |
| `nextcloud_user` | Accounts: display name, e-mail, quota, language, enabled, groups, password |
| `nextcloud_group` | Groups and their display names |
| `nextcloud_app` | Enabling and disabling installed apps |
| `nextcloud_app_config` | App configuration values (`occ config:app:set`) |
| `nextcloud_folder` | Folders in the provider user's files |
| `nextcloud_share` | User, group, e-mail and public link shares |
| `data.nextcloud_server` | Version and edition |
| `data.nextcloud_user` | Any user, including LDAP users |

Every resource can be imported. Full documentation is in [docs/](docs/) and on
the Terraform Registry.

## Behaviour worth knowing

- Only attributes set in the configuration are managed; unset ones keep the
  values Nextcloud has.
- `password` on `nextcloud_user` and `nextcloud_share` is sensitive, not a
  Terraform write-only argument: they are hidden in plan
  output but stored in the state and in saved plan files, so keep state in an
  encrypted backend with restricted access. Nextcloud never returns them, so a
  password changed outside Terraform is not detected.
- The `url` and `token` of a link share grant access to its files. They are
  marked sensitive from 0.2.0; treat state that contains them as confidential.
- Destroying `nextcloud_user` deletes the account and its files. To offboard
  someone, set `enabled = false` first and remove the resource only once the
  files have been transferred or retained.
- `groups` on `nextcloud_user` is the complete set: memberships not listed
  are removed, including after an import.
- User creation is serialised from 0.2.0. On Nextcloud 35 with PostgreSQL,
  parallel creation in 0.1.0 could fail with `OCS 101` and leave a
  half-created account; 0.2.0 finishes such an account and keeps it in state.
  If an account already exists before Terraform creates it, the provider stops
  and prints the `terraform import` command.
- Use `password_wo` with `password_wo_version` (Terraform 1.11 or later) to
  keep user and link-share passwords out of state.
- Nextcloud adds the `share` permission to every link share by itself, so it
  is not shown or managed for links.
- `nextcloud_folder` refuses to destroy a folder that has content unless
  `force_destroy = true`.
- Destroying `nextcloud_app` disables the app; destroying
  `nextcloud_app_config` deletes the key so the app falls back to its default.

## Compatibility

Tested against Nextcloud 32 to 35 with Terraform 1.14 and 1.16 in CI, and
end to end from the published 0.2.0 release with Terraform 1.17 and OpenTofu
1.13, on PostgreSQL and MariaDB. Users, groups, apps and app configuration need
an administrator account.

With OpenTofu, use the full source address until the provider is listed in the
OpenTofu Registry:

```hcl
nextcloud = {
  source = "registry.terraform.io/oreondev/nextcloud"
}
```

Write-only `password_wo` needs Terraform 1.11 or OpenTofu 1.11 or later.

## Developing

```sh
make build          # compile
make test           # unit tests
make testacc-up     # start Nextcloud and PostgreSQL on 127.0.0.1:8080 (docker compose)
make testacc        # acceptance tests against it
make testacc-down   # remove it
make lint docs      # golangci-lint; regenerate docs/ from the schema and examples/
```

To try a local build in your own configuration, `make install`, then point
Terraform at `$(go env GOPATH)/bin` with a `dev_overrides` block in
`~/.terraformrc`:

```hcl
provider_installation {
  dev_overrides {
    "oreondev/nextcloud" = "/home/you/go/bin"
  }
  direct {}
}
```

## License

Apache-2.0. This is an independent community project, not affiliated with or
endorsed by Nextcloud GmbH.
