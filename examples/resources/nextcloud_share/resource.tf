resource "nextcloud_share" "handbook_team" {
  path        = nextcloud_folder.handbook.path
  share_type  = "group"
  share_with  = nextcloud_group.engineering.group_id
  permissions = ["read", "update", "create", "delete"]
}

resource "nextcloud_share" "handbook_public" {
  path       = nextcloud_folder.handbook.path
  share_type = "link"
  expiration = "2027-06-30"
  label      = "Contractors"

  # Write-only (Terraform 1.11+): not stored in state. Bump the version to
  # send a new password.
  password_wo         = var.handbook_link_password
  password_wo_version = 1
}

variable "handbook_link_password" {
  type      = string
  sensitive = true
  ephemeral = true
}

output "handbook_url" {
  value     = nextcloud_share.handbook_public.url
  sensitive = true # read it with: terraform output -raw handbook_url
}
