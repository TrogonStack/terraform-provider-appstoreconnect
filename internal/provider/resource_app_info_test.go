package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const appInfoAddress = "appstoreconnect_app_info.test"

func appInfoConfig(appID, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_info" "test" {
  app_id = %q
%s}
`, appID, body)
}

func TestAccAppInfo_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "READY_FOR_DISTRIBUTION")
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	full := `
  primary_category        = "GAMES"
  primary_subcategory_one = "GAMES_ACTION"
  secondary_category      = "UTILITIES"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appInfoConfig(appID, full),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appInfoAddress, "id", editable),
					resource.TestCheckResourceAttr(appInfoAddress, "app_id", appID),
					resource.TestCheckResourceAttr(appInfoAddress, "state", "PREPARE_FOR_SUBMISSION"),
					resource.TestCheckResourceAttr(appInfoAddress, "primary_category", "GAMES"),
					resource.TestCheckResourceAttr(appInfoAddress, "primary_subcategory_one", "GAMES_ACTION"),
					resource.TestCheckResourceAttr(appInfoAddress, "secondary_category", "UTILITIES"),
					resource.TestCheckNoResourceAttr(appInfoAddress, "secondary_subcategory_one"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.appMetadata.lastAppInfoUpdate
						if len(sent) != 3 || sent["primaryCategory"] != "GAMES" || sent["primarySubcategoryOne"] != "GAMES_ACTION" || sent["secondaryCategory"] != "UTILITIES" {
							return fmt.Errorf("expected only the three configured categories to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				Config: appInfoConfig(appID, `
  primary_category   = "GAMES"
  secondary_category = "EDUCATION"
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(appInfoAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appInfoAddress, "secondary_category", "EDUCATION"),
					resource.TestCheckNoResourceAttr(appInfoAddress, "primary_subcategory_one"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.appMetadata.lastAppInfoUpdate
						if len(sent) != 2 || sent["secondaryCategory"] != "EDUCATION" {
							return fmt.Errorf("expected the new category and a cleared subcategory, got %+v", sent)
						}
						if v, ok := sent["primarySubcategoryOne"]; !ok || v != "" {
							return fmt.Errorf("expected primarySubcategoryOne to be sent as null, got %+v", sent)
						}
						if _, linked := fake.appMetadata.appInfos[editable].categories["primarySubcategoryOne"]; linked {
							return fmt.Errorf("expected the subcategory to be cleared")
						}
						return nil
					},
				),
			},
			{
				Config:   appInfoConfig(appID, "  primary_category   = \"GAMES\"\n  secondary_category = \"EDUCATION\"\n"),
				PlanOnly: true,
			},
			{
				ResourceName:      appInfoAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      appInfoAddress,
				ImportState:       true,
				ImportStateId:     editable,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccAppInfo_DestroyLeavesCategories(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.appMetadata.appInfos[editable].categories["primaryCategory"] != "GAMES" {
				return fmt.Errorf("expected destroy to leave the categories alone")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: appInfoConfig(appID, "  primary_category = \"GAMES\"\n")},
		},
	})
}

func TestAccAppInfo_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	editable := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	config := appInfoConfig(appID, "  primary_category = \"GAMES\"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.setAppInfoCategory(editable, "primaryCategory", "UTILITIES")
					fake.setAppInfoCategory(editable, "secondaryCategory", "EDUCATION")
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appInfoAddress, "primary_category", "GAMES"),
					resource.TestCheckNoResourceAttr(appInfoAddress, "secondary_category"),
				),
			},
		},
	})
}

func TestAccAppInfo_NoEditableAppInfo(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "READY_FOR_DISTRIBUTION")
	fake.addAppInfo(appID, "IN_REVIEW")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoConfig(appID, "  primary_category = \"GAMES\"\n"),
				ExpectError: regexp.MustCompile(`(?s)No\s+Editable\s+App\s+Info.*no\s+app\s+info\s+in\s+an\s+editable\s+state.*READY_FOR_DISTRIBUTION`),
			},
		},
	})
}

func TestAccAppInfo_AmbiguousAppInfo(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	fake.addAppInfo(appID, "REJECTED")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoConfig(appID, "  primary_category = \"GAMES\"\n"),
				ExpectError: regexp.MustCompile(`(?s)more\s+than\s+one\s+app\s+info\s+in\s+an\s+editable\s+state`),
			},
		},
	})
}

func TestAccAppInfo_UnknownCategoryIsReportedOnTheAttribute(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoConfig(appID, "  primary_category = \"NOT_A_CATEGORY\"\n"),
				ExpectError: regexp.MustCompile(`(?s)App\s+Info\s+Rejected.*NOT_A_CATEGORY`),
			},
		},
	})
}

func TestAccAppInfo_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoConfig(appID, "  primary_category = \"\"\n"),
				ExpectError: regexp.MustCompile(`(?s)primary_category.*at least 1`),
			},
		},
	})
}

func TestAccAppInfo_ImportUnknownID(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appInfoConfig(appID, "  primary_category = \"GAMES\"\n")},
			{
				ResourceName:  appInfoAddress,
				ImportState:   true,
				ImportStateId: "missing",
				ExpectError:   regexp.MustCompile(`neither\s+an\s+app\s+nor\s+an\s+app\s+info`),
			},
		},
	})
}
