package provider

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const appAvailabilityAddress = "appstoreconnect_app_availability.test"

func appAvailabilityConfig(appID string, availableInNewTerritories bool, territories ...string) string {
	quoted := ""
	for i, territory := range territories {
		if i > 0 {
			quoted += ", "
		}
		quoted += fmt.Sprintf("%q", territory)
	}
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_availability" "test" {
  app_id                       = %q
  available_in_new_territories = %t
  territories                  = [%s]
}
`, appID, availableInNewTerritories, quoted)
}

func availableTerritories(fake *fakeAppStoreConnect, appID string) []string {
	fake.mu.Lock()
	defer fake.mu.Unlock()
	out := []string{}
	for territory, available := range fake.appMetadata.availabilities[appID].available {
		if available {
			out = append(out, territory)
		}
	}
	slices.Sort(out)
	return out
}

func TestAccAppAvailability_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appAvailabilityConfig(appID, true, "USA", "CAN"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(appAvailabilityAddress, "id"),
					resource.TestCheckResourceAttr(appAvailabilityAddress, "app_id", appID),
					resource.TestCheckResourceAttr(appAvailabilityAddress, "available_in_new_territories", "true"),
					resource.TestCheckResourceAttr(appAvailabilityAddress, "territories.#", "2"),
					resource.TestCheckTypeSetElemAttr(appAvailabilityAddress, "territories.*", "USA"),
					resource.TestCheckTypeSetElemAttr(appAvailabilityAddress, "territories.*", "CAN"),
					func(_ *terraform.State) error {
						if got := availableTerritories(fake, appID); !slices.Equal(got, []string{"CAN", "USA"}) {
							return fmt.Errorf("expected CAN and USA to be available, got %v", got)
						}
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.appMetadata.availabilityCreates != 1 {
							return fmt.Errorf("expected exactly one create, got %d", fake.appMetadata.availabilityCreates)
						}
						if len(fake.appMetadata.territoryAvailabilityOps) != 0 {
							return fmt.Errorf("expected the create to need no territory patch, got %v", fake.appMetadata.territoryAvailabilityOps)
						}
						return nil
					},
				),
			},
			{
				Config: appAvailabilityConfig(appID, true, "USA", "GBR"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAvailabilityAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: func(_ *terraform.State) error {
					if got := availableTerritories(fake, appID); !slices.Equal(got, []string{"GBR", "USA"}) {
						return fmt.Errorf("expected GBR and USA to be available, got %v", got)
					}
					fake.mu.Lock()
					defer fake.mu.Unlock()
					ops := slices.Clone(fake.appMetadata.territoryAvailabilityOps)
					slices.Sort(ops)
					if !slices.Equal(ops, []string{"CAN=false", "GBR=true"}) {
						return fmt.Errorf("expected only the two changed territories to be patched, got %v", ops)
					}
					if fake.appMetadata.availabilityCreates != 1 {
						return fmt.Errorf("expected the update to not create again, got %d creates", fake.appMetadata.availabilityCreates)
					}
					return nil
				},
			},
			{
				Config:   appAvailabilityConfig(appID, true, "GBR", "USA"),
				PlanOnly: true,
			},
			{
				ResourceName:      appAvailabilityAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAppAvailability_DestroyLeavesAvailability(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			if got := availableTerritories(fake, appID); !slices.Equal(got, []string{"USA"}) {
				return fmt.Errorf("expected destroy to leave USA available, got %v", got)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: appAvailabilityConfig(appID, false, "USA")},
		},
	})
}

func TestAccAppAvailability_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	config := appAvailabilityConfig(appID, false, "USA", "CAN")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.setTerritoryAvailable(appID, "CAN", false)
					fake.setTerritoryAvailable(appID, "FRA", true)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: func(_ *terraform.State) error {
					if got := availableTerritories(fake, appID); !slices.Equal(got, []string{"CAN", "USA"}) {
						return fmt.Errorf("expected apply to restore CAN and USA only, got %v", got)
					}
					return nil
				},
			},
		},
	})
}

func TestAccAppAvailability_EmptySet(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appAvailabilityConfig(appID, false),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appAvailabilityAddress, "territories.#", "0"),
					func(_ *terraform.State) error {
						if got := availableTerritories(fake, appID); len(got) != 0 {
							return fmt.Errorf("expected no available territory, got %v", got)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccAppAvailability_ExistingAvailabilityFailsWithImportHint(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppAvailability(appID, true, "USA")
	config := appAvailabilityConfig(appID, true, "USA", "CAN")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+app\s+availability.*terraform\s+import`),
			},
			{
				Config:             config,
				ResourceName:       appAvailabilityAddress,
				ImportState:        true,
				ImportStateId:      appID,
				ImportStatePersist: true,
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAvailabilityAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: func(_ *terraform.State) error {
					if got := availableTerritories(fake, appID); !slices.Equal(got, []string{"CAN", "USA"}) {
						return fmt.Errorf("expected CAN and USA to be available, got %v", got)
					}
					return nil
				},
			},
		},
	})
}

func TestAccAppAvailability_UnknownTerritory(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appAvailabilityConfig(appID, false, "USA", "ZZZ"),
				ExpectError: regexp.MustCompile(`(?s)Unknown\s+Territories.*no\s+territory\s+ZZZ`),
			},
		},
	})
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.appMetadata.availabilityCreates != 0 {
		t.Fatalf("expected no availability to be created for an unknown territory, got %d", fake.appMetadata.availabilityCreates)
	}
}

func TestAccAppAvailability_RefusedTerritoryIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppAvailability(appID, false, "USA")
	fake.mu.Lock()
	fake.appMetadata.refusedTerritories["FRA"] = "the app is not eligible"
	fake.mu.Unlock()

	config := appAvailabilityConfig(appID, false, "USA", "FRA")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       appAvailabilityAddress,
				ImportState:        true,
				ImportStateId:      appID,
				ImportStatePersist: true,
			},
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+set\s+the\s+territories.*FRA\s+cannot\s+be\s+made\s+available:\s+the\s+app\s+is\s+not\s+eligible`),
			},
		},
	})
}

func TestAccAppAvailability_AvailableInNewTerritoriesCannotChange(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appAvailabilityConfig(appID, true, "USA")},
			{
				Config:      appAvailabilityConfig(appID, false, "USA"),
				ExpectError: regexp.MustCompile(`(?s)Cannot\s+Change\s+Availability\s+In\s+New\s+Territories`),
			},
		},
	})
}

func TestAccAppAvailability_AppChangeReplaces(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	otherAppID := fake.addApp(appAttributes{Name: "Example Pro", BundleID: "com.example.app.pro"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appAvailabilityConfig(appID, false, "USA")},
			{
				Config: appAvailabilityConfig(otherAppID, false, "USA"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appAvailabilityAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr(appAvailabilityAddress, "app_id", otherAppID),
			},
		},
	})
}

func TestAccAppAvailability_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appAvailabilityConfig(appID, false, "usa"),
				ExpectError: regexp.MustCompile(`(?s)three\s+uppercase\s+letters`),
			},
		},
	})
}

func TestAccAppAvailability_ImportWithoutAvailability(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appAvailabilityConfig(appID, false, "USA")},
			{
				ResourceName:  appAvailabilityAddress,
				ImportState:   true,
				ImportStateId: "missing",
				ExpectError:   regexp.MustCompile(`App\s+Availability\s+Not\s+Found`),
			},
		},
	})
}
