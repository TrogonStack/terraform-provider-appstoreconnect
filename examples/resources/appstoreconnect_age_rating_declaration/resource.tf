data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_age_rating_declaration" "example" {
  app_id                        = data.appstoreconnect_app.example.id
  advertising                   = true
  user_generated_content        = false
  violence_cartoon_or_fantasy   = "INFREQUENT_OR_MILD"
  contests                      = "NONE"
  developer_age_rating_info_url = "https://example.com/age-rating"
}
