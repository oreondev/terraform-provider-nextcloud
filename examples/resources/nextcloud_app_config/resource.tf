# Expire public links after 14 days by default.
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
