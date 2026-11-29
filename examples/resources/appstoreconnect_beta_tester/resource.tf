data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_beta_group" "internal" {
  app_id                   = data.appstoreconnect_app.example.id
  name                     = "Team"
  is_internal_group        = true
  has_access_to_all_builds = true
}

resource "appstoreconnect_beta_group" "external" {
  app_id = data.appstoreconnect_app.example.id
  name   = "Friends"
}

# A team user in an internal group. Import the tester first when the user is
# already a tester on the team: terraform import <address> person@example.com
resource "appstoreconnect_beta_tester" "teammate" {
  email          = "person@example.com"
  beta_group_ids = [appstoreconnect_beta_group.internal.id]
}

# An outside tester invited to an external group.
resource "appstoreconnect_beta_tester" "friend" {
  email          = "friend@example.com"
  first_name     = "Friend"
  last_name      = "Tester"
  beta_group_ids = [appstoreconnect_beta_group.external.id]
}
