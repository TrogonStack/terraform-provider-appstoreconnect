data "appstoreconnect_territories" "all" {}

# Sold everywhere, including territories App Store Connect adds later.
resource "appstoreconnect_in_app_purchase_availability" "full_version" {
  in_app_purchase_id           = appstoreconnect_in_app_purchase.full_version.id
  available_in_new_territories = true
  available_territories        = data.appstoreconnect_territories.all.ids
}
