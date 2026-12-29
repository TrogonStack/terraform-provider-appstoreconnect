package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const inAppPurchaseAddress = "appstoreconnect_in_app_purchase.test"

func inAppPurchaseConfig(appID, productID, purchaseType, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_in_app_purchase" "test" {
  app_id               = %q
  product_id           = %q
  in_app_purchase_type = %q
%s}
`, appID, productID, purchaseType, body)
}

func expectNoInAppPurchases(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.inAppPurchases.purchases); n != 0 {
			return fmt.Errorf("expected every in-app purchase to be deleted, %d remain", n)
		}
		return nil
	}
}

func TestAccInAppPurchase_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	full := `
  name            = "Full Version"
  review_note     = "Open the shop."
  family_sharable = true
`
	trimmed := `
  name = "Full Version 2"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoInAppPurchases(fake),
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(inAppPurchaseAddress, "id"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "app_id", appID),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "product_id", "com.example.app.full"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "name", "Full Version"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "in_app_purchase_type", "NON_CONSUMABLE"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "review_note", "Open the shop."),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "family_sharable", "true"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "state", "MISSING_METADATA"),
				),
			},
			{
				Config: inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchaseAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "name", "Full Version 2"),
					resource.TestCheckNoResourceAttr(inAppPurchaseAddress, "review_note"),
					resource.TestCheckResourceAttr(inAppPurchaseAddress, "family_sharable", "false"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.inAppPurchases.lastPurchaseUpdate
						note, hasNote := sent["reviewNote"]
						if len(sent) != 3 || sent["name"] != "Full Version 2" || !hasNote || note != nil || sent["familySharable"] != false {
							return fmt.Errorf("expected the new name, a null review note and family sharing off, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      inAppPurchaseAddress,
				ImportState:       true,
				ImportStateIdFunc: func(s *terraform.State) (string, error) { return appID + "/" + s.RootModule().Resources[inAppPurchaseAddress].Primary.ID, nil },
				ImportStateVerify: true,
			},
			{
				ResourceName:      inAppPurchaseAddress,
				ImportState:       true,
				ImportStateId:     appID + "/com.example.app.full",
				ImportStateVerify: true,
			},
			{
				Config: inAppPurchaseConfig(appID, "com.example.app.full", "CONSUMABLE", trimmed),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchaseAddress, plancheck.ResourceActionReplace),
					},
				},
				// The fake, as App Store Connect, keeps a product ID taken
				// until the old purchase is gone; Terraform deletes first.
				Check: resource.TestCheckResourceAttr(inAppPurchaseAddress, "in_app_purchase_type", "CONSUMABLE"),
			},
		},
	})
}

func TestAccInAppPurchase_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	config := inAppPurchaseConfig(appID, "com.example.app.coins", "CONSUMABLE", `  name = "Coins"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, p := range fake.inAppPurchases.purchases {
						p.attributes.Name = "Changed"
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
					clear(fake.inAppPurchases.purchases)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccInAppPurchase_DuplicateProductIDPointsToImport(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addInAppPurchase(appID, inAppPurchaseAttributes{Name: "Full", ProductID: "com.example.app.full", InAppPurchaseType: "NON_CONSUMABLE"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", `  name = "Full"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)terraform\s+import\s+<address>\s+` + appID + `/com\.example\.app\.full`),
			},
		},
	})
}

func TestAccInAppPurchase_CreateFailureAdoptsStoredPurchase(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", `  name = "Full"`+"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(inAppPurchaseAddress, "id"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.inAppPurchases.purchaseCreates != 1 || len(fake.inAppPurchases.purchases) != 1 {
							return fmt.Errorf("expected one stored purchase from one create, got %d creates and %d purchases", fake.inAppPurchases.purchaseCreates, len(fake.inAppPurchases.purchases))
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccInAppPurchase_CreateFailureWithDifferentPurchaseIsNotAdopted(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.failRequest("POST", "/v2/inAppPurchases", 0, 500)
	fake.addInAppPurchase(appID, inAppPurchaseAttributes{Name: "Other", ProductID: "com.example.app.full", InAppPurchaseType: "CONSUMABLE"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", `  name = "Full"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)exists\s+with\s+different\s+values`),
			},
		},
	})
}

func TestAccInAppPurchase_InvalidInputsFailAtPlan(t *testing.T) {
	setupFake(t)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchaseConfig("APP1", "com.example.app.full", "AUTO_RENEWABLE", `  name = "Full"`+"\n"),
				ExpectError: regexp.MustCompile(`in_app_purchase_type`),
				PlanOnly:    true,
			},
			{
				Config:      inAppPurchaseConfig("APP1", "com.example.app.full", "CONSUMABLE", `  name = "Full"`+"\n  review_note = \"\"\n"),
				ExpectError: regexp.MustCompile(`review_note`),
				PlanOnly:    true,
			},
		},
	})
}

func TestAccInAppPurchase_ImportErrors(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	config := inAppPurchaseConfig(appID, "com.example.app.full", "NON_CONSUMABLE", `  name = "Full"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        config,
				ResourceName:  inAppPurchaseAddress,
				ImportState:   true,
				ImportStateId: "IAP1",
				ExpectError:   regexp.MustCompile(`expected <app_id>/<in_app_purchase_id>`),
			},
			{
				Config:        config,
				ResourceName:  inAppPurchaseAddress,
				ImportState:   true,
				ImportStateId: appID + "/com.example.app.missing",
				ExpectError:   regexp.MustCompile(`has\s+no\s+in-app\s+purchase`),
			},
		},
	})
}

func TestPurchaseRecoveryAndImportIDCollision(t *testing.T) {
	items := []inAppPurchaseResource{
		{ID: "123", Attributes: inAppPurchaseAttributes{ProductID: "first"}},
		{ID: "456", Attributes: inAppPurchaseAttributes{ProductID: "123"}},
	}
	if got, err := matchInAppPurchase(items[:1], "123", false); err != nil || got != nil {
		t.Fatal("create recovery adopted an unrelated Apple ID")
	}
	if got, err := matchInAppPurchase(items, "123", false); err != nil || got == nil || got.ID != "456" {
		t.Fatal("create recovery must match the product ID")
	}
	if _, err := matchInAppPurchase(items, "123", true); err == nil {
		t.Fatal("import accepted an ambiguous identifier")
	}
}
