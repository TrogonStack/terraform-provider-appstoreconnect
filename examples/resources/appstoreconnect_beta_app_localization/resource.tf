data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_beta_app_localization" "en_us" {
  app_id               = data.appstoreconnect_app.example.id
  locale               = "en-US"
  description          = "Thanks for testing Example. Tell us what breaks."
  feedback_email       = "beta@example.com"
  marketing_url        = "https://example.com"
  privacy_policy_url   = "https://example.com/privacy"
  tv_os_privacy_policy = "Example collects no personal data on tvOS."
}
