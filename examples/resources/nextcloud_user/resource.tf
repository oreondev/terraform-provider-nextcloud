resource "nextcloud_user" "jane" {
  user_id      = "jane"
  display_name = "Jane Doe"
  email        = "jane@example.com" # with no password, Nextcloud mails a link to set one
  quota        = "10 GB"
  groups       = [nextcloud_group.engineering.group_id]
}
