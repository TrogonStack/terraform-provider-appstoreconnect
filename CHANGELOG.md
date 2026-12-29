# Changelog

## [0.3.0](https://github.com/TrogonStack/terraform-provider-appstoreconnect/compare/v0.2.0...v0.3.0) (2026-12-29)


### Features

* look up editable versions and preserve localization ownership ([fea7cc7](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/fea7cc7b2c2097c2c8996aff3e33ba979486e2f6))
* manage an app's content rights declaration ([#26](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/26)) ([f1dbf55](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/f1dbf55354e9a7add81bd2fd80039890fd77ff68))
* manage app pricing without replacing unrelated prices ([d0030f0](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/d0030f0db1389aa4e29adc21b5c53c298960c74e))
* manage App Store version localizations ([#30](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/30)) ([0b77515](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/0b775159b0d631b11643174e1bc6ca2e5b96b3d1))
* manage App Store versions and protect review credentials ([6e0092e](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/6e0092e5d43b29acbf288f8ee3582d0a792dbbd8))
* manage in-app purchases and guard price changes ([c441b17](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/c441b17ee7e5e6cb658149e44aeb5e6dee69bec3))
* manage screenshots with restricted asset uploads ([19020a9](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/19020a9001a77ee3a58747eab458b5ada4836635))
* **provider:** deliver verified IPA and Mac App Store packages ([e2f993f](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/e2f993f3aea8ab01cdbf24f69813327b2f1b5c2e))


### Bug Fixes

* list bundle ID capabilities without a limit parameter ([#23](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/23)) ([25ae5c6](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/25ae5c666a5f2e1f21500a6e082f78039e4a888d))
* retry transient authorization failures without redirects ([d557724](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/d55772407d4b7c82383f0dc5eb1ac3e66637f6e7))

## [0.2.0](https://github.com/TrogonStack/terraform-provider-appstoreconnect/compare/v0.1.0...v0.2.0) (2026-11-29)


### Features

* manage App IDs, beta testers and TestFlight review information ([#11](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/11)) ([f75241e](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/f75241e37c83a72f1a51c6826dcffc2b4b37f701))
* manage signing assets, team users and App Store app setup ([#13](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/13)) ([77541ec](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/77541ec089a19e7d53fc8fe4833062b8f4bf1813))

## 0.1.0 (2026-10-05)


### Features

* **app:** reference apps by bundle identifier instead of hardcoded App Store Connect IDs ([#2](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/2)) ([23d2cca](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/23d2cca29ce587163b027ed9e378c66478153a62))
* **beta-group:** keep TestFlight beta groups reviewable and reproducible as code ([#3](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/3)) ([48afe20](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/48afe205847f052d67e1f476df038fe301c91a9c))
* initial App Store Connect provider ([#1](https://github.com/TrogonStack/terraform-provider-appstoreconnect/issues/1)) ([119b45f](https://github.com/TrogonStack/terraform-provider-appstoreconnect/commit/119b45fc231bcafb175cdbeb77b723e77756bbec))
