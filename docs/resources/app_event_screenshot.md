# appstoreconnect_app_event_screenshot

Reserve, upload and commit an image for an event localization. The provider verifies the local SHA-256 before reservation and waits for COMPLETE. Apple does not return a source checksum. Changes require replacement.

```hcl
resource "appstoreconnect_app_event_screenshot" "card" {
  app_event_localization_id = appstoreconnect_app_event_localization.primary.id
  asset_type                = "EVENT_CARD"
  file                      = "card.png"
  sha256                    = filesha256("card.png")
}
```

Use EVENT_DETAILS_PAGE for the portrait image. This resource never submits an event.
