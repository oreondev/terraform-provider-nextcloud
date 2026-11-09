# Works for users from LDAP and other backends too.
data "nextcloud_user" "ceo" {
  user_id = "ceo"
}
