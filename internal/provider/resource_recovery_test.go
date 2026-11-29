package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

func expectReplace(address string) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionDestroyBeforeCreate)}}
}

func expectUpdateInPlace(address string) resource.ConfigPlanChecks {
	return resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(address, plancheck.ResourceActionUpdate)}}
}

// A failed read after the PATCH leaves the declaration tracked with its app
// info, so the refresh that follows can still read it: the resource is then
// planned for replacement, not for creation.
func TestAccAgeRatingDeclaration_StateIsRecoverableWhenTheReadAfterUpdateFails(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	// The first read resolves the declaration, the second one follows the PATCH.
	fake.failRequest("GET", "/ageRatingDeclaration", 1, 400)

	config := ageRatingDeclarationConfig(appID, "  gambling = true\n")
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+read\s+the\s+age\s+rating\s+declaration.*after\s+updating`)},
			{Config: config, ConfigPlanChecks: expectReplace(ageRatingDeclarationAddress)},
		},
	})
}

func TestAccAppAvailability_NewTerritoriesMayChangeWhenTheAppChanges(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	otherAppID := fake.addApp(appAttributes{Name: "Example Pro", BundleID: "com.example.app.pro"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: appAvailabilityConfig(appID, false, "USA")},
			{
				Config:           appAvailabilityConfig(otherAppID, true, "USA"),
				ConfigPlanChecks: expectReplace(appAvailabilityAddress),
				Check:            resource.TestCheckResourceAttr(appAvailabilityAddress, "available_in_new_territories", "true"),
			},
		},
	})
}

func TestAccAppInfoLocalization_CreateDoesNotAdoptADifferentLocalization(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example App", BundleID: "com.example.app"})
	appInfoID := fake.addAppInfo(appID, "PREPARE_FOR_SUBMISSION")
	existing := fake.addAppInfoLocalization(appInfoID, appInfoLocalizationAttributes{Locale: "en-US", Name: "Another Name"})
	fake.failRequest("POST", "/appInfoLocalizations", 0, 500)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appInfoLocalizationConfig(appID, "en-US", `  name = "Example App"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)Conflicting\s+App\s+Info\s+Localization.*` + existing + `.*terraform\s+import`),
			},
		},
	})
}

func TestAccBetaAppLocalization_CreateDoesNotAdoptADifferentLocalization(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	existing := fake.addBetaAppLocalization(appID, betaAppLocalizationAttributes{Locale: "en-US", Description: "Another description"})
	fake.failRequest("POST", "/betaAppLocalizations", 0, 500)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaAppLocalizationConfig(appID, "en-US", `  description = "Try the beta"`+"\n"),
				ExpectError: regexp.MustCompile(`(?s)Conflicting\s+Beta\s+App\s+Localization.*` + existing + `.*terraform\s+import`),
			},
		},
	})
}

// The criteria a failed create left behind stay in state when the update that
// brings them to the configured filters fails, so they are not orphaned.
func TestAccBetaRecruitmentCriteria_AdoptedCriteriaStayTrackedWhenTheUpdateFails(t *testing.T) {
	fake, group := newCriteriaFake(t)
	fake.directory.criteria.createFailure = createFailsAfterPersisting
	fake.directory.criteria.afterFailure = func() {
		for _, c := range fake.directory.criteria.criteria {
			c.filters = []deviceFamilyOsVersionFilter{{DeviceFamily: "IPAD"}}
		}
	}
	fake.failRequest("PATCH", "/betaRecruitmentCriteria/", 0, 400)

	config := criteriaConfig(group, iphoneFilter)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, ExpectError: regexp.MustCompile(`injected\s+failure`)},
			{Config: config, ConfigPlanChecks: expectReplace(criteriaAddress)},
		},
	})
}

func TestAccDevice_FailedStatusUpdateExplainsHowToRecover(t *testing.T) {
	fake := setupFake(t)
	fake.failRequest("PATCH", "/devices/", 0, 400)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectEveryDeviceDisabled(fake, 1),
		Steps: []resource.TestStep{
			{
				Config:      deviceConfig("Test Phone", "IOS", testUDID, "  status   = \"DISABLED\"\n"),
				ExpectError: regexp.MustCompile(`(?s)registered\s+but\s+its\s+status.*terraform\s+untaint\s+<address>`),
			},
		},
	})
}

func TestAccCertificate_FailedActivatedUpdateExplainsHowToRecover(t *testing.T) {
	fake := setupFake(t)
	fake.failRequest("PATCH", "/certificates/", 0, 400)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCertificates(fake),
		Steps: []resource.TestStep{
			{
				Config:      certificateConfig("DEVELOPMENT", testCSR, "  activated        = false\n"),
				ExpectError: regexp.MustCompile(`(?s)created\s+but\s+activated.*terraform\s+untaint\s+<address>`),
			},
		},
	})
}

func TestAccBetaGroup_FailedPostCreateUpdateExplainsHowToRecover(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	fake.failRequest("PATCH", "/betaGroups/", 0, 400)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_group" "test" {
  app_id = %q
  name   = "Friends"
  ios_builds_available_for_apple_silicon_mac = true
}
`, appID),
				ExpectError: regexp.MustCompile(`(?s)terraform\s+untaint\s+<address>`),
			},
		},
	})
}

func TestAccUserInvitation_CreateDoesNotAdoptAnInvitationWithDifferentVisibleApps(t *testing.T) {
	fake := setupFake(t)
	one := fake.addApp(appAttributes{Name: "One", BundleID: "com.example.one"})
	two := fake.addApp(appAttributes{Name: "Two", BundleID: "com.example.two"})
	fake.mu.Lock()
	id := fake.persistInvitation(userInvitationAttributes{Email: "ann@example.com", FirstName: "Ann", LastName: "Person", Roles: []string{"DEVELOPER"}, ExpirationDate: "2026-02-01T00:00:00Z"}, []string{one})
	fake.mu.Unlock()
	fake.failRequest("POST", "/userInvitations", 0, 500)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]", two)),
				ExpectError: regexp.MustCompile(`(?s)Conflicting\s+User\s+Invitation.*` + id + `.*different\s+visible\s+apps.*terraform\s+import`),
			},
		},
	})
}

func TestAccUserInvitation_AdoptionKeepsTheReturnedVisibleApps(t *testing.T) {
	fake := setupFake(t)
	one := fake.addApp(appAttributes{Name: "One", BundleID: "com.example.one"})
	fake.mu.Lock()
	fake.persistInvitation(userInvitationAttributes{Email: "ann@example.com", FirstName: "Ann", LastName: "Person", Roles: []string{"DEVELOPER"}, ExpirationDate: "2026-02-01T00:00:00Z"}, []string{one})
	fake.mu.Unlock()
	fake.failRequest("POST", "/userInvitations", 0, 500)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(invitationAddress, "visible_app_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(invitationAddress, "visible_app_ids.*", one),
				),
			},
		},
	})
}

func TestAccUserInvitation_AdoptionAcceptsMatchingVisibleApps(t *testing.T) {
	fake := setupFake(t)
	one := fake.addApp(appAttributes{Name: "One", BundleID: "com.example.one"})
	fake.mu.Lock()
	fake.persistInvitation(userInvitationAttributes{Email: "ann@example.com", FirstName: "Ann", LastName: "Person", Roles: []string{"DEVELOPER"}, ExpirationDate: "2026-02-01T00:00:00Z"}, []string{one})
	fake.mu.Unlock()
	fake.failRequest("POST", "/userInvitations", 0, 500)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]", one)),
				Check:  resource.TestCheckResourceAttr(invitationAddress, "visible_app_ids.#", "1"),
			},
		},
	})
}

func TestAccUser_EmailCaseChangeIsAppliedInPlaceWithoutRequests(t *testing.T) {
	fake := setupFake(t)
	fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: userConfig("ann@example.com", ""), Check: resource.TestCheckResourceAttrSet(userAddress, "id")},
			{
				Config:           userConfig("Ann@Example.com", ""),
				ConfigPlanChecks: expectUpdateInPlace(userAddress),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "email", "Ann@Example.com"),
					expectUserCalls(fake, 0, 0),
				),
			},
			{Config: userConfig("Ann@Example.com", ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

func TestAccBetaTester_EmailCaseChangeIsAppliedInPlaceWithoutRequests(t *testing.T) {
	fake := setupFake(t)
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaTesterUnmanagedConfig("ann.tester@example.com"),
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[testerAddress].Primary.ID
					return nil
				},
			},
			{
				Config:           betaTesterUnmanagedConfig("Ann.Tester@Example.com"),
				ConfigPlanChecks: expectUpdateInPlace(testerAddress),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "email", "Ann.Tester@Example.com"),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[testerAddress].Primary.ID; got != id {
							return fmt.Errorf("expected the tester to be kept, got ID %s instead of %s", got, id)
						}
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if n := len(fake.testers.testers); n != 1 {
							return fmt.Errorf("expected one tester, got %d", n)
						}
						return nil
					},
				),
			},
			{Config: betaTesterUnmanagedConfig("Ann.Tester@Example.com"), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config:           betaTesterUnmanagedConfig("bob.tester@example.com"),
				ConfigPlanChecks: expectReplace(testerAddress),
			},
		},
	})
}

func TestAccUserInvitation_EmailCaseChangeIsAppliedInPlaceWithoutRequests(t *testing.T) {
	fake := setupFake(t)
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[invitationAddress].Primary.ID
					return nil
				},
			},
			{
				Config:           userInvitationConfig("Ann@Example.com", "Ann", []string{"DEVELOPER"}, ""),
				ConfigPlanChecks: expectUpdateInPlace(invitationAddress),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(invitationAddress, "email", "Ann@Example.com"),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[invitationAddress].Primary.ID; got != id {
							return fmt.Errorf("expected the invitation to be kept, got ID %s instead of %s", got, id)
						}
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.directory.invitationCreateAttempts != 1 {
							return fmt.Errorf("expected one create attempt, got %d", fake.directory.invitationCreateAttempts)
						}
						return nil
					},
				),
			},
			{Config: userInvitationConfig("Ann@Example.com", "Ann", []string{"DEVELOPER"}, ""), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}
