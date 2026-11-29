package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const (
	testUDID      = "00008110-0001A2B3C4D5E6F7"
	testOtherUDID = "00008110-0009Z8Y7X6W5V4U3"
)

func deviceConfig(name, platform, udid, extra string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_device" "test" {
  name     = %q
  platform = %q
  udid     = %q
%s}
`, name, platform, udid, extra)
}

// expectEveryDeviceDisabled checks that destroy left each device registered
// and disabled, because the API cannot delete one.
func expectEveryDeviceDisabled(fake *fakeAppStoreConnect, wantDevices int) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		devices := fake.signing().devices
		if len(devices) != wantDevices {
			return fmt.Errorf("expected %d devices to remain registered, got %d", wantDevices, len(devices))
		}
		for id, d := range devices {
			if d.attributes.Status != deviceStatusDisabled {
				return fmt.Errorf("expected device %s to be disabled, got %q", id, d.attributes.Status)
			}
		}
		return nil
	}
}

func TestAccDevice_Lifecycle(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectEveryDeviceDisabled(fake, 1),
		Steps: []resource.TestStep{
			{
				Config: deviceConfig("Test Phone", "IOS", testUDID, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("appstoreconnect_device.test", "id"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "name", "Test Phone"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "platform", "IOS"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "udid", testUDID),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "status", "ENABLED"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "device_class", "IPHONE"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "model", "iPhone 15"),
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "added_date", "2026-01-01T00:00:00.000+0000"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						state := fake.signing()
						if state.deviceReads != 0 {
							return fmt.Errorf("expected create to build state from the write response, got %d reads", state.deviceReads)
						}
						if len(state.deviceUpdates) != 0 {
							return fmt.Errorf("expected no update after create, got %+v", state.deviceUpdates)
						}
						return nil
					},
				),
			},
			{
				Config: deviceConfig("Test Phone Renamed", "IOS", testUDID, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_device.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_device.test", "name", "Test Phone Renamed"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						updates := fake.signing().deviceUpdates
						last := updates[len(updates)-1]
						if last.Name == nil || *last.Name != "Test Phone Renamed" || last.Status != nil {
							return fmt.Errorf("expected only the new name to be sent, got %+v", last)
						}
						return nil
					},
				),
			},
			{
				Config: deviceConfig("Test Phone Renamed", "IOS", testUDID, "  status   = \"DISABLED\"\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_device.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_device.test", "status", "DISABLED"),
			},
			{
				Config: deviceConfig("Test Phone Renamed", "IOS", testUDID, "  status   = \"ENABLED\"\n"),
				Check:  resource.TestCheckResourceAttr("appstoreconnect_device.test", "status", "ENABLED"),
			},
			{
				ResourceName:      "appstoreconnect_device.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: deviceConfig("Test Phone Renamed", "IOS", testOtherUDID, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_device.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_device.test", "udid", testOtherUDID),
			},
			{
				// The replaced device is disabled, not removed, so registering the
				// same UDID again is a conflict.
				Config: deviceConfig("Test Phone Renamed", "UNIVERSAL", testOtherUDID, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_device.test", plancheck.ResourceActionReplace),
					},
				},
				ExpectError: regexp.MustCompile(`(?s)Device Rejected.*terraform\s+import`),
			},
		},
	})
}

func TestAccDevice_ReplacementDisablesTheOldDevice(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectEveryDeviceDisabled(fake, 2),
		Steps: []resource.TestStep{
			{Config: deviceConfig("Test Phone", "IOS", testUDID, "")},
			{
				Config: deviceConfig("Test Phone", "IOS", testOtherUDID, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					state := fake.signing()
					if state.deviceDisables != 1 {
						return fmt.Errorf("expected the replaced device to be disabled once, got %d", state.deviceDisables)
					}
					return nil
				},
			},
		},
	})
}

func TestAccDevice_DestroyDisablesInsteadOfDeleting(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := expectEveryDeviceDisabled(fake, 1)(s); err != nil {
				return err
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			state := fake.signing()
			last := state.deviceUpdates[len(state.deviceUpdates)-1]
			if last.Status == nil || *last.Status != deviceStatusDisabled || last.Name != nil {
				return fmt.Errorf("expected destroy to send only status DISABLED, got %+v", last)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: deviceConfig("Test Phone", "IOS", testUDID, "")},
		},
	})
}

func TestAccDevice_CreateAppliesConfiguredStatus(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectEveryDeviceDisabled(fake, 1),
		Steps: []resource.TestStep{
			{
				Config: deviceConfig("Test Phone", "IOS", testUDID, "  status   = \"DISABLED\"\n"),
				Check:  resource.TestCheckResourceAttr("appstoreconnect_device.test", "status", "DISABLED"),
			},
		},
	})
}

func TestAccDevice_DeletedOutOfBandDestroyIsIdempotent(t *testing.T) {
	fake := setupFake(t)
	config := deviceConfig("Test Phone", "IOS", testUDID, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.signing().devices)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("appstoreconnect_device.test", "id"),
			},
		},
	})
}

func TestAccDevice_ConfigValidation(t *testing.T) {
	invalid := map[string]struct {
		name, platform, udid, extra string
		err                         *regexp.Regexp
	}{
		"unknown platform": {"Test Phone", "TV_OS", testUDID, "", regexp.MustCompile(`value must be one of`)},
		"empty name":       {"", "IOS", testUDID, "", regexp.MustCompile(`string length must be at least 1`)},
		"empty udid":       {"Test Phone", "IOS", "", "", regexp.MustCompile(`string length must be at least 1`)},
		"unknown status":   {"Test Phone", "IOS", testUDID, "  status   = \"PENDING\"\n", regexp.MustCompile(`value must be one of`)},
	}

	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      deviceConfig(tc.name, tc.platform, tc.udid, tc.extra),
						PlanOnly:    true,
						ExpectError: tc.err,
					},
				},
			})
		})
	}
}

func TestAccDevice_DuplicateUDIDSuggestsImport(t *testing.T) {
	fake := setupFake(t)
	id := fake.addDevice(deviceAttributes{Name: "Existing", Platform: "IOS", UDID: testUDID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      deviceConfig("Test Phone", "IOS", testUDID, ""),
				ExpectError: regexp.MustCompile(`(?s)Device Rejected.*HTTP 409.*terraform\s+import\s+<address>\s+` + testUDID),
			},
			{
				ResourceName:  "appstoreconnect_device.test",
				ImportState:   true,
				ImportStateId: id,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["udid"] != testUDID || states[0].Attributes["name"] != "Existing" {
						return fmt.Errorf("expected the existing device to be imported, got %+v", states)
					}
					return nil
				},
			},
		},
	})
}

func TestAccDevice_ImportByUDID(t *testing.T) {
	fake := setupFake(t)
	// A longer UDID shares the filter prefix but must never be imported.
	fake.addDevice(deviceAttributes{Name: "Longer", Platform: "IOS", UDID: testUDID + "-2"})
	id := fake.addDevice(deviceAttributes{Name: "Existing", Platform: "IOS", UDID: testUDID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        deviceConfig("Existing", "IOS", testUDID, ""),
				ResourceName:  "appstoreconnect_device.test",
				ImportState:   true,
				ImportStateId: testUDID,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].ID != id || states[0].Attributes["udid"] != testUDID {
						return fmt.Errorf("expected the device with the exact UDID, got %+v", states)
					}
					return nil
				},
			},
		},
	})
}

func TestAccDevice_ImportMissingDevice(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        deviceConfig("Test Phone", "IOS", testUDID, ""),
				ResourceName:  "appstoreconnect_device.test",
				ImportState:   true,
				ImportStateId: "NOSUCHDEVICE",
				ExpectError:   regexp.MustCompile(`Device Not Found`),
			},
		},
	})
}

func TestAccDevice_CreateAdoptsDeviceAfterServerError(t *testing.T) {
	fake := setupFake(t)
	fake.addDevice(deviceAttributes{Name: "Other", Platform: "IOS", UDID: testUDID + "-2"})
	fake.mu.Lock()
	fake.signing().deviceCreateFailure = createFailsAfterPersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: deviceConfig("Test Phone", "IOS", testUDID, ""),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					devices := fake.signing().devices
					if len(devices) != 2 {
						return fmt.Errorf("expected the failed create to leave exactly one new device, got %d", len(devices))
					}
					id := s.RootModule().Resources["appstoreconnect_device.test"].Primary.ID
					if d, ok := devices[id]; !ok || d.attributes.UDID != testUDID {
						return fmt.Errorf("expected state to adopt the device with the exact UDID, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

func TestAccDevice_CreateDoesNotAdoptADifferentDevice(t *testing.T) {
	fake := setupFake(t)
	fake.mu.Lock()
	fake.signing().deviceCreateFailure = createFailsBeforePersisting
	fake.mu.Unlock()
	// Persisted by someone else with the same UDID but another name after the
	// failed create would be indistinguishable, so only an exact match counts.
	fake.addDevice(deviceAttributes{Name: "Someone Else", Platform: "IOS", UDID: testUDID})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      deviceConfig("Test Phone", "IOS", testUDID, ""),
				ExpectError: regexp.MustCompile(`HTTP 409`),
			},
		},
	})
}

func TestAccDevice_CreateReportsServerErrorWhenNothingWasRegistered(t *testing.T) {
	fake := setupFake(t)
	fake.addDevice(deviceAttributes{Name: "Longer", Platform: "IOS", UDID: testUDID + "-2"})
	fake.mu.Lock()
	fake.signing().deviceCreateFailure = createFailsBeforePersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      deviceConfig("Test Phone", "IOS", testUDID, ""),
				ExpectError: regexp.MustCompile(`HTTP 500:\s+UNEXPECTED_ERROR:\s+An unexpected error occurred`),
			},
		},
	})
}
