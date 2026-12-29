data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_in_app_purchase" "full_version" {
  app_id               = data.appstoreconnect_app.example.id
  product_id           = "com.example.app.full_version"
  name                 = "Full Version"
  in_app_purchase_type = "NON_CONSUMABLE"
  review_note          = "Tap Unlock on the title screen to see the offer."
  family_sharable      = false
}
