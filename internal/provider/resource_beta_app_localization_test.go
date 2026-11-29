package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const betaAppLocalizationAddress = "appstoreconnect_beta_app_localization.test"

func betaAppLocalizationConfig(appID, locale, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_app_localization" "test" {
  app_id = %q
  locale = %q
%s}
`, appID, locale, body)
}

func expectNoBetaAppLocalizations(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.betaAppInfo.localizations); n != 0 {
			return fmt.Errorf("expected every beta app localization to be deleted, %d remain", n)
		}
		return nil
	}
}

const betaAppLocalizationTrimmedBody = `
  description          = "Try the new beta"
  marketing_url        = "https://example.com"
  privacy_policy_url   = "https://example.com/privacy"
  tv_os_privacy_policy = "We collect nothing."
`

func TestAccBetaAppLocalization_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	otherAppID := fake.addApp(appAttributes{Name: "Example Pro", BundleID: "com.example.app.pro"})

	full := `
  description          = "Try the beta"
  feedback_email       = "beta@example.com"
  marketing_url        = "https://example.com"
  privacy_policy_url   = "https://example.com/privacy"
  tv_os_privacy_policy = "We collect nothing."
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBetaAppLocalizations(fake),
		Steps: []resource.TestStep{
			{
				Config: betaAppLocalizationConfig(appID, "en-US", full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(betaAppLocalizationAddress, "id"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "app_id", appID),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "locale", "en-US"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "description", "Try the beta"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "feedback_email", "beta@example.com"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "marketing_url", "https://example.com"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "privacy_policy_url", "https://example.com/privacy"),
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "tv_os_privacy_policy", "We collect nothing."),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.betaAppInfo.localizationReads != 0 {
							return fmt.Errorf("expected create to build state from the write response, got %d reads", fake.betaAppInfo.localizationReads)
						}
						return nil
					},
				),
			},
			{
				Config: betaAppLocalizationConfig(appID, "en-US", betaAppLocalizationTrimmedBody),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppLocalizationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "description", "Try the new beta"),
					resource.TestCheckNoResourceAttr(betaAppLocalizationAddress, "feedback_email"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.betaAppInfo.lastLocalizationUpdate
						email, hasEmail := sent["feedbackEmail"]
						if len(sent) != 2 || sent["description"] == nil || *sent["description"] != "Try the new beta" || !hasEmail || email != nil {
							return fmt.Errorf("expected only the new description and a null feedbackEmail to be sent, got %+v", sent)
						}
						for _, localization := range fake.betaAppInfo.localizations {
							if localization.attributes.FeedbackEmail != "" {
								return fmt.Errorf("expected feedbackEmail to be cleared, got %q", localization.attributes.FeedbackEmail)
							}
						}
						return nil
					},
				),
			},
			{
				ResourceName:      betaAppLocalizationAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: betaAppLocalizationConfig(appID, "de-DE", betaAppLocalizationTrimmedBody),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppLocalizationAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(betaAppLocalizationAddress, "locale", "de-DE"),
			},
			{
				Config: betaAppLocalizationConfig(otherAppID, "de-DE", betaAppLocalizationTrimmedBody),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppLocalizationAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(betaAppLocalizationAddress, "app_id", otherAppID),
			},
		},
	})
}

func TestAccBetaAppLocalization_LocaleOnly(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaAppLocalizationConfig(appID, "en-US", ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(betaAppLocalizationAddress, "description"),
					resource.TestCheckNoResourceAttr(betaAppLocalizationAddress, "feedback_email"),
				),
			},
		},
	})
}

func TestAccBetaAppLocalization_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	config := betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, localization := range fake.betaAppInfo.localizations {
						localization.attributes.Description = "Changed elsewhere"
						localization.attributes.MarketingURL = "https://example.com/elsewhere"
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppLocalizationAddress, "description", "Try the beta"),
					resource.TestCheckNoResourceAttr(betaAppLocalizationAddress, "marketing_url"),
				),
			},
		},
	})
}

func TestAccBetaAppLocalization_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	config := betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.betaAppInfo.localizations)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet(betaAppLocalizationAddress, "id"),
			},
		},
	})
}

func TestAccBetaAppLocalization_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBetaAppLocalizations(fake),
		Steps: []resource.TestStep{
			{
				Config: betaAppLocalizationConfig(appID, "en-US", ""),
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

func TestAccBetaAppLocalization_ExistingLocaleFailsWithImportHint(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	fake.addBetaAppLocalization(appID, betaAppLocalizationAttributes{Locale: "en-US", Description: "Created by App Store Connect"})

	config := betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+beta\s+app\s+localization\s+for\s+the\s+locale\s+"en-US".*terraform\s+import\s+<address>.*` + appID + `/en-US`),
			},
			{
				Config:             config,
				ResourceName:       betaAppLocalizationAddress,
				ImportState:        true,
				ImportStateId:      appID + "/en-US",
				ImportStatePersist: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppLocalizationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr(betaAppLocalizationAddress, "description", "Try the beta"),
			},
		},
	})
}

func TestAccBetaAppLocalization_CreateAdoptsLocalizationAfterServerError(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	for _, locale := range []string{"de-DE", "fr-FR", "en-GB"} {
		fake.addBetaAppLocalization(appID, betaAppLocalizationAttributes{Locale: locale})
	}
	fake.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n"),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if n := len(fake.betaAppInfo.localizations); n != 4 {
						return fmt.Errorf("expected the failed create to leave exactly one new localization, got %d", n)
					}
					id := s.RootModule().Resources[betaAppLocalizationAddress].Primary.ID
					if localization, ok := fake.betaAppInfo.localizations[id]; !ok || localization.attributes.Locale != "en-US" {
						return fmt.Errorf("expected state to adopt the localization the failed create persisted, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

func TestAccBetaAppLocalization_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	fake.createFailure = createFailsBeforePersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaAppLocalizationConfig(appID, "en-US", ""),
				ExpectError: regexp.MustCompile(`HTTP\s+500:\s+UNEXPECTED_ERROR:\s+An\s+unexpected\s+error\s+occurred`),
			},
		},
	})
}

func TestAccBetaAppLocalization_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaAppLocalizationConfig(appID, "en-US", `  description = ""`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)description.*at least 1`),
			},
			{
				Config:      betaAppLocalizationConfig(appID, "", ""),
				ExpectError: regexp.MustCompile(`(?s)locale.*at least 1`),
			},
		},
	})
}

func TestAccBetaAppLocalization_ImportByAppAndLocale(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	for _, locale := range []string{"de-DE", "fr-FR", "en-GB"} {
		fake.addBetaAppLocalization(appID, betaAppLocalizationAttributes{Locale: locale})
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n"),
			},
			{
				ResourceName:      betaAppLocalizationAddress,
				ImportState:       true,
				ImportStateId:     appID + "/en-US",
				ImportStateVerify: true,
			},
			{
				ResourceName:  betaAppLocalizationAddress,
				ImportState:   true,
				ImportStateId: appID + "/en",
				ExpectError:   regexp.MustCompile(`has\s+no\s+beta\s+app\s+localization\s+for\s+the\s+locale\s+"en"`),
			},
			{
				ResourceName:  betaAppLocalizationAddress,
				ImportState:   true,
				ImportStateId: appID + "/",
				ExpectError:   regexp.MustCompile(`expected\s+a\s+beta\s+app\s+localization\s+ID\s+or\s+<app_id>/<locale>`),
			},
		},
	})
}

func TestParseBetaAppLocalizationImportID(t *testing.T) {
	for raw, want := range map[string]betaAppLocalizationImportID{
		"BAL1":               {id: "BAL1"},
		"1234567890/en-US":   {appID: "1234567890", locale: "en-US"},
		"1234567890/zh-Hans": {appID: "1234567890", locale: "zh-Hans"},
	} {
		got, err := parseBetaAppLocalizationImportID(raw)
		if err != nil || got != want || got.String() != raw {
			t.Fatalf("parsing %q: expected %+v, got %+v (%v)", raw, want, got, err)
		}
	}
	for _, raw := range []string{"", "/en-US", "1234567890/"} {
		if _, err := parseBetaAppLocalizationImportID(raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}
