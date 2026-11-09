resource "nextcloud_app" "audit" {
  app_id = "admin_audit"
}

resource "nextcloud_app" "external_storage" {
  app_id = "files_external"
}
