# Invoke explicitly with terraform apply -invoke=action.appstoreconnect_upload_ipa.delivery
action "appstoreconnect_upload_ipa" "delivery" {
  config {
    app_id       = "1234567890"
    platform     = "IOS"
    file         = "build/Example.ipa"
    sha256       = var.expected_sha256
    version      = "1.0"
    build_number = "42"
  }
}

variable "expected_sha256" {
  type = string
}
