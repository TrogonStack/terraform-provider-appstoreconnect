package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func capabilityConfig(bundleIDID, capabilityType string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_bundle_id_capability" "test" {
  bundle_id_id    = %q
  capability_type = %q
}
`, bundleIDID, capabilityType)
}

func icloudConfig(bundleIDID, version string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_bundle_id_capability" "test" {
  bundle_id_id    = %q
  capability_type = "ICLOUD"
  settings = [{
    key = "ICLOUD_VERSION"
    options = [{
      key     = %q
      enabled = true
    }]
  }]
}
`, bundleIDID, version)
}

func expectNoCapabilities(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.bundleIDs().capabilities); n != 0 {
			return fmt.Errorf("expected every capability to be deleted, %d remain", n)
		}
		return nil
	}
}

func newExampleBundleID(fake *fakeAppStoreConnect) string {
	return fake.addBundleID(bundleIDAttributes{Name: "Example", Platform: "IOS", Identifier: "com.example.app"})
}

func TestAccBundleIDCapability_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	otherBundleIDID := fake.addBundleID(bundleIDAttributes{Name: "Other", Platform: "IOS", Identifier: "com.example.other"})
	// Capabilities on other bundle IDs must not confuse the lookup.
	for _, capabilityType := range []string{"MAPS", "HEALTHKIT", "PUSH_NOTIFICATIONS"} {
		fake.addCapability(otherBundleIDID, capabilityType)
	}
	fake.addCapability(bundleIDID, "MAPS")
	fake.addCapability(bundleIDID, "WALLET")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("appstoreconnect_bundle_id_capability.test", "id"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "bundle_id_id", bundleIDID),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "capability_type", "PUSH_NOTIFICATIONS"),
					resource.TestCheckNoResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.#"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if sent := fake.bundleIDs().lastCapabilityCreate; sent.Settings != nil {
							return fmt.Errorf("expected no settings to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "appstoreconnect_bundle_id_capability.test",
				ImportState:       true,
				ImportStateIdFunc: func(*terraform.State) (string, error) { return bundleIDID + "/PUSH_NOTIFICATIONS", nil },
				ImportStateVerify: true,
			},
			{
				Config: capabilityConfig(bundleIDID, "APP_GROUPS"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id_capability.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "capability_type", "APP_GROUPS"),
			},
			{
				Config: capabilityConfig(otherBundleIDID, "APP_GROUPS"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id_capability.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "bundle_id_id", otherBundleIDID),
			},
		},
	})

	fake.mu.Lock()
	defer fake.mu.Unlock()
	for _, capability := range fake.bundleIDs().capabilities {
		if capability.attributes.CapabilityType == "APP_GROUPS" {
			t.Fatalf("expected destroy to disable the managed capability, but %+v remains", capability)
		}
	}
	if n := len(fake.bundleIDs().capabilities); n != 5 {
		t.Fatalf("expected destroy to leave the five unmanaged capabilities alone, got %d", n)
	}
}

func TestAccBundleIDCapability_ChainedFromBundleID(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(s *terraform.State) error {
			if err := expectNoCapabilities(fake)(s); err != nil {
				return err
			}
			return expectNoBundleIDs(fake)(s)
		},
		Steps: []resource.TestStep{
			{
				Config: testProviderConfig + `
resource "appstoreconnect_bundle_id" "app" {
  identifier = "com.example.app"
  name       = "Example"
  platform   = "IOS"
}

resource "appstoreconnect_bundle_id_capability" "push" {
  bundle_id_id    = appstoreconnect_bundle_id.app.id
  capability_type = "PUSH_NOTIFICATIONS"
}
`,
				Check: resource.TestCheckResourceAttrPair("appstoreconnect_bundle_id_capability.push", "bundle_id_id", "appstoreconnect_bundle_id.app", "id"),
			},
		},
	})
}

func TestAccBundleIDCapability_Settings(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCapabilities(fake),
		Steps: []resource.TestStep{
			{
				Config: icloudConfig(bundleIDID, "XCODE_6"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.#", "1"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.key", "ICLOUD_VERSION"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.options.#", "1"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.options.0.key", "XCODE_6"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.options.0.enabled", "true"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.bundleIDs().lastCapabilityCreate.Settings
						if len(sent) != 1 || sent[0].Key != "ICLOUD_VERSION" || len(sent[0].Options) != 1 ||
							sent[0].Options[0].Key != "XCODE_6" || sent[0].Options[0].Enabled == nil || !*sent[0].Options[0].Enabled ||
							sent[0].Name != "" || sent[0].Description != "" || sent[0].Visible != nil || sent[0].Options[0].Name != "" {
							return fmt.Errorf("expected only the configured keys and enabled flags to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				Config: icloudConfig(bundleIDID, "XCODE_5"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id_capability.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.options.0.key", "XCODE_5"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						state := fake.bundleIDs()
						if state.capabilityUpdates != 1 || len(state.lastCapabilityUpdate.Settings) != 1 {
							return fmt.Errorf("expected exactly one update carrying the settings, got %d: %+v", state.capabilityUpdates, state.lastCapabilityUpdate)
						}
						return nil
					},
				),
			},
			{
				// Removing settings stops managing them: no API call, no diff.
				Config: capabilityConfig(bundleIDID, "ICLOUD"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id_capability.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.#"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if n := fake.bundleIDs().capabilityUpdates; n != 1 {
							return fmt.Errorf("expected removing settings to make no API call, got %d updates", n)
						}
						return nil
					},
				),
			},
			{
				ResourceName:                         "appstoreconnect_bundle_id_capability.test",
				ImportState:                          true,
				ImportStateIdFunc:                    func(*terraform.State) (string, error) { return bundleIDID + "/ICLOUD", nil },
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "id",
			},
		},
	})
}

func TestAccBundleIDCapability_SettingsDriftIsDetected(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	config := icloudConfig(bundleIDID, "XCODE_6")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					for _, capability := range fake.bundleIDs().capabilities {
						capability.attributes.Settings = reportedSettings([]capabilitySetting{{Key: "ICLOUD_VERSION", Options: []capabilityOption{{Key: "XCODE_5", Enabled: new(true)}}}})
					}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr("appstoreconnect_bundle_id_capability.test", "settings.0.options.0.enabled", "true"),
			},
		},
	})
}

func TestAccBundleIDCapability_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	config := capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.bundleIDs().capabilities)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("appstoreconnect_bundle_id_capability.test", "id"),
			},
		},
	})
}

func TestAccBundleIDCapability_BundleIDDeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	config := capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
			},
			{
				// Reading the capability of a bundle ID that is gone is a 404,
				// which removes the capability from state instead of failing.
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.bundleIDs().bundleIDs)
					clear(fake.bundleIDs().capabilities)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() {
					fake.addBundleIDWithID(bundleIDID, bundleIDAttributes{Name: "Example", Platform: "IOS", Identifier: "com.example.app"})
				},
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("appstoreconnect_bundle_id_capability.test", "id"),
			},
		},
	})
}

func TestAccBundleIDCapability_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCapabilities(fake),
		Steps: []resource.TestStep{
			{
				Config: capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS"),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.bundleIDs().capabilityDeleteReportsNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccBundleIDCapability_ConfigValidation(t *testing.T) {
	invalid := map[string]struct {
		body string
		err  *regexp.Regexp
	}{
		"unknown capability type": {
			body: `capability_type = "COMMUNICATION_NOTIFICATIONS"`,
			err:  regexp.MustCompile(`value must be one of`),
		},
		"lowercase capability type": {
			body: `capability_type = "icloud"`,
			err:  regexp.MustCompile(`value must be one of`),
		},
		"unknown setting key": {
			body: `capability_type = "ICLOUD"
  settings = [{ key = "WHATEVER" }]`,
			err: regexp.MustCompile(`value must be one of`),
		},
		"unknown option key": {
			body: `capability_type = "ICLOUD"
  settings = [{ key = "ICLOUD_VERSION", options = [{ key = "XCODE_7", enabled = true }] }]`,
			err: regexp.MustCompile(`value must be one of`),
		},
		"option without enabled": {
			body: `capability_type = "ICLOUD"
  settings = [{ key = "ICLOUD_VERSION", options = [{ key = "XCODE_6" }] }]`,
			err: regexp.MustCompile(`(?s)enabled.*is\s+required`),
		},
		"setting without key": {
			body: `capability_type = "ICLOUD"
  settings = [{ options = [] }]`,
			err: regexp.MustCompile(`(?s)key.*is\s+required`),
		},
	}

	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config: testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_bundle_id_capability" "test" {
  bundle_id_id = "BID"
  %s
}
`, tc.body),
						PlanOnly:    true,
						ExpectError: tc.err,
					},
				},
			})
		})
	}
}

func TestAccBundleIDCapability_AlreadyEnabledIsRejected(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	fake.addCapability(bundleIDID, "PUSH_NOTIFICATIONS")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS"),
				ExpectError: regexp.MustCompile(`(?s)Capability Already Enabled.*ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE.*terraform\s+import\s+<address>\s+` + bundleIDID + `/PUSH_NOTIFICATIONS`),
			},
		},
	})
}

func TestAccBundleIDCapability_UnknownBundleID(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      capabilityConfig("NOSUCHID", "PUSH_NOTIFICATIONS"),
				ExpectError: regexp.MustCompile(`(?s)Unable to enable capability.*HTTP 404`),
			},
		},
	})
}

func TestAccBundleIDCapability_CreateAdoptsCapabilityAfterServerError(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	fake.addCapability(bundleIDID, "MAPS")
	fake.addCapability(bundleIDID, "WALLET")
	fake.addCapability(bundleIDID, "HEALTHKIT")
	fake.mu.Lock()
	fake.bundleIDs().capabilityCreateFailure = createFailsAfterPersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS"),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					capabilities := fake.bundleIDs().capabilities
					if len(capabilities) != 4 {
						return fmt.Errorf("expected the failed create to leave exactly one new capability, got %d", len(capabilities))
					}
					id := s.RootModule().Resources["appstoreconnect_bundle_id_capability.test"].Primary.ID
					if c, ok := capabilities[id]; !ok || c.attributes.CapabilityType != "PUSH_NOTIFICATIONS" {
						return fmt.Errorf("expected state to adopt the capability the failed create persisted, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

func TestAccBundleIDCapability_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	fake.addCapability(bundleIDID, "MAPS")
	fake.mu.Lock()
	fake.bundleIDs().capabilityCreateFailure = createFailsBeforePersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      capabilityConfig(bundleIDID, "PUSH_NOTIFICATIONS"),
				ExpectError: regexp.MustCompile(`HTTP 500:\s+UNEXPECTED_ERROR:\s+An unexpected error occurred`),
			},
		},
	})
}

func TestAccBundleIDCapability_ImportErrors(t *testing.T) {
	fake := setupFake(t)
	bundleIDID := newExampleBundleID(fake)
	fake.addCapability(bundleIDID, "MAPS")

	for name, tc := range map[string]struct {
		id  string
		err *regexp.Regexp
	}{
		"bare id":           {"CAP1", regexp.MustCompile(`expected <bundle_id_id>/<capability_type>`)},
		"missing type":      {bundleIDID + "/", regexp.MustCompile(`expected <bundle_id_id>/<capability_type>`)},
		"unknown type":      {bundleIDID + "/NOPE", regexp.MustCompile(`is not a capability type`)},
		"not enabled":       {bundleIDID + "/WALLET", regexp.MustCompile(`has no WALLET capability enabled`)},
		"unknown bundle id": {"NOSUCHID/MAPS", regexp.MustCompile(`Unable to look up capability MAPS of bundle ID NOSUCHID`)},
	} {
		t.Run(name, func(t *testing.T) {
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:        capabilityConfig(bundleIDID, "MAPS"),
						ResourceName:  "appstoreconnect_bundle_id_capability.test",
						ImportState:   true,
						ImportStateId: tc.id,
						ExpectError:   tc.err,
					},
				},
			})
		})
	}
}

func TestParseBundleIDCapabilityImportID(t *testing.T) {
	got, err := parseBundleIDCapabilityImportID("ABC123/PUSH_NOTIFICATIONS")
	if err != nil || got != (bundleIDCapabilityImportID{bundleIDID: "ABC123", capabilityType: "PUSH_NOTIFICATIONS"}) {
		t.Fatalf("unexpected result %+v (%v)", got, err)
	}
	for _, raw := range []string{"", "ABC123", "/MAPS", "ABC123/", "ABC123/maps", "ABC123/MAPS/EXTRA"} {
		if _, err := parseBundleIDCapabilityImportID(raw); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}

func TestReconcileSettings(t *testing.T) {
	yes, no := true, false
	reported := []capabilitySetting{{
		Key: "ICLOUD_VERSION",
		Options: []capabilityOption{
			{Key: "XCODE_5", Enabled: &no},
			{Key: "XCODE_6", Enabled: &yes},
		},
	}, {Key: "DATA_PROTECTION_PERMISSION_LEVEL"}}

	if got := reconcileSettings(nil, reported); got != nil {
		t.Fatalf("expected untracked settings to stay untracked, got %+v", got)
	}

	tracked := []capabilitySettingModel{{
		Key:     tfString("ICLOUD_VERSION"),
		Options: []capabilityOptionModel{{Key: tfString("XCODE_6"), Enabled: tfBool(false)}},
	}}
	got := reconcileSettings(tracked, reported)
	if len(got) != 1 || len(got[0].Options) != 1 || got[0].Options[0].Key.ValueString() != "XCODE_6" || !got[0].Options[0].Enabled.ValueBool() {
		t.Fatalf("expected only the tracked option with its reported value, got %+v", got)
	}

	missing := reconcileSettings([]capabilitySettingModel{{Key: tfString("APPLE_ID_AUTH_APP_CONSENT")}}, reported)
	if len(missing) != 0 || missing == nil {
		t.Fatalf("expected a setting the API no longer reports to be dropped, got %+v", missing)
	}
}

func tfString(v string) types.String { return types.StringValue(v) }

func tfBool(v bool) types.Bool { return types.BoolValue(v) }
