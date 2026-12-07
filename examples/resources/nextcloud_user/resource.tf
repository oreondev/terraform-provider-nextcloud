resource "nextcloud_user" "jane" {
  user_id      = "jane"
  display_name = "Jane Doe"
  email        = "jane@example.com" # with no password, Nextcloud mails a link to set one
  quota        = "10 GB"
  groups       = [nextcloud_group.engineering.group_id]
}

# A password that never lands in the plan or state (Terraform 1.11+).
# Bump password_wo_version to set a new one.
resource "nextcloud_user" "ci" {
  user_id             = "ci-bot"
  display_name        = "CI bot"
  password_wo         = var.ci_bot_password
  password_wo_version = 1
}

variable "ci_bot_password" {
  type      = string
  sensitive = true
  ephemeral = true
}
