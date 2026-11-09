resource "nextcloud_share" "handbook_team" {
  path        = nextcloud_folder.handbook.path
  share_type  = "group"
  share_with  = nextcloud_group.engineering.group_id
  permissions = ["read", "update", "create", "delete"]
}

resource "nextcloud_share" "handbook_public" {
  path       = nextcloud_folder.handbook.path
  share_type = "link"
  password   = var.handbook_link_password
  expiration = "2027-06-30"
  label      = "Contractors"
}

variable "handbook_link_password" {
  type      = string
  sensitive = true
}

output "handbook_url" {
  value = nextcloud_share.handbook_public.url
}
