package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const appInfoLocalizationAddress = "appstoreconnect_app_info_localization.test"

func appInfoLocalizationConfig(appID, locale, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_info_localization" "test" {
  app_id = %q
  locale = %q
%s}
`, appID, locale, body)
}

func expectNoAppInfoLocalizations(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.appMetadata.localizations); n != 0 {
			return fmt.Errorf("expected every app info localization to be deleted, %d remain", n)
		}
		return nil
	}
}

func TestAccAppInfoLocalization_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	otherAppID := fake.addApp(appAttributes{Name: "Example Pro", BundleID: "com.example.app.pro"})
	fake.addAppInfo(appID, "READY_FOR_DISTRIBUTION")
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	fake.addAppInfo(otherAppID, "PREPARE_FOR_SUBMISSION")

	full := `
  name               = "Example App"
  subtitle           = "Does examples"
  privacy_policy_url = "https://example.com/privacy"
`
	trimmed := `
  name               = "Example App 2"
  privacy_policy_url = "https://example.com/privacy"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoAppInfoLocalizations(fake),
		Steps: []resource.TestStep{
			{
				Config: appInfoLocalizationConfig(appID, "en-US", full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(appInfoLocalizationAddress, "id"),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "app_id", appID),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "app_info_id", editable),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "locale", "en-US"),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "name", "Example App"),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "subtitle", "Does examples"),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "privacy_policy_url", "https://example.com/privacy"),
					resource.TestCheckNoResourceAttr(appInfoLocalizationAddress, "privacy_choices_url"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.appMetadata.localizationReads != 0 {
							return fmt.Errorf("expected create to build state from the write response, got %d reads", fake.appMetadata.localizationReads)
						}
						return nil
					},
				),
			},
			{
				Config: appInfoLocalizationConfig(appID, "en-US", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appInfoLocalizationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "name", "Example App 2"),
					resource.TestCheckNoResourceAttr(appInfoLocalizationAddress, "subtitle"),
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "app_info_id", editable),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.appMetadata.lastLocalizationUpdate
						subtitle, hasSubtitle := sent["subtitle"]
						if len(sent) != 2 || sent["name"] == nil || *sent["name"] != "Example App 2" || !hasSubtitle || subtitle != nil {
							return fmt.Errorf("expected only the new name and a null subtitle to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      appInfoLocalizationAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      appInfoLocalizationAddress,
				ImportState:       true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) { return appID + "/en-US", nil },
				ImportStateVerify: true,
			},
			{
				Config: appInfoLocalizationConfig(appID, "de-DE", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appInfoLocalizationAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(appInfoLocalizationAddress, "locale", "de-DE"),
			},
			{
				Config: appInfoLocalizationConfig(otherAppID, "de-DE", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appInfoLocalizationAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(appInfoLocalizationAddress, "app_id", otherAppID),
			},
		},
	})
}

func TestAccAppInfoLocalization_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	config := appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, localization := range fake.appMetadata.localizations {
						localization.attributes.Name = "Changed elsewhere"
						localization.attributes.Subtitle = "Elsewhere"
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appInfoLocalizationAddress, "name", "Example App"),
					resource.TestCheckNoResourceAttr(appInfoLocalizationAddress, "subtitle"),
				),
			},
		},
	})
}

func TestAccAppInfoLocalization_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	config := appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.appMetadata.localizations)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet(appInfoLocalizationAddress, "id"),
			},
		},
	})
}

func TestAccAppInfoLocalization_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoAppInfoLocalizations(fake),
		Steps: []resource.TestStep{
			{
				Config: appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.deleteReportsNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccAppInfoLocalization_ExistingLocaleFailsWithImportHint(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	appInfoID := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	fake.addAppInfoLocalization(appInfoID, appInfoLocalizationAttributes{Locale: "en-US", Name: "Created by App Store Connect"})

	config := appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+app\s+info\s+localization\s+for\s+the\s+locale\s+"en-US".*terraform\s+import\s+<address>.*` + appID + `/en-US`),
			},
			{
				Config:             config,
				ResourceName:       appInfoLocalizationAddress,
				ImportState:        true,
				ImportStateId:      appID + "/en-US",
				ImportStatePersist: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appInfoLocalizationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(appInfoLocalizationAddress, "name", "Example App"),
			},
		},
	})
}

func TestAccAppInfoLocalization_CreateAdoptsLocalizationAfterServerError(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	appInfoID := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	for _, locale := range []string{"de-DE", "fr-FR", "en-GB"} {
		fake.addAppInfoLocalization(appInfoID, appInfoLocalizationAttributes{Locale: locale, Name: "Example"})
	}
	fake.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if n := len(fake.appMetadata.localizations); n != 4 {
						return fmt.Errorf("expected the failed create to leave exactly one new localization, got %d", n)
					}
					id := s.RootModule().Resources[appInfoLocalizationAddress].Primary.ID
					if localization, ok := fake.appMetadata.localizations[id]; !ok || localization.attributes.Locale != "en-US" {
						return fmt.Errorf("expected state to adopt the localization the failed create persisted, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

func TestAccAppInfoLocalization_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	fake.createFailure = createFailsBeforePersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
				ExpectError: regexp.MustCompile(`HTTP\s+500:\s+UNEXPECTED_ERROR:\s+An\s+unexpected\s+error\s+occurred`),
			},
		},
	})
}

func TestAccAppInfoLocalization_NoEditableAppInfo(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "READY_FOR_DISTRIBUTION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)No\s+Editable\s+App\s+Info.*no\s+app\s+info\s+in\s+an\s+editable\s+state`),
			},
		},
	})
}

func TestAccAppInfoLocalization_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoLocalizationConfig(appID, "en-US", `  name = ""`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)name.*at least 1`),
			},
			{
				Config:      appInfoLocalizationConfig(appID, "", `  name = "Example App"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)locale.*at least 1`),
			},
			{
				Config:      testProviderConfig + fmt.Sprintf("resource \"appstoreconnect_app_info_localization\" \"test\" {\n  app_id = %q\n  locale = \"en-US\"\n}\n", appID),
				ExpectError: regexp.MustCompile(`(?s)name.*required`),
			},
		},
	})
}

func TestAccAppInfoLocalization_ImportByAppAndLocale(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	appInfoID := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	for _, locale := range []string{"de-DE", "fr-FR", "en-GB"} {
		fake.addAppInfoLocalization(appInfoID, appInfoLocalizationAttributes{Locale: locale, Name: "Example"})
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
			},
			{
				ResourceName:      appInfoLocalizationAddress,
				ImportState:       true,
				ImportStateId:     appID + "/en-US",
				ImportStateVerify: true,
			},
			{
				ResourceName:  appInfoLocalizationAddress,
				ImportState:   true,
				ImportStateId: appID + "/en",
				ExpectError:   regexp.MustCompile(`has\s+no\s+localization\s+for\s+the\s+locale\s+"en"`),
			},
			{
				ResourceName:  appInfoLocalizationAddress,
				ImportState:   true,
				ImportStateId: appID + "/",
				ExpectError:   regexp.MustCompile(`expected\s+an\s+app\s+info\s+localization\s+ID\s+or\s+<app_id>/<locale>`),
			},
		},
	})
}

func TestParseAppInfoLocalizationImportID(t *testing.T) {
	for raw, want := range map[string]appInfoLocalizationImportID{
		"AIL1":               {id: "AIL1"},
		"1234567890/en-US":   {appID: "1234567890", locale: "en-US"},
		"1234567890/zh-Hans": {appID: "1234567890", locale: "zh-Hans"},
	} {
		got, err := parseAppInfoLocalizationImportID(raw)
		if err != nil || got != want || got.String() != raw {
			t.Fatalf("parsing %q: expected %+v, got %+v (%v)", raw, want, got, err)
		}
	}
	for _, raw := range []string{"", "/en-US", "1234567890/"} {
		if _, err := parseAppInfoLocalizationImportID(raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}
