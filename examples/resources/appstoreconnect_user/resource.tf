data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

# Adopts the team user whose username is this email address. The user must
# already exist: invite them with appstoreconnect_user_invitation first.
resource "appstoreconnect_user" "teammate" {
  email = "person@example.com"
  roles = ["APP_MANAGER", "DEVELOPER"]

  visible_app_ids = [data.appstoreconnect_app.example.id]

  # Destroying this resource only forgets the user by default. Uncomment to
  # remove the person from the team on destroy.
  # remove_from_team_on_destroy = true
}
