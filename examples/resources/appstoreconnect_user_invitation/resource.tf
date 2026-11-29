data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

# Invite a teammate who can distribute builds to TestFlight. The invitation
# disappears from state once the person accepts it: from then on, manage them
# with appstoreconnect_user and remove this resource from the configuration.
resource "appstoreconnect_user_invitation" "teammate" {
  email      = "person@example.com"
  first_name = "Example"
  last_name  = "Person"
  roles      = ["APP_MANAGER"]

  visible_app_ids = [data.appstoreconnect_app.example.id]
}
