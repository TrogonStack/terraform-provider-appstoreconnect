data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_app_availability" "example" {
  app_id                       = data.appstoreconnect_app.example.id
  available_in_new_territories = true
  territories                  = ["USA", "CAN", "GBR"]
}
