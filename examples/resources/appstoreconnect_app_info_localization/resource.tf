data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_app_info_localization" "de_de" {
  app_id             = data.appstoreconnect_app.example.id
  locale             = "de-DE"
  name               = "Beispiel App"
  subtitle           = "Zeigt Beispiele"
  privacy_policy_url = "https://example.com/de/privacy"
}
