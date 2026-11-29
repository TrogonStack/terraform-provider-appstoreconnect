package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func bundleIDConfig(identifier, name, platform string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_bundle_id" "test" {
  identifier = %q
  name       = %q
  platform   = %q
}
`, identifier, name, platform)
}

func expectNoBundleIDs(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.bundleIDs().bundleIDs); n != 0 {
			return fmt.Errorf("expected every bundle ID to be deleted, %d remain", n)
		}
		return nil
	}
}

func TestAccBundleID_Lifecycle(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBundleIDs(fake),
		Steps: []resource.TestStep{
			{
				Config: bundleIDConfig("com.example.app", "Example", "IOS"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("appstoreconnect_bundle_id.test", "id"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "identifier", "com.example.app"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "name", "Example"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "platform", "IOS"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "seed_id", fakeSeedID),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if reads := fake.bundleIDs().bundleIDReads; reads != 0 {
							return fmt.Errorf("expected create to build state from the write response, got %d reads", reads)
						}
						return nil
					},
				),
			},
			{
				Config: bundleIDConfig("com.example.app", "Example Renamed", "IOS"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "name", "Example Renamed"),
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "seed_id", fakeSeedID),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.bundleIDs().lastBundleIDUpdate
						if sent.Name == nil || *sent.Name != "Example Renamed" {
							return fmt.Errorf("expected the new name to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      "appstoreconnect_bundle_id.test",
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: bundleIDConfig("com.example.app.renamed", "Example Renamed", "IOS"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "identifier", "com.example.app.renamed"),
			},
			{
				Config: bundleIDConfig("com.example.app.renamed", "Example Renamed", "UNIVERSAL"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "platform", "UNIVERSAL"),
			},
		},
	})
}

func TestAccBundleID_SeedIDReplaces(t *testing.T) {
	setupFake(t)
	config := func(seedID string) string {
		return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_bundle_id" "test" {
  identifier = "com.example.app"
  name       = "Example"
  platform   = "IOS"
  seed_id    = %q
}
`, seedID)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config("SEED000001"),
				Check:  resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "seed_id", "SEED000001"),
			},
			{
				Config: config("SEED000002"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_bundle_id.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "seed_id", "SEED000002"),
			},
		},
	})
}

func TestAccBundleID_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	config := bundleIDConfig("com.example.app", "Example", "IOS")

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
					clear(fake.bundleIDs().bundleIDs)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("appstoreconnect_bundle_id.test", "id"),
			},
		},
	})
}

func TestAccBundleID_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBundleIDs(fake),
		Steps: []resource.TestStep{
			{
				Config: bundleIDConfig("com.example.app", "Example", "IOS"),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.bundleIDs().deleteReportsNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccBundleID_ConfigValidation(t *testing.T) {
	invalid := map[string]struct {
		identifier, name, platform string
		err                        *regexp.Regexp
	}{
		"identifier with a space":    {"com.example app", "Example", "IOS", regexp.MustCompile(`Invalid Bundle Identifier`)},
		"identifier with a wildcard": {"com.example.*", "Example", "IOS", regexp.MustCompile(`Invalid Bundle Identifier`)},
		"empty identifier":           {"", "Example", "IOS", regexp.MustCompile(`Invalid Bundle Identifier`)},
		"unknown platform":           {"com.example.app", "Example", "TV_OS", regexp.MustCompile(`value must be one of`)},
		"lowercase platform":         {"com.example.app", "Example", "ios", regexp.MustCompile(`value must be one of`)},
		"empty name":                 {"com.example.app", "", "IOS", regexp.MustCompile(`string length must be at least 1`)},
	}

	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      bundleIDConfig(tc.identifier, tc.name, tc.platform),
						PlanOnly:    true,
						ExpectError: tc.err,
					},
				},
			})
		})
	}
}

func TestAccBundleID_DuplicateIdentifierRejected(t *testing.T) {
	fake := setupFake(t)
	id := fake.addBundleID(bundleIDAttributes{Name: "Existing", Platform: "IOS", Identifier: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      bundleIDConfig("com.example.app", "Example", "IOS"),
				ExpectError: regexp.MustCompile(`(?s)Bundle Identifier Already Taken.*with appstoreconnect_bundle_id.test,.*\n.*identifier\s*=.*ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE.*terraform\s+import\s+<address>\s+<id>`),
			},
			{
				ResourceName:  "appstoreconnect_bundle_id.test",
				ImportState:   true,
				ImportStateId: id,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["identifier"] != "com.example.app" || states[0].Attributes["name"] != "Existing" {
						return fmt.Errorf("expected the existing bundle ID to be imported, got %+v", states)
					}
					return nil
				},
			},
		},
	})
}

func TestAppendBundleIDError(t *testing.T) {
	conflict := func(code, pointer string) error {
		return &apiError{StatusCode: 409, Errors: []apiErrorDetail{{Code: code, Detail: "rejected", Source: &apiErrorSource{Pointer: pointer}}}}
	}

	var diags diag.Diagnostics
	appendBundleIDError(&diags, "Unable to create bundle ID", conflict("ENTITY_ERROR.ATTRIBUTE.INVALID", "/data/attributes/platform"), bundleIDResourceModel{})
	withAttribute, ok := diags[0].(diag.DiagnosticWithPath)
	if len(diags) != 1 || !ok || !withAttribute.Path().Equal(path.Root("platform")) {
		t.Fatalf("expected one error attached to platform, got %+v", diags)
	}

	diags = nil
	appendBundleIDError(&diags, "Unable to create bundle ID", conflict("ENTITY_ERROR.ATTRIBUTE.INVALID", "/data/attributes/unknown"), bundleIDResourceModel{})
	if _, ok := diags[0].(diag.DiagnosticWithPath); len(diags) != 1 || ok {
		t.Fatalf("expected one error without an attribute path, got %+v", diags)
	}

	diags = nil
	appendBundleIDError(&diags, "Unable to create bundle ID", &apiError{StatusCode: 403}, bundleIDResourceModel{})
	if len(diags) != 1 || diags[0].Summary() != "API Error" {
		t.Fatalf("expected a plain API error, got %+v", diags)
	}
}

func TestAccBundleID_CreateAdoptsBundleIDAfterServerError(t *testing.T) {
	fake := setupFake(t)
	for _, identifier := range []string{"com.example.app.pro", "com.example.app2", "com.example.ap"} {
		fake.addBundleID(bundleIDAttributes{Name: "Other " + identifier, Platform: "IOS", Identifier: identifier})
	}
	fake.mu.Lock()
	fake.bundleIDs().bundleIDCreateFailure = createFailsAfterPersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: bundleIDConfig("com.example.app", "Example", "IOS"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_bundle_id.test", "identifier", "com.example.app"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						bundleIDs := fake.bundleIDs().bundleIDs
						if len(bundleIDs) != 4 {
							return fmt.Errorf("expected the failed create to leave exactly one new bundle ID, got %d", len(bundleIDs))
						}
						id := s.RootModule().Resources["appstoreconnect_bundle_id.test"].Primary.ID
						if b, ok := bundleIDs[id]; !ok || b.attributes.Identifier != "com.example.app" {
							return fmt.Errorf("expected state to adopt the exact identifier the failed create persisted, got %q", id)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccBundleID_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	// A longer identifier shares the filter prefix but must never be adopted.
	fake.addBundleID(bundleIDAttributes{Name: "Pro", Platform: "IOS", Identifier: "com.example.app.pro"})
	fake.mu.Lock()
	fake.bundleIDs().bundleIDCreateFailure = createFailsBeforePersisting
	fake.mu.Unlock()

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      bundleIDConfig("com.example.app", "Example", "IOS"),
				ExpectError: regexp.MustCompile(`HTTP 500:\s+UNEXPECTED_ERROR:\s+An unexpected error occurred`),
			},
		},
	})
}

func TestAccBundleID_ImportMissingBundleID(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        bundleIDConfig("com.example.app", "Example", "IOS"),
				ResourceName:  "appstoreconnect_bundle_id.test",
				ImportState:   true,
				ImportStateId: "NOSUCHID",
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}
