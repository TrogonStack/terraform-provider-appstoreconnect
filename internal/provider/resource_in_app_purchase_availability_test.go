package provider

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const inAppPurchaseAvailabilityAddress = "appstoreconnect_in_app_purchase_availability.test"

func inAppPurchaseAvailabilityConfig(purchaseID string, availableInNewTerritories bool, territories ...string) string {
	quoted := make([]string, 0, len(territories))
	for _, territory := range territories {
		quoted = append(quoted, fmt.Sprintf("%q", territory))
	}
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_in_app_purchase_availability" "test" {
  in_app_purchase_id           = %q
  available_in_new_territories = %t
  available_territories        = [%s]
}
`, purchaseID, availableInNewTerritories, strings.Join(quoted, ", "))
}

func expectInAppPurchaseAvailability(fake *fakeAppStoreConnect, purchaseID string, availableInNewTerritories bool, territories ...string) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		a, ok := fake.inAppPurchases.availabilities[purchaseID]
		if !ok {
			return fmt.Errorf("expected an availability for %s", purchaseID)
		}
		if a.availableInNewTerritories != availableInNewTerritories || !slices.Equal(a.territories, slices.Sorted(slices.Values(territories))) {
			return fmt.Errorf("expected available_in_new_territories=%t in %v, got %+v", availableInNewTerritories, territories, a)
		}
		return nil
	}
}

func TestAccInAppPurchaseAvailability_Lifecycle(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectInAppPurchaseAvailability(fake, purchaseID, false, "GBR", "USA"),
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseAvailabilityConfig(purchaseID, true, "USA", "CAN", "FRA"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchaseAvailabilityAddress, "id", purchaseID),
					resource.TestCheckResourceAttr(inAppPurchaseAvailabilityAddress, "available_in_new_territories", "true"),
					resource.TestCheckResourceAttr(inAppPurchaseAvailabilityAddress, "available_territories.#", "3"),
					resource.TestCheckTypeSetElemAttr(inAppPurchaseAvailabilityAddress, "available_territories.*", "FRA"),
					expectInAppPurchaseAvailability(fake, purchaseID, true, "CAN", "FRA", "USA"),
				),
			},
			{
				Config: inAppPurchaseAvailabilityConfig(purchaseID, false, "USA", "GBR"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchaseAvailabilityAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: expectInAppPurchaseAvailability(fake, purchaseID, false, "GBR", "USA"),
			},
			{
				Config:   inAppPurchaseAvailabilityConfig(purchaseID, false, "GBR", "USA"),
				PlanOnly: true,
			},
			{
				ResourceName:      inAppPurchaseAvailabilityAddress,
				ImportState:       true,
				ImportStateId:     purchaseID,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccInAppPurchaseAvailability_EveryTerritoryFromDataSource(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	config := testProviderConfig + fmt.Sprintf(`
data "appstoreconnect_territories" "all" {}

resource "appstoreconnect_in_app_purchase_availability" "test" {
  in_app_purchase_id           = %q
  available_in_new_territories = true
  available_territories        = data.appstoreconnect_territories.all.ids
}
`, purchaseID)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.appstoreconnect_territories.all", "ids.#", "5"),
					resource.TestCheckResourceAttr(inAppPurchaseAvailabilityAddress, "available_territories.#", "5"),
					expectInAppPurchaseAvailability(fake, purchaseID, true, "CAN", "DEU", "FRA", "GBR", "USA"),
				),
			},
			{Config: config, PlanOnly: true},
		},
	})
}

func TestAccInAppPurchaseAvailability_ExistingAvailabilityFailsWithImportHint(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.setInAppPurchaseAvailability(purchaseID, true, "USA")
	config := inAppPurchaseAvailabilityConfig(purchaseID, true, "USA", "CAN")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+availability.*terraform\s+import`),
			},
			{
				Config:             config,
				ResourceName:       inAppPurchaseAvailabilityAddress,
				ImportState:        true,
				ImportStateId:      purchaseID,
				ImportStatePersist: true,
			},
			{
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  expectInAppPurchaseAvailability(fake, purchaseID, true, "CAN", "USA"),
			},
		},
	})
}

func TestAccInAppPurchaseAvailability_DriftIsReported(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	config := inAppPurchaseAvailabilityConfig(purchaseID, false, "USA")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { fake.setInAppPurchaseAvailability(purchaseID, false, "USA", "CAN") },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  expectInAppPurchaseAvailability(fake, purchaseID, false, "USA"),
			},
		},
	})
}

func TestAccInAppPurchaseAvailability_RefusedTerritoryFailsTheApply(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.inAppPurchases.refusedTerritories = []string{"FRA"}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchaseAvailabilityConfig(purchaseID, false, "USA", "FRA"),
				ExpectError: regexp.MustCompile(`availability\s+was\s+not\s+stored\s+as\s+sent`),
			},
		},
	})
}

func TestAccInAppPurchaseAvailability_EmptySetAndNullData(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.inAppPurchases.missingAsNull = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inAppPurchaseAvailabilityConfig(purchaseID, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchaseAvailabilityAddress, "available_territories.#", "0"),
					expectInAppPurchaseAvailability(fake, purchaseID, false),
				),
			},
		},
	})
}

func TestAccInAppPurchaseAvailability_RefusedNewTerritoriesFails(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.inAppPurchases.refuseNewTerritories = true
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      inAppPurchaseAvailabilityConfig(purchaseID, true, "USA"),
			ExpectError: regexp.MustCompile("available_in_new_territories"),
		}},
	})
}
