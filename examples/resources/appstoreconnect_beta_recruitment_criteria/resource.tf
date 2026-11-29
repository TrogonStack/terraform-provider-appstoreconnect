data "appstoreconnect_app" "example" {
  bundle_id = "com.example.app"
}

resource "appstoreconnect_beta_group" "public" {
  app_id              = data.appstoreconnect_app.example.id
  name                = "Public"
  public_link_enabled = true
}

# Only iPhones on iOS 17 or later, and iPads on iPadOS 16 through 18.9, can
# join through the public link.
resource "appstoreconnect_beta_recruitment_criteria" "public" {
  beta_group_id = appstoreconnect_beta_group.public.id

  device_family_os_versions = [
    {
      device_family        = "IPHONE"
      minimum_os_inclusive = "17.0"
    },
    {
      device_family        = "IPAD"
      minimum_os_inclusive = "16.0"
      maximum_os_inclusive = "18.9"
    },
  ]
}
