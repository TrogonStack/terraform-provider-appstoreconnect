package provider

import (
	"fmt"
	"net/http"
	"regexp"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const appPriceScheduleAddress = "appstoreconnect_app_price_schedule.test"

func appPriceScheduleConfig(appID, territory, price string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_price_schedule" "test" {
  app_id         = %q
  base_territory = %q
  customer_price = %q
}
`, appID, territory, price)
}

func setupAppForPrices(t *testing.T) (*fakeAppStoreConnect, string) {
	t.Helper()
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	return fake, appID
}

func expectAppManualPrice(fake *fakeAppStoreConnect, appID, territory string, tier int) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		schedule, ok := fake.appPrices.schedules[appID]
		if !ok {
			return fmt.Errorf("expected a price schedule for %s", appID)
		}
		want := fakeAppPricePointID(appID, territory, tier)
		if schedule.baseTerritory != territory || len(schedule.manualPrices) != 1 || schedule.manualPrices[0].pricePointID != want {
			return fmt.Errorf("expected base territory %s with the one manual price %s, got %+v", territory, want, schedule)
		}
		return nil
	}
}

func TestAccAppPriceSchedule_Lifecycle(t *testing.T) {
	fake, appID := setupAppForPrices(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectAppManualPrice(fake, appID, "GBR", 3),
		Steps: []resource.TestStep{
			{
				Config: appPriceScheduleConfig(appID, "USA", "0"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "id", appID),
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "base_territory", "USA"),
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "customer_price", "0"),
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "price_point_id", fakeAppPricePointID(appID, "USA", 0)),
					expectAppManualPrice(fake, appID, "USA", 0),
				),
			},
			{
				Config:   appPriceScheduleConfig(appID, "USA", "0"),
				PlanOnly: true,
			},
			{
				// 8 is the price point 8.0: the same number keeps the
				// configured spelling and plans no change afterwards.
				Config: appPriceScheduleConfig(appID, "USA", "8"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appPriceScheduleAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "customer_price", "8"),
					expectAppManualPrice(fake, appID, "USA", 5),
				),
			},
			{
				// Import writes App Store Connect's "8.0" as "8".
				ResourceName:      appPriceScheduleAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
			{
				Config: appPriceScheduleConfig(appID, "GBR", "4.99"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appPriceScheduleAddress, "base_territory", "GBR"),
					expectAppManualPrice(fake, appID, "GBR", 3),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.appPrices.scheduleCreates != 3 {
							return fmt.Errorf("expected one schedule sent per apply, got %d", fake.appPrices.scheduleCreates)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccAppPriceSchedule_ImportsFreeApp(t *testing.T) {
	fake, appID := setupAppForPrices(t)
	fake.setAppPrice(appID, "USA", 0)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appPriceScheduleConfig(appID, "USA", "0"),
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+price\s+schedule.*terraform\s+import`),
			},
			{
				Config:             appPriceScheduleConfig(appID, "USA", "0"),
				ResourceName:       appPriceScheduleAddress,
				ImportState:        true,
				ImportStateId:      appID,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["customer_price"] != "0" || states[0].Attributes["base_territory"] != "USA" {
						return fmt.Errorf("expected the imported price 0 in USA, got %+v", states)
					}
					return nil
				},
			},
			{
				Config:   appPriceScheduleConfig(appID, "USA", "0"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccAppPriceSchedule_DriftIsReported(t *testing.T) {
	fake, appID := setupAppForPrices(t)
	config := appPriceScheduleConfig(appID, "USA", "0.99")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { fake.setAppPrice(appID, "USA", 2) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  expectAppManualPrice(fake, appID, "USA", 1),
			},
		},
	})
}

func TestAccAppPriceSchedule_ScheduledPricesReadTheOneInEffect(t *testing.T) {
	fake, appID := setupAppForPrices(t)
	fake.setAppPrice(appID, "USA", 4)
	fake.mu.Lock()
	schedule := fake.appPrices.schedules[appID]
	schedule.manualPrices[0].endDate = "2000-01-01"
	schedule.manualPrices = append(schedule.manualPrices,
		fakeManualPrice{territory: "USA", pricePointID: fakeAppPricePointID(appID, "USA", 6), startDate: "2999-01-01"},
		fakeManualPrice{territory: "USA", pricePointID: fakeAppPricePointID(appID, "USA", 2), startDate: "2000-01-01", endDate: "2999-01-01"},
	)
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             appPriceScheduleConfig(appID, "USA", "1.99"),
				ResourceName:       appPriceScheduleAddress,
				ImportState:        true,
				ImportStateId:      appID,
				ImportStatePersist: true,
			},
			{
				Config:   appPriceScheduleConfig(appID, "USA", "1.99"),
				PlanOnly: true,
			},
			{
				Config:      appPriceScheduleConfig(appID, "USA", "7.99"),
				ExpectError: regexp.MustCompile("[Uu]nsafe price schedule update"),
			},
		},
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.appPrices.scheduleCreates != 0 {
		t.Fatal("unexpected write to an existing multi-price schedule")
	}
}

func TestAccAppPriceSchedule_UnknownPriceFails(t *testing.T) {
	_, appID := setupAppForPrices(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appPriceScheduleConfig(appID, "USA", "7.98"),
				ExpectError: regexp.MustCompile(`(?s)no\s+price\s+point\s+in\s+USA\s+with\s+the\s+customer\s+price\s+7\.98`),
			},
			{
				Config:      appPriceScheduleConfig(appID, "USA", "free"),
				ExpectError: regexp.MustCompile(`decimal\s+number`),
				PlanOnly:    true,
			},
		},
	})
}

func TestAccAppPriceSchedule_MissingScheduleAsNullData(t *testing.T) {
	fake, appID := setupAppForPrices(t)
	fake.appPrices.missingAsNull = true

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appPriceScheduleConfig(appID, "USA", "0.0"),
				Check:  expectAppManualPrice(fake, appID, "USA", 0),
			},
		},
	})
}

func TestAccAppPriceSchedule_ImportOfAnAppWithoutPriceFails(t *testing.T) {
	_, appID := setupAppForPrices(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        appPriceScheduleConfig(appID, "USA", "0"),
				ResourceName:  appPriceScheduleAddress,
				ImportState:   true,
				ImportStateId: appID,
				ExpectError:   regexp.MustCompile(`has\s+no\s+price\s+schedule`),
			},
		},
	})
}

func TestShortestPrice(t *testing.T) {
	for in, want := range map[string]string{"0.0": "0", "0": "0", "8.0": "8", "7.99": "7.99", "7.90": "7.9", "10": "10", "100.00": "100", "": ""} {
		if got := shortestPrice(in); got != want {
			t.Errorf("shortestPrice(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAppPriceSchedule_ConcurrentChangeDuringLookup(t *testing.T) {
	for _, scenario := range []string{"create", "update"} {
		t.Run(scenario, func(t *testing.T) {
			fake, appID := setupAppForPrices(t)
			var state *appPriceScheduleResourceModel
			if scenario == "update" {
				fake.setAppPrice(appID, "USA", 0)
				state = &appPriceScheduleResourceModel{
					Id: types.StringValue(appID), AppId: types.StringValue(appID),
					BaseTerritory: types.StringValue("USA"), CustomerPrice: types.StringValue("0"),
					PricePointId: types.StringValue(fakeAppPricePointID(appID, "USA", 0)),
				}
			}
			var changed atomic.Bool
			mux := http.NewServeMux()
			fake.registerAppPriceRoutes(mux)
			client, _ := newTestServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					t.Error("unexpected POST after concurrent change")
				}
				if req.URL.Path == "/v1/apps/"+appID+"/appPricePoints" && changed.CompareAndSwap(false, true) {
					if state == nil {
						fake.setAppPrice(appID, "USA", 0)
					} else {
						fake.mu.Lock()
						schedule := fake.appPrices.schedules[appID]
						schedule.manualPrices = append(schedule.manualPrices, fakeManualPrice{
							territory: "CAN", pricePointID: fakeAppPricePointID(appID, "CAN", 2),
						})
						fake.mu.Unlock()
					}
				}
				mux.ServeHTTP(w, req)
			})
			resource := appPriceScheduleResourceImpl{client: client}
			plan := appPriceScheduleResourceModel{AppId: types.StringValue(appID), BaseTerritory: types.StringValue("USA"), CustomerPrice: types.StringValue("0.99")}
			id, err := resource.apply(t.Context(), &plan, state)
			if !changed.Load() || err == nil || id != "" {
				t.Fatalf("expected refusal after concurrent change, got id %q, err %v", id, err)
			}
		})
	}
}

func TestAppPriceSchedule_RecoverFailedPost(t *testing.T) {
	for _, tc := range []struct {
		name         string
		tier         int
		failRefresh  bool
		wantRecovery bool
	}{
		{name: "different price", tier: 2},
		{name: "unreadable manual prices", tier: 1, failRefresh: true},
		{name: "matching schedule", tier: 1, wantRecovery: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake, appID := setupAppForPrices(t)
			mux := http.NewServeMux()
			fake.registerAppPriceRoutes(mux)
			var posts atomic.Int32
			var refreshed atomic.Bool
			client, _ := newTestServer(t, func(w http.ResponseWriter, req *http.Request) {
				if req.Method == http.MethodPost {
					posts.Add(1)
					fake.setAppPrice(appID, "USA", tc.tier)
					writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR", "ambiguous create")
					return
				}
				if req.URL.Path == "/v1/appPriceSchedules/"+appID+"/manualPrices" {
					refreshed.Store(true)
					if tc.failRefresh {
						writeError(w, http.StatusForbidden, "FORBIDDEN", "cannot read prices")
						return
					}
				}
				mux.ServeHTTP(w, req)
			})
			resource := appPriceScheduleResourceImpl{client: client}
			plan := appPriceScheduleResourceModel{AppId: types.StringValue(appID), BaseTerritory: types.StringValue("USA"), CustomerPrice: types.StringValue("0.99")}
			id, err := resource.apply(t.Context(), &plan, nil)
			if posts.Load() != 1 || !refreshed.Load() {
				t.Fatalf("expected one POST followed by verification, got %d POSTs, refreshed %t", posts.Load(), refreshed.Load())
			}
			if tc.wantRecovery {
				if err != nil || id != appID || plan.Id.ValueString() != appID {
					t.Fatalf("expected matching schedule, got id %q, err %v", id, err)
				}
			} else if err == nil || id != "" || !plan.Id.IsNull() {
				t.Fatalf("unverified schedule returned id %q, plan id %s, err %v", id, plan.Id, err)
			}
		})
	}
}
