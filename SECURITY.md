# Security policy

## Supported versions

Security fixes are released for the latest minor version only. Upgrade to the newest release before reporting.

## Reporting a vulnerability

Please do not open a public issue. Report it privately through
[GitHub private vulnerability reporting](https://github.com/oreondev/terraform-provider-nextcloud/security/advisories/new).

Include the provider version, the Nextcloud version, the configuration that triggers the problem (without real
credentials) and what an attacker could do. We aim to acknowledge reports within three working days and to agree a
disclosure date with you once a fix is ready.

The provider stores the Nextcloud password you give it in Terraform state, like every provider. Use an app password
with the least access you can, and keep state in an encrypted backend.
