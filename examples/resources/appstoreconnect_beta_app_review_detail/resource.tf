variable "demo_account_password" {
  type      = string
  sensitive = true
}

data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_beta_app_review_detail" "example" {
  app_id                = data.appstoreconnect_app.example.id
  contact_first_name    = "Ada"
  contact_last_name     = "Lovelace"
  contact_phone         = "+15555550100"
  contact_email         = "review@example.com"
  demo_account_required = true
  demo_account_name     = "reviewer"
  demo_account_password = var.demo_account_password
  notes                 = "Sign in with the demo account to reach the beta features."
}
