# Changelog

## Unreleased

## 0.2.0

### Breaking for outputs

- `nextcloud_share`: `token` and `url` are now sensitive, since anyone with a
  link can open the share. An output that references either now needs
  `sensitive = true`, or Terraform refuses to plan.
- After the upgrade, the first plan shows no resource changes but
  `terraform plan -detailed-exitcode` returns 2 once, because the output's
  sensitive flag changes. One apply with no resource changes clears it.
  Pipelines that treat exit code 2 as drift will flag this run.

### Fixes

- `nextcloud_user`: users are now created one at a time. With Terraform's
  default parallelism, Nextcloud 35 on PostgreSQL could fail a
  `POST /cloud/users` with HTTP 400 (OCS 101) after writing the account
  (SQLSTATE 3B001 in the DAV address-book sync), leaving it without display
  name, e-mail, quota or groups; the next apply then failed with OCS 102
  "User already exists". Other operations still run in parallel.
- `nextcloud_user`: when a create fails that way anyway (OCS 101, a server
  error or no response) and the account turns out to exist, having not existed
  just before, the provider applies the remaining settings and manages the
  account, with a warning. The create request is never sent twice.
- `nextcloud_user`: creating a user whose ID already exists now fails before
  sending the create, with a `terraform import` hint (replace the resource
  address placeholder with your own). An account
  left half-created by 0.1.0 can be imported and finished by the next apply.

### Features

- `nextcloud_user` and `nextcloud_share`: write-only `password_wo` with
  `password_wo_version`, so a password never reaches the plan or state. It is
  sent on create and again only when `password_wo_version` changes. Needs
  Terraform 1.11 or later. `password` still works and conflicts with
  `password_wo`.
- New example `examples/users-groups-shares`: users with an `enabled` flag for
  leavers, groups, team folders shared with groups, `admin_audit` and a
  default link expiry, with notes on offboarding and destroy.

## 0.1.0

First release.

- Resources `nextcloud_user`, `nextcloud_group`, `nextcloud_app`, `nextcloud_app_config`, `nextcloud_folder` and
  `nextcloud_share`, all importable.
- Data sources `nextcloud_server` and `nextcloud_user`.
- Provider settings from `NEXTCLOUD_URL`, `NEXTCLOUD_USERNAME`, `NEXTCLOUD_PASSWORD` and
  `NEXTCLOUD_INSECURE_SKIP_VERIFY`.
