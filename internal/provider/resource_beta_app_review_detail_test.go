package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const betaAppReviewDetailAddress = "appstoreconnect_beta_app_review_detail.test"

func betaAppReviewDetailConfig(appID, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_app_review_detail" "test" {
  app_id = %q
%s}
`, appID, body)
}

const betaAppReviewDetailFullBody = `
  contact_first_name    = "Ada"
  contact_last_name     = "Lovelace"
  contact_phone         = "+15555550100"
  contact_email         = "review@example.com"
  demo_account_name     = "reviewer"
  demo_account_password = "s3cret"
  demo_account_required = true
  notes                 = "Sign in with the demo account."
`

func TestBetaAppReviewDetailPasswordIsSensitive(t *testing.T) {
	var resp fwresource.SchemaResponse
	newBetaAppReviewDetail().Schema(context.Background(), fwresource.SchemaRequest{}, &resp)
	if !resp.Schema.Attributes["demo_account_password"].IsSensitive() {
		t.Fatal("expected demo_account_password to be sensitive")
	}
}

func TestAccBetaAppReviewDetail_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	otherAppID := fake.addApp(appAttributes{Name: "Example Pro", BundleID: "com.example.app.pro"})
	// Values a one-off script left behind, including some the configuration omits.
	detailID := fake.seedBetaAppReviewDetail(appID, betaAppReviewDetailAttributes{
		ContactFirstName: "Old",
		Notes:            "Stale notes",
		DemoAccountName:  "old-reviewer",
	})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaAppReviewDetailConfig(appID, `
  contact_first_name    = "Ada"
  contact_last_name     = "Lovelace"
  contact_email         = "review@example.com"
  demo_account_password = "s3cret"
`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "id", detailID),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "app_id", appID),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "contact_first_name", "Ada"),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "contact_last_name", "Lovelace"),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "contact_email", "review@example.com"),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_password", "s3cret"),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_required", "false"),
					resource.TestCheckNoResourceAttr(betaAppReviewDetailAddress, "notes"),
					resource.TestCheckNoResourceAttr(betaAppReviewDetailAddress, "demo_account_name"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if detailID == appID {
							return fmt.Errorf("the fake must give the detail an ID different from the app ID")
						}
						sent := fake.betaAppInfo.lastReviewDetailUpdate
						for _, cleared := range []string{"notes", "demoAccountName"} {
							if value, ok := sent[cleared]; !ok || value != nil {
								return fmt.Errorf("expected %s to be cleared with null, got %+v", cleared, sent)
							}
						}
						if fake.betaAppInfo.reviewDetails[appID].attributes.Notes != "" {
							return fmt.Errorf("expected the stale notes to be cleared")
						}
						return nil
					},
				),
			},
			{
				Config: betaAppReviewDetailConfig(appID, betaAppReviewDetailFullBody),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppReviewDetailAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_required", "true"),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "notes", "Sign in with the demo account."),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.betaAppInfo.lastReviewDetailUpdate
						if len(sent) != 4 || sent["contactPhone"] != "+15555550100" || sent["demoAccountName"] != "reviewer" ||
							sent["demoAccountRequired"] != true || sent["notes"] != "Sign in with the demo account." {
							return fmt.Errorf("expected only the changed attributes to be sent, got %+v", sent)
						}
						if _, resent := sent["contactFirstName"]; resent {
							return fmt.Errorf("expected unchanged attributes not to be resent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      betaAppReviewDetailAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
			{
				// The default import ID is the detail's own ID, not the app's.
				ResourceName:      betaAppReviewDetailAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: betaAppReviewDetailConfig(otherAppID, betaAppReviewDetailFullBody),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppReviewDetailAddress, plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "app_id", otherAppID),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.betaAppInfo.reviewDetails[appID].attributes.ContactFirstName != "Ada" {
							return fmt.Errorf("expected replacing the resource to leave the old app's detail as it was")
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccBetaAppReviewDetail_DestroyLeavesValues(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			detail := fake.betaAppInfo.reviewDetails[appID]
			if detail == nil || detail.attributes.ContactFirstName != "Ada" || detail.attributes.DemoAccountPassword != "s3cret" || !detail.attributes.DemoAccountRequired {
				return fmt.Errorf("expected destroy to leave the detail's values in place, got %+v", detail)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: betaAppReviewDetailConfig(appID, betaAppReviewDetailFullBody)},
		},
	})
}

func TestAccBetaAppReviewDetail_EmptyConfigurationSendsNothing(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaAppReviewDetailConfig(appID, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if fake.betaAppInfo.reviewDetailUpdates != 0 {
						return fmt.Errorf("expected a configuration matching the existing detail to send no update, got %d", fake.betaAppInfo.reviewDetailUpdates)
					}
					return nil
				},
			},
		},
	})
}

func TestAccBetaAppReviewDetail_PasswordOmittedByAPIDoesNotDiff(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	fake.mu.Lock()
	fake.initBetaAppInfo()
	fake.betaAppInfo.omitReviewDetailPassword = true
	fake.mu.Unlock()

	changedPassword := `
  contact_first_name    = "Ada"
  demo_account_password = "n3w"
`
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// The framework fails the step when the plan after apply is not empty.
				Config: betaAppReviewDetailConfig(appID, `
  contact_first_name    = "Ada"
  demo_account_password = "s3cret"
`),
				Check: resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_password", "s3cret"),
			},
			{
				Config: betaAppReviewDetailConfig(appID, changedPassword),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(betaAppReviewDetailAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_password", "n3w"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if sent := fake.betaAppInfo.lastReviewDetailUpdate; len(sent) != 1 || sent["demoAccountPassword"] != "n3w" {
							return fmt.Errorf("expected only the new password to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				Config: betaAppReviewDetailConfig(appID, `  contact_first_name = "Ada"`+"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(betaAppReviewDetailAddress, "demo_account_password"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						value, ok := fake.betaAppInfo.lastReviewDetailUpdate["demoAccountPassword"]
						if !ok || value != nil {
							return fmt.Errorf("expected the password to be cleared with null, got %+v", fake.betaAppInfo.lastReviewDetailUpdate)
						}
						return nil
					},
				),
			},
			{
				// After import the API gives no password, so state has none until the next apply.
				ResourceName:      betaAppReviewDetailAddress,
				ImportState:       true,
				ImportStateId:     appID,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBetaAppReviewDetail_PasswordDriftIsReportedWhenReturned(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	config := betaAppReviewDetailConfig(appID, `  demo_account_password = "s3cret"`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.betaAppInfo.reviewDetails[appID].attributes.DemoAccountPassword = "changed-elsewhere"
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_password", "s3cret"),
			},
		},
	})
}

func TestAccBetaAppReviewDetail_DriftIsReported(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	config := betaAppReviewDetailConfig(appID, `  notes = "Sign in with the demo account."`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.betaAppInfo.reviewDetails[appID].attributes.Notes = "Changed elsewhere"
					fake.betaAppInfo.reviewDetails[appID].attributes.DemoAccountRequired = true
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "notes", "Sign in with the demo account."),
					resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "demo_account_required", "false"),
				),
			},
		},
	})
}

func TestAccBetaAppReviewDetail_RemovedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	config := betaAppReviewDetailConfig(appID, `  notes = "Sign in with the demo account."`+"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.betaAppInfo.reviewDetails)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttr(betaAppReviewDetailAddress, "notes", "Sign in with the demo account."),
			},
		},
	})
}

func TestAccBetaAppReviewDetail_UnknownApp(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaAppReviewDetailConfig("0000000000", `  notes = "x"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)no\s+Beta\s+App\s+Review\s+detail\s+for\s+app\s+"0000000000".*cannot\s+be\s+created`),
			},
			{
				Config: betaAppReviewDetailConfig(appID, ""),
			},
			{
				Config:        betaAppReviewDetailConfig(appID, ""),
				ResourceName:  betaAppReviewDetailAddress,
				ImportState:   true,
				ImportStateId: "0000000000",
				ExpectError:   regexp.MustCompile(`neither\s+an\s+app\s+nor\s+a\s+Beta\s+App\s+Review\s+detail\s+with\s+the\s+ID\s+"0000000000"`),
			},
			{
				Config:        betaAppReviewDetailConfig(appID, ""),
				ResourceName:  betaAppReviewDetailAddress,
				ImportState:   true,
				ImportStateId: "0000000000/",
				ExpectError:   regexp.MustCompile(`neither\s+an\s+app`),
			},
		},
	})
}

func TestAccBetaAppReviewDetail_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaAppReviewDetailConfig(appID, `  notes = ""`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)notes.*at least 1`),
			},
		},
	})
}
