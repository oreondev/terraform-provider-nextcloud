terraform {
  required_providers {
    nextcloud = {
      source = "oreondev/nextcloud"
    }
  }
}

# Use an app password (Settings > Security > Devices & sessions) rather than
# the account password. URL, username and password can also come from
# NEXTCLOUD_URL, NEXTCLOUD_USERNAME and NEXTCLOUD_PASSWORD.
provider "nextcloud" {
  url      = "https://cloud.example.com"
  username = "admin"
  password = var.nextcloud_app_password
}

variable "nextcloud_app_password" {
  type      = string
  sensitive = true
}
