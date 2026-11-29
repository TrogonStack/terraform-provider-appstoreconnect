resource "appstoreconnect_bundle_id" "app" {
  identifier = "com.example.app"
  name       = "Example"
  platform   = "IOS"

  lifecycle {
    prevent_destroy = true
  }
}
