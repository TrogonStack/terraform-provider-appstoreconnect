resource "appstoreconnect_bundle_id" "app" {
  identifier = "com.example.app"
  name       = "Example"
  platform   = "IOS"
}

resource "appstoreconnect_bundle_id_capability" "push" {
  bundle_id_id    = appstoreconnect_bundle_id.app.id
  capability_type = "PUSH_NOTIFICATIONS"
}

resource "appstoreconnect_bundle_id_capability" "icloud" {
  bundle_id_id    = appstoreconnect_bundle_id.app.id
  capability_type = "ICLOUD"

  settings = [{
    key = "ICLOUD_VERSION"
    options = [{
      key     = "XCODE_6"
      enabled = true
    }]
  }]
}
