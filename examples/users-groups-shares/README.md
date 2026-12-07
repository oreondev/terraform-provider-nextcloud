# Users, groups and folders shared with groups

A complete configuration for a small team:

- groups `staff`, `engineering` and `finance`;
- users from a map, each with an `enabled` flag for leavers;
- first passwords from an ephemeral `random_password`, sent through the
  write-only `password_wo`, so they never reach the plan or the state;
- one folder per team, owned by the provider's account and shared with the
  team's group;
- the `admin_audit` app (audit log of logins, file and sharing events);
- public links expire after 14 days by default.

Needs Terraform 1.11 or later (write-only attributes) and `hashicorp/random`
3.7.0 or later (ephemeral `random_password`).

## Run it against a local test server

From the repository root, start Nextcloud and PostgreSQL with the
`hack/docker-compose.yml` file (port 8080 by default):

```sh
make testacc-up NEXTCLOUD_PORT=8080
```

Then, in this folder:

```sh
export NEXTCLOUD_URL=http://127.0.0.1:8080
export NEXTCLOUD_USERNAME=admin
export NEXTCLOUD_PASSWORD=admin-test-password   # the test server's admin

terraform init
terraform apply
```

To use a provider you built yourself, `make install` at the root and add a
`dev_overrides` block to `~/.terraformrc` as the main README shows; skip
`terraform init` for the `nextcloud` provider then (it still installs
`random`).

When you are done, `terraform destroy`, then `make testacc-down
NEXTCLOUD_PORT=8080` at the root.

## Parallelism

Terraform runs up to 10 operations at once. From 0.2.0 the provider creates
users one at a time, because parallel `POST /cloud/users` calls can fail on
Nextcloud 35 with PostgreSQL and leave an account half-created; everything
else still runs in parallel. With provider 0.1.0, run the first apply with
`terraform apply -parallelism=1`.

## Offboarding

- Set `enabled = false` for a leaver. The account, its files and its shares
  stay, but it can no longer log in or sync.
- Removing a user from the map **deletes the account and all its files**.
  Move anything you need to keep first (Nextcloud's "transfer ownership",
  `occ files:transfer-ownership`, is not part of this provider).
- Removing someone from a group removes their access to that team's folder
  at the next apply. Files they put in a shared folder stay there: the folder
  belongs to the provider's account, not to them.

## These are not Team Folders

The folders here are ordinary folders in the provider account's files,
shared with a group. They are not the Team Folders app (formerly Group
folders, `groupfolders`), which has its own storage, quotas and ACLs; this
provider does not manage that app. Consequences:

- the files count against the provider account's quota, not the group's;
- if the provider account is deleted, the folders and their files go with it.

## What `terraform destroy` does

Everything in this configuration is removed from Nextcloud:

- the users are deleted **with their files**;
- the groups are deleted (users stay, minus the memberships);
- the team shares are removed, then the shared folders; a folder that has
  content is not deleted unless you set `force_destroy = true` on it, so the
  destroy stops there until you empty it or set that;
- `admin_audit` is disabled;
- the two link-expiry settings are deleted, so Nextcloud goes back to its
  defaults (no default expiry).

To stop managing something without deleting it, remove it from the state
instead: `terraform state rm 'nextcloud_user.this["alice"]'`.
