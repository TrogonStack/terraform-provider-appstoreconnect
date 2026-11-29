data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_app_info" "example" {
  app_id                  = data.appstoreconnect_app.example.id
  primary_category        = "GAMES"
  primary_subcategory_one = "GAMES_PUZZLE"
  secondary_category      = "UTILITIES"
}
