data "nextcloud_server" "this" {}

output "nextcloud_version" {
  value = data.nextcloud_server.this.version
}
