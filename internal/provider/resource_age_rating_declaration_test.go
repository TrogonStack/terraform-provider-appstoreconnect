package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const ageRatingDeclarationAddress = "appstoreconnect_age_rating_declaration.test"

func ageRatingDeclarationConfig(appID, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_age_rating_declaration" "test" {
  app_id = %q
%s}
`, appID, body)
}

func TestAgeRatingFieldsAreUnique(t *testing.T) {
	attributes, apis := map[string]bool{}, map[string]bool{}
	for _, f := range ageRatingFields {
		if attributes[f.attribute] || apis[f.api] {
			t.Fatalf("duplicate age rating field %s/%s", f.attribute, f.api)
		}
		attributes[f.attribute], apis[f.api] = true, true
		if f.kind == ageRatingEnum && len(f.values) == 0 {
			t.Fatalf("enum field %s has no values", f.attribute)
		}
		if f.api == "ageRatingOverride" {
			t.Fatalf("the deprecated ageRatingOverride must not be modeled")
		}
	}
	if len(ageRatingFields) != 31 {
		t.Fatalf("expected 31 fields, got %d", len(ageRatingFields))
	}
}

func TestAccAgeRatingDeclaration_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "READY_FOR_DISTRIBUTION")
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: ageRatingDeclarationConfig(appID, `
  gambling                       = true
  violence_cartoon_or_fantasy    = "INFREQUENT_OR_MILD"
  developer_age_rating_info_url  = "https://example.com/age-rating"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(ageRatingDeclarationAddress, "id"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "app_id", appID),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "app_info_id", editable),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "gambling", "true"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "violence_cartoon_or_fantasy", "INFREQUENT_OR_MILD"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "developer_age_rating_info_url", "https://example.com/age-rating"),
					// Unconfigured attributes keep the answers App Store Connect gave.
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "advertising", "false"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "contests", "NONE"),
					resource.TestCheckNoResourceAttr(ageRatingDeclarationAddress, "kids_age_band"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.appMetadata.lastDeclarationUpdate
						if len(sent) != 3 || sent["gambling"] != true || sent["violenceCartoonOrFantasy"] != "INFREQUENT_OR_MILD" || sent["developerAgeRatingInfoUrl"] != "https://example.com/age-rating" {
							return fmt.Errorf("expected only the three configured answers to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				Config: ageRatingDeclarationConfig(appID, `
  gambling                    = false
  violence_cartoon_or_fantasy = "INFREQUENT_OR_MILD"
  kids_age_band               = "SIX_TO_EIGHT"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(ageRatingDeclarationAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "gambling", "false"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "kids_age_band", "SIX_TO_EIGHT"),
					resource.TestCheckNoResourceAttr(ageRatingDeclarationAddress, "developer_age_rating_info_url"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.appMetadata.lastDeclarationUpdate
						url, hasURL := sent["developerAgeRatingInfoUrl"]
						if len(sent) != 3 || sent["gambling"] != false || sent["kidsAgeBand"] != "SIX_TO_EIGHT" || !hasURL || url != nil {
							return fmt.Errorf("expected the changed answers and a null URL to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				Config: ageRatingDeclarationConfig(appID, `
  gambling                    = false
  violence_cartoon_or_fantasy = "INFREQUENT_OR_MILD"
  kids_age_band               = "SIX_TO_EIGHT"
`),
				PlanOnly: true,
			},
			{
				ResourceName:      ageRatingDeclarationAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      ageRatingDeclarationAddress,
				ImportState:       true,
				ImportStateId:     editable,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAgeRatingDeclaration_NoChangeSendsNothing(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: ageRatingDeclarationConfig(appID, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if fake.appMetadata.declarationUpdates != 0 {
						return fmt.Errorf("expected no update, got %d", fake.appMetadata.declarationUpdates)
					}
					return nil
				},
			},
		},
	})
}

func TestAccAgeRatingDeclaration_DestroyLeavesAnswers(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.appMetadata.declarations[editable].attributes["gambling"] != true {
				return fmt.Errorf("expected destroy to leave the answers alone")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: ageRatingDeclarationConfig(appID, "  gambling = true\n")},
		},
	})
}

func TestAccAgeRatingDeclaration_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	config := ageRatingDeclarationConfig(appID, "  gambling = true\n  contests = \"NONE\"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.setAgeRatingAttribute(editable, "gambling", false)
					fake.setAgeRatingAttribute(editable, "contests", "FREQUENT_OR_INTENSE")
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "gambling", "true"),
					resource.TestCheckResourceAttr(ageRatingDeclarationAddress, "contests", "NONE"),
				),
			},
		},
	})
}

func TestAccAgeRatingDeclaration_NoEditableAppInfo(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "WAITING_FOR_REVIEW")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      ageRatingDeclarationConfig(appID, "  gambling = true\n"),
				ExpectError: regexp.MustCompile(`(?s)No\s+Editable\s+App\s+Info.*WAITING_FOR_REVIEW`),
			},
		},
	})
}

func TestAccAgeRatingDeclaration_UnknownApp(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      ageRatingDeclarationConfig("missing", "  gambling = true\n"),
				ExpectError: regexp.MustCompile(`App\s+Not\s+Found`),
			},
		},
	})
}

func TestAccAgeRatingDeclaration_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      ageRatingDeclarationConfig(appID, "  contests = \"SOMETIMES\"\n"),
				ExpectError: regexp.MustCompile(`(?s)contests.*value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      ageRatingDeclarationConfig(appID, "  kids_age_band = \"NONE\"\n"),
				ExpectError: regexp.MustCompile(`(?s)kids_age_band.*value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      ageRatingDeclarationConfig(appID, "  korea_age_rating_override = \"EIGHTEEN_PLUS\"\n"),
				ExpectError: regexp.MustCompile(`(?s)korea_age_rating_override.*value\s+must\s+be\s+one\s+of`),
			},
		},
	})
}

func TestAccAgeRatingDeclaration_EveryAttributeRoundTrips(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	body := ""
	checks := []resource.TestCheckFunc{}
	for _, f := range ageRatingFields {
		var value, want string
		switch f.kind {
		case ageRatingBool:
			value, want = "true", "true"
		case ageRatingEnum:
			want = f.values[len(f.values)-1]
			value = fmt.Sprintf("%q", want)
		case ageRatingText:
			want = "example-" + f.attribute
			value = fmt.Sprintf("%q", want)
		}
		body += fmt.Sprintf("  %s = %s\n", f.attribute, value)
		checks = append(checks, resource.TestCheckResourceAttr(ageRatingDeclarationAddress, f.attribute, want))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: ageRatingDeclarationConfig(appID, body), Check: resource.ComposeAggregateTestCheckFunc(checks...)},
			{Config: ageRatingDeclarationConfig(appID, body), PlanOnly: true},
		},
	})
}
