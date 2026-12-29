package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const inAppPurchasePriceScheduleAddress = "appstoreconnect_in_app_purchase_price_schedule.test"

func inAppPurchasePriceScheduleConfig(purchaseID, territory, price string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_in_app_purchase_price_schedule" "test" {
  in_app_purchase_id = %q
  base_territory     = %q
  customer_price     = %q
}
`, purchaseID, territory, price)
}

func expectManualPrice(fake *fakeAppStoreConnect, purchaseID, territory string, tier int) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		schedule, ok := fake.inAppPurchases.schedules[purchaseID]
		if !ok {
			return fmt.Errorf("expected a price schedule for %s", purchaseID)
		}
		want := fakePricePointID(purchaseID, territory, tier)
		if schedule.baseTerritory != territory || len(schedule.manualPrices) != 1 || schedule.manualPrices[0].pricePointID != want {
			return fmt.Errorf("expected base territory %s with the one manual price %s, got %+v", territory, want, schedule)
		}
		return nil
	}
}

func TestAccInAppPurchasePriceSchedule_Lifecycle(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectManualPrice(fake, purchaseID, "GBR", 3),
		Steps: []resource.TestStep{
			{
				Config: inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.99"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "id", purchaseID),
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "base_territory", "USA"),
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "customer_price", "7.99"),
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "price_point_id", fakePricePointID(purchaseID, "USA", 4)),
					expectManualPrice(fake, purchaseID, "USA", 4),
				),
			},
			{
				// 8 is the price point 8.0: the same number keeps the
				// configured spelling and plans no change afterwards.
				Config: inAppPurchasePriceScheduleConfig(purchaseID, "USA", "8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(inAppPurchasePriceScheduleAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "customer_price", "8"),
					expectManualPrice(fake, purchaseID, "USA", 5),
				),
			},
			{
				Config:   inAppPurchasePriceScheduleConfig(purchaseID, "USA", "8"),
				PlanOnly: true,
			},
			{
				ResourceName:      inAppPurchasePriceScheduleAddress,
				ImportState:       true,
				ImportStateId:     purchaseID,
				ImportStateVerify: true,
				// Import reads App Store Connect's spelling of the price.
				ImportStateVerifyIgnore: []string{"customer_price"},
			},
			{
				Config: inAppPurchasePriceScheduleConfig(purchaseID, "GBR", "4.99"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(inAppPurchasePriceScheduleAddress, "base_territory", "GBR"),
					expectManualPrice(fake, purchaseID, "GBR", 3),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.inAppPurchases.scheduleCreates != 3 {
							return fmt.Errorf("expected one schedule sent per apply, got %d", fake.inAppPurchases.scheduleCreates)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccInAppPurchasePriceSchedule_ImportsExistingPrice(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.setInAppPurchasePrice(purchaseID, "USA", 4)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.99"),
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+price\s+schedule.*terraform\s+import`),
			},
			{
				Config:             inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.99"),
				ResourceName:       inAppPurchasePriceScheduleAddress,
				ImportState:        true,
				ImportStateId:      purchaseID,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["customer_price"] != "7.99" || states[0].Attributes["base_territory"] != "USA" {
						return fmt.Errorf("expected the imported price 7.99 in USA, got %+v", states)
					}
					return nil
				},
			},
			{
				Config:   inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.99"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccInAppPurchasePriceSchedule_DriftIsReported(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	config := inAppPurchasePriceScheduleConfig(purchaseID, "USA", "0.99")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { fake.setInAppPurchasePrice(purchaseID, "USA", 2) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  expectManualPrice(fake, purchaseID, "USA", 1),
			},
		},
	})
}

func TestAccInAppPurchasePriceSchedule_ScheduledPricesReadTheOneInEffect(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.setInAppPurchasePrice(purchaseID, "USA", 4)
	fake.mu.Lock()
	schedule := fake.inAppPurchases.schedules[purchaseID]
	schedule.manualPrices[0].endDate = "2000-01-01"
	schedule.manualPrices = append(schedule.manualPrices,
		fakeManualPrice{territory: "USA", pricePointID: fakePricePointID(purchaseID, "USA", 6), startDate: "2999-01-01"},
		fakeManualPrice{territory: "USA", pricePointID: fakePricePointID(purchaseID, "USA", 2), startDate: "2000-01-01", endDate: "2999-01-01"},
	)
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             inAppPurchasePriceScheduleConfig(purchaseID, "USA", "1.99"),
				ResourceName:       inAppPurchasePriceScheduleAddress,
				ImportState:        true,
				ImportStateId:      purchaseID,
				ImportStatePersist: true,
			},
			{
				Config:   inAppPurchasePriceScheduleConfig(purchaseID, "USA", "1.99"),
				PlanOnly: true,
			},
			{
				Config:      inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.99"),
				ExpectError: regexp.MustCompile("Unsafe price schedule update"),
			},
		},
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.inAppPurchases.scheduleCreates != 0 {
		t.Fatal("unexpected write to an existing multi-price schedule")
	}
}

func TestAccInAppPurchasePriceSchedule_UnknownPriceFails(t *testing.T) {
	_, _, purchaseID := setupInAppPurchase(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      inAppPurchasePriceScheduleConfig(purchaseID, "USA", "7.98"),
				ExpectError: regexp.MustCompile(`(?s)no\s+price\s+point\s+in\s+USA\s+with\s+the\s+customer\s+price\s+7\.98`),
			},
			{
				Config:      inAppPurchasePriceScheduleConfig(purchaseID, "USA", "$7.99"),
				ExpectError: regexp.MustCompile(`decimal\s+number`),
				PlanOnly:    true,
			},
		},
	})
}

func TestAccInAppPurchasePriceSchedule_MissingScheduleAsNullData(t *testing.T) {
	fake, _, purchaseID := setupInAppPurchase(t)
	fake.inAppPurchases.missingAsNull = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inAppPurchasePriceScheduleConfig(purchaseID, "USA", "0.0"),
				Check:  expectManualPrice(fake, purchaseID, "USA", 0),
			},
		},
	})
}

func TestCanReplaceManualPrice(t *testing.T) {
	const day = "2026-10-01"
	base := manualPrice{territory: "USA", pricePointID: "price"}
	for _, tc := range []struct {
		name   string
		prices []manualPrice
		want   bool
	}{
		{"current", []manualPrice{base}, true},
		{"expired", []manualPrice{{endDate: day}, base}, true},
		{"other territory", []manualPrice{base, {territory: "CAN", pricePointID: "manual"}}, false},
		{"scheduled", []manualPrice{base, {territory: "USA", pricePointID: "other", startDate: "2027-01-01"}}, false},
		{"ends later", []manualPrice{{territory: "USA", pricePointID: "price", endDate: "2027-01-01"}}, false},
		{"stale", []manualPrice{{territory: "USA", pricePointID: "other"}}, false},
		{"missing", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := canReplaceManualPrice(tc.prices, "USA", "price", day); got != tc.want {
				t.Errorf("got %t, want %t", got, tc.want)
			}
		})
	}
}
