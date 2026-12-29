package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	fwresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const appStoreReviewDetailAddress = "appstoreconnect_app_store_review_detail.test"

func appStoreReviewDetailConfig(versionID, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_store_review_detail" "test" {
  app_store_version_id = %q
%s}
`, versionID, body)
}

func TestAppStoreReviewDetailPasswordIsSensitive(t *testing.T) {
	var resp fwresource.SchemaResponse
	newAppStoreReviewDetail().Schema(context.Background(), fwresource.SchemaRequest{}, &resp)
	if !resp.Schema.Attributes["demo_account_password"].IsWriteOnly() {
		t.Fatal("demo_account_password must be write-only")
	}
	for _, field := range []string{"demo_account_password", "notes", "contact_phone", "contact_first_name", "contact_last_name", "contact_email", "demo_account_name"} {
		if !resp.Schema.Attributes[field].IsSensitive() {
			t.Errorf("%s must be sensitive", field)
		}
	}
}

func TestAccAppStoreReviewDetail_AdoptsAndSendsOnlyConfigured(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	detailID := fake.addAppStoreReviewDetail(versionID, appStoreReviewDetailAttributes{DemoAccountPassword: "returned-by-server", ContactFirstName: "Ada", Notes: "Old notes"})
	log := &fake.appStoreVersions.reviewDetailRequests
	notes := appStoreReviewDetailConfig(versionID, "  notes = \"New notes\"\n")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if detail := fake.appStoreVersions.reviewDetails[detailID]; detail == nil || detail.attributes.ContactFirstName != "Ada" {
				return fmt.Errorf("expected destroy to leave the detail in place, got %+v", detail)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: notes,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(appStoreReviewDetailAddress, "id", detailID),
					resource.TestCheckResourceAttr(appStoreReviewDetailAddress, "contact_first_name", "Ada"),
					resource.TestCheckNoResourceAttr(appStoreReviewDetailAddress, "demo_account_password"),
					resource.TestCheckResourceAttr(appStoreReviewDetailAddress, "demo_account_required", "false"),
					expectRequests(fake, log, `update {"notes":"New notes"}`),
				),
			},
			{ResourceName: appStoreReviewDetailAddress, ImportState: true, ImportStateId: versionID, ImportStateVerify: true},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.appStoreVersions.reviewDetails[detailID].attributes.Notes = "Changed elsewhere"
				},
				Config: notes,
				Check:  expectRequests(fake, log, `update {"notes":"New notes"}`),
			},
			{
				Config: appStoreReviewDetailConfig(versionID, "  notes = \"\"\n  demo_account_required = true\n"),
				Check:  expectRequests(fake, log, `update {"demoAccountRequired":true,"notes":null}`),
			},
			{Config: appStoreReviewDetailConfig(versionID, ""), PlanOnly: true},
		},
	})
}

func TestAccAppStoreReviewDetail_Create(t *testing.T) {
	for name, tc := range map[string]struct {
		failure fakeCreateFailure
		want    []string
	}{
		"succeeds": {createSucceeds, []string{`create {"demoAccountPassword":"s3cret","notes":"Notes"}`}},
		"stored":   {createFailsAfterPersisting, []string{`create {"demoAccountPassword":"s3cret","notes":"Notes"}`, `update {"demoAccountPassword":"s3cret"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			fake := setupFake(t)
			_, versionID := seedEditableVersion(fake)
			// The API may leave the password out; it must not show as a diff.
			fake.appStoreVersions.omitReviewPassword = true
			fake.createFailure = tc.failure
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config: appStoreReviewDetailConfig(versionID, "  notes = \"Notes\"\n  demo_account_password = \"s3cret\"\n  demo_account_password_version = 1\n"),
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckNoResourceAttr(appStoreReviewDetailAddress, "demo_account_password"),
						resource.TestCheckResourceAttr(appStoreReviewDetailAddress, "contact_email", ""),
						expectRequests(fake, &fake.appStoreVersions.reviewDetailRequests, tc.want...),
					),
				}},
			})
		})
	}
}

func TestAccAppStoreReviewDetail_Errors(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appStoreReviewDetailConfig("missing", ""), ExpectError: regexp.MustCompile(`App Store Version Not Found`)},
			{
				Config: appStoreReviewDetailConfig(versionID, ""), ResourceName: appStoreReviewDetailAddress,
				ImportState: true, ImportStateId: versionID, ExpectError: regexp.MustCompile(`has no review detail yet`),
			},
		},
	})
}

func TestAppStoreReviewDetailSuppressesResponseText(t *testing.T) {
	for _, err := range []error{
		&apiError{StatusCode: 409, Errors: []apiErrorDetail{{Code: "ENTITY_ERROR.INVALID", Detail: "private value", Source: &apiErrorSource{Pointer: "/data/attributes/demoAccountPassword"}}}},
		&apiError{StatusCode: 400, Body: "private value"},
		fmt.Errorf("private value"),
	} {
		var diagnostics diag.Diagnostics
		appendAppStoreReviewDetailError(&diagnostics, "Unable to save review detail", err)
		if !diagnostics.HasError() {
			t.Fatal("missing diagnostic")
		}
		for _, d := range diagnostics {
			if strings.Contains(d.Detail()+d.Summary(), "private value") {
				t.Error("included sensitive response text")
			}
		}
	}
}

func TestAccAppStoreReviewDetail_Rotate(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	fake.addAppStoreReviewDetail(versionID, appStoreReviewDetailAttributes{})
	log := &fake.appStoreVersions.reviewDetailRequests
	config := func(revision int, value, notes string) string {
		return appStoreReviewDetailConfig(versionID, fmt.Sprintf("  demo_account_password = %q\n  demo_account_password_version = %d\n notes = %q\n", value, revision, notes))
	}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appStoreReviewDetailConfig(versionID, "demo_account_password_version = 1\n"), ExpectError: regexp.MustCompile("Incomplete demo account credentials")},
			{Config: config(1, "first", ""), Check: expectRequests(fake, log, `update {"demoAccountPassword":"first"}`)},
			{Config: config(1, "first", "revised"), Check: expectRequests(fake, log, `update {"notes":"revised"}`)},
			{Config: config(2, "second", "revised"), Check: expectRequests(fake, log, `update {"demoAccountPassword":"second"}`)},
			{Config: config(3, "", "revised"), Check: expectRequests(fake, log, `update {"demoAccountPassword":null}`)},
		},
	})
}

func TestAppStoreReviewDetailExplicitFalseOnCreate(t *testing.T) {
	changes := reviewDetailChanges(appStoreReviewDetailResourceModel{DemoAccountRequired: types.BoolValue(false)}, appStoreReviewDetailResourceModel{})
	if required, ok := changes["demoAccountRequired"].(bool); !ok || required {
		t.Fatal("explicit false must reach the create request")
	}
}
