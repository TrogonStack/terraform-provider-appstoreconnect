resource "appstoreconnect_in_app_purchase_price_schedule" "full_version" {
  in_app_purchase_id = appstoreconnect_in_app_purchase.full_version.id
  base_territory     = "USA"
  customer_price     = "7.99"
}
