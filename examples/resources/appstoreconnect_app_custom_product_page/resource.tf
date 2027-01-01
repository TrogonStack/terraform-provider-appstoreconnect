resource "appstoreconnect_app_custom_product_page" "example" {
  app_id              = "1234567890"
  template_version_id = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
  name                = "Mountain routes"
  initial_promotional_texts = {
    "en-US" = "Explore mountain routes offline."
    "fr-FR" = "Explorez les sentiers de montagne hors ligne."
  }

  lifecycle {
    prevent_destroy = true
  }
}
