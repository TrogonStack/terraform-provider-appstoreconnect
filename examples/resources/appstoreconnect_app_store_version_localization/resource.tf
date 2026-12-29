resource "appstoreconnect_app_store_version_localization" "en_us" {
  app_store_version_id = "00000000-0000-0000-0000-000000000001"
  locale               = "en-US"
  marketing_url        = "https://example.com"
  support_url          = "https://example.com/support"

  lifecycle {
    prevent_destroy = true
  }
}
