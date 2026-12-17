resource "appstoreconnect_in_app_purchase_localization" "en_us" {
  in_app_purchase_id = appstoreconnect_in_app_purchase.full_version.id
  locale             = "en-US"
  name               = "Full Version"
  description        = "Unlocks every level."
}
