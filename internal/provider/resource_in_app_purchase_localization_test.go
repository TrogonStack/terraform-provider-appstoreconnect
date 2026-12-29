package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const inAppPurchaseLocalizationAddress = "appstoreconnect_in_app_purchase_localization.test"

func inAppPurchaseLocalizationConfig(purchaseID, locale, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_in_app_purchase_localization" "test" {
  in_app_purchase_id = %q
  locale             = %q
%s}
`, purchaseID, locale, body)
}

func setupInAppPurchase(t *testing.T) (*fakeAppStoreConnect, string, string) {
	t.Helper()
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	purchaseID := fake.addInAppPurchase(appID, inAppPurchaseAttributes{Name: "Full", ProductID: "com.example.app.full", InAppPurchaseType: "NON_CONSUMABLE"})
	return fake, appID, purchaseID
}

func TestAccInAppPurchaseLocalization_Lifecycle(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	otherID := fake.addInAppPurchase("APP-OTHER", inAppPurchaseAttributes{Name: "Coins", ProductID: "com.example.app.coins", InAppPurchaseType: "CONSUMABLE"})

	full := `
  name        = "Full Version"
  description = "Opens every level."
`
	trimmed := `
  name = "Full Version 2"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if n := len(fake.inAppPurchases.localizations); n != 0 {
				return fmt.Errorf("expected every localization to be deleted, %d remain", n)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseLocalizationConfig(purchaseID, "en-US", full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(inAppPurchaseLocalizationAddress, "id"),
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "in_app_purchase_id", purchaseID),
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "name", "Full Version"),
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "description", "Opens every level."),
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "state", "PREPARE_FOR_SUBMISSION"),
				),
			},
			{
				Config: inAppPurchaseLocalizationConfig(purchaseID, "en-US", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchaseLocalizationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "name", "Full Version 2"),
					resource.TestCheckNoResourceAttr(inAppPurchaseLocalizationAddress, "description"),
					resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "in_app_purchase_id", purchaseID),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.inAppPurchases.lastLocalizationEdit
						description, hasDescription := sent["description"]
						if len(sent) != 2 || sent["name"] == nil || *sent["name"] != "Full Version 2" || !hasDescription || description != nil {
							return fmt.Errorf("expected only the new name and a null description to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      inAppPurchaseLocalizationAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:      inAppPurchaseLocalizationAddress,
				ImportState:       true,
				ImportStateId:     purchaseID + "/en-US",
				ImportStateVerify: true,
			},
			{
				Config: inAppPurchaseLocalizationConfig(otherID, "en-US", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchaseLocalizationAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "in_app_purchase_id", otherID),
			},
		},
	})
}

func TestAccInAppPurchaseLocalization_ExistingLocalePointsToImport(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.addInAppPurchaseLocalization(purchaseID, inAppPurchaseLocalizationAttributes{Locale: "en-US", Name: "Full"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchaseLocalizationConfig(purchaseID, "en-US", `  name = "Full"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)terraform\s+import\s+<address>\s+` + purchaseID + `/en-US`),
			},
		},
	})
}

func TestAccInAppPurchaseLocalization_CreateFailureAdoptsStoredLocalization(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.failRequest("POST", "/v1/inAppPurchaseLocalizations", 0, 500)
	fake.addInAppPurchaseLocalization(purchaseID, inAppPurchaseLocalizationAttributes{Locale: "en-US", Name: "Full", State: "PREPARE_FOR_SUBMISSION"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseLocalizationConfig(purchaseID, "en-US", `  name = "Full"`+"\n"),
				Check:  resource.TestCheckResourceAttr(inAppPurchaseLocalizationAddress, "name", "Full"),
			},
		},
	})
}

func TestAccInAppPurchaseLocalization_DriftAndDeletionAreReported(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	config := inAppPurchaseLocalizationConfig(purchaseID, "en-US", `  name = "Full"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, l := range fake.inAppPurchases.localizations {
						l.attributes.Description = "Changed"
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.inAppPurchases.localizations)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
