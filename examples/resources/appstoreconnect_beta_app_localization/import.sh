# By beta app localization ID.
terraform import appstoreconnect_beta_app_localization.en_us 00000000-0000-0000-0000-000000000000

# By app ID and exact locale, for instance to adopt the localization App Store
# Connect created for the app's primary locale.
terraform import appstoreconnect_beta_app_localization.en_us "1234567890/en-US"
