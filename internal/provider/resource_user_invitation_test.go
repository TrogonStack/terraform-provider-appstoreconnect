package provider

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const invitationAddress = "appstoreconnect_user_invitation.test"

func hclList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, fmt.Sprintf("%q", v))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func userInvitationConfig(email, firstName string, roles []string, extra string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_user_invitation" "test" {
  email      = %q
  first_name = %q
  last_name  = "Person"
  roles      = %s
  %s
}
`, email, firstName, hclList(roles), extra)
}

func expectNoUserInvitations(fake *fakeAppStoreConnect) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if len(fake.directory.invitations) != 0 {
			return fmt.Errorf("expected every user invitation to be cancelled, %d remain", len(fake.directory.invitations))
		}
		return nil
	}
}

func TestAccUserInvitation_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	otherApp := fake.addApp(appAttributes{Name: "Other", BundleID: "com.example.other"})
	var firstID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoUserInvitations(fake),
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER", "APP_MANAGER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", appID)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(invitationAddress, "id"),
					resource.TestCheckResourceAttr(invitationAddress, "email", "ann@example.com"),
					resource.TestCheckResourceAttr(invitationAddress, "first_name", "Ann"),
					resource.TestCheckResourceAttr(invitationAddress, "last_name", "Person"),
					resource.TestCheckResourceAttr(invitationAddress, "roles.#", "2"),
					resource.TestCheckTypeSetElemAttr(invitationAddress, "roles.*", "DEVELOPER"),
					resource.TestCheckTypeSetElemAttr(invitationAddress, "roles.*", "APP_MANAGER"),
					resource.TestCheckResourceAttr(invitationAddress, "provisioning_allowed", "true"),
					resource.TestCheckResourceAttr(invitationAddress, "all_apps_visible", "false"),
					resource.TestCheckResourceAttr(invitationAddress, "visible_app_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(invitationAddress, "visible_app_ids.*", appID),
					resource.TestCheckResourceAttr(invitationAddress, "expiration_date", "2026-02-01T00:00:00Z"),
					func(s *terraform.State) error {
						firstID = s.RootModule().Resources[invitationAddress].Primary.ID
						return nil
					},
				),
			},
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER", "APP_MANAGER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", appID)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:      invitationAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Roles cannot change in place: the invitation is cancelled and sent again.
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", appID)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(invitationAddress, "roles.#", "1"),
					func(s *terraform.State) error {
						if s.RootModule().Resources[invitationAddress].Primary.ID == firstID {
							return fmt.Errorf("expected a new invitation after the replacement")
						}
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.directory.invitations) != 1 {
							return fmt.Errorf("expected the old invitation to be cancelled, %d exist", len(fake.directory.invitations))
						}
						return nil
					},
				),
			},
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", otherApp)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckTypeSetElemAttr(invitationAddress, "visible_app_ids.*", otherApp),
			},
			{
				Config: userInvitationConfig("ann@example.com", "Annie", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", otherApp)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionReplace)},
				},
			},
			{
				Config: userInvitationConfig("anne@example.com", "Annie", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]\n  provisioning_allowed = true", otherApp)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionReplace)},
				},
			},
			{
				Config: userInvitationConfig("anne@example.com", "Annie", []string{"DEVELOPER"}, "all_apps_visible = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(invitationAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr(invitationAddress, "all_apps_visible", "true"),
			},
		},
	})
}

func TestAccUserInvitation_UnsetOptionalsFollowTheAPI(t *testing.T) {
	setupFake(t)
	config := userInvitationConfig("ann@example.com", "Ann", []string{"SALES"}, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(invitationAddress, "all_apps_visible", "false"),
					resource.TestCheckResourceAttr(invitationAddress, "provisioning_allowed", "false"),
					resource.TestCheckResourceAttr(invitationAddress, "visible_app_ids.#", "0"),
				),
			},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

func TestAccUserInvitation_AcceptedInvitationLeavesState(t *testing.T) {
	fake := setupFake(t)
	config := userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, "")
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[invitationAddress].Primary.ID
					return nil
				},
			},
			{
				PreConfig:          func() { fake.acceptUserInvitation(id) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				// The person is a user now, so inviting again is rejected and points to the user resource.
				Config:      config,
				ExpectError: regexp.MustCompile(`(?s)User Invitation Rejected.*already\s+belongs\s+to\s+a\s+user.*appstoreconnect_user\s+instead`),
			},
		},
	})
}

func TestAccUserInvitation_AcceptedInvitationBecomesAManagedUser(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	invitation := userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, fmt.Sprintf("visible_app_ids = [%q]", appID))
	var id string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: invitation,
				Check: func(s *terraform.State) error {
					id = s.RootModule().Resources[invitationAddress].Primary.ID
					return nil
				},
			},
			{
				PreConfig: func() { fake.acceptUserInvitation(id) },
				Config: testProviderConfig + `
resource "appstoreconnect_user" "test" {
  email = "ann@example.com"
  roles = ["DEVELOPER", "MARKETING"]
}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "first_name", "Ann"),
					resource.TestCheckResourceAttr(userAddress, "roles.#", "2"),
					resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "1"),
				),
			},
		},
	})
}

func TestAccUserInvitation_CreateAdoptsInvitationAfterServerError(t *testing.T) {
	fake := setupFake(t)
	for i := range 3 {
		fake.addUserInvitation(fmt.Sprintf("other%d@example.com", i), "Other", "Person", []string{"SALES"})
	}
	fake.directory.invitationCreateFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if len(fake.directory.invitations) != 4 || fake.directory.invitationCreateAttempts != 1 {
						return fmt.Errorf("expected one create attempt leaving 4 invitations, got %d attempts and %d invitations", fake.directory.invitationCreateAttempts, len(fake.directory.invitations))
					}
					id := s.RootModule().Resources[invitationAddress].Primary.ID
					if invitation, ok := fake.directory.invitations[id]; !ok || invitation.attributes.Email != "ann@example.com" {
						return fmt.Errorf("expected state to adopt the invitation the failed create persisted, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

func TestAccUserInvitation_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	fake.directory.invitationCreateFailure = createFailsBeforePersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+create\s+user\s+invitation.*UNEXPECTED_ERROR`),
			},
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if fake.directory.invitationCreateAttempts != 2 || len(fake.directory.invitations) != 1 {
						return fmt.Errorf("expected exactly one retry by the user and one invitation, got %d attempts and %d invitations", fake.directory.invitationCreateAttempts, len(fake.directory.invitations))
					}
					return nil
				},
			},
		},
	})
}

func TestAccUserInvitation_ExistingInvitationPointsToImport(t *testing.T) {
	fake := setupFake(t)
	fake.addUserInvitation("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				ExpectError: regexp.MustCompile(`(?s)User Invitation Rejected.*ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE.*terraform\s+import\s+<address>\s+ann@example.com`),
			},
		},
	})
}

func TestAccUserInvitation_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	config := userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.directory.invitations)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: config, Check: resource.TestCheckResourceAttrSet(invitationAddress, "id")},
		},
	})
}

func TestAccUserInvitation_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoUserInvitations(fake),
		Steps: []resource.TestStep{
			{
				Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.directory.invitationDeleteNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccUserInvitation_ReadsEveryPageOfVisibleApps(t *testing.T) {
	fake := setupFake(t)
	var appIDs []string
	for i := range 5 {
		appIDs = append(appIDs, fake.addApp(appAttributes{Name: fmt.Sprintf("App %d", i), BundleID: bundleIdentifier(fmt.Sprintf("com.example.app%d", i))}))
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, "visible_app_ids = "+hclList(appIDs))},
			{
				Config:           userInvitationConfig("ann@example.com", "Ann", []string{"DEVELOPER"}, "visible_app_ids = "+hclList(appIDs)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check:            resource.TestCheckResourceAttr(invitationAddress, "visible_app_ids.#", "5"),
			},
		},
	})
}

func TestAccUserInvitation_ImportByEmailAndID(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUserInvitation("Ann@Example.com", "Ann", "Person", []string{"DEVELOPER"})
	fake.addUserInvitation("ann.other@example.com", "Other", "Person", []string{"SALES"})
	config := userInvitationConfig("Ann@Example.com", "Ann", []string{"DEVELOPER"}, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       invitationAddress,
				ImportState:        true,
				ImportStateId:      "ann@example.com",
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].ID != id || states[0].Attributes["first_name"] != "Ann" {
						return fmt.Errorf("expected the invitation to be imported by email, got %+v", states)
					}
					return nil
				},
			},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config:        config,
				ResourceName:  invitationAddress,
				ImportState:   true,
				ImportStateId: "nobody@example.com",
				ExpectError:   regexp.MustCompile(`(?s)no\s+pending\s+user\s+invitation\s+for\s+"nobody@example.com".*appstoreconnect_user`),
			},
			{
				Config:        config,
				ResourceName:  invitationAddress,
				ImportState:   true,
				ImportStateId: "MISSING-ID",
				ExpectError:   regexp.MustCompile(`(?s)Cannot import non-existent remote object|NOT_FOUND`),
			},
		},
	})
}

func TestAccUserInvitation_EmailCaseNormalizedByAPIIsNotDrift(t *testing.T) {
	fake := setupFake(t)
	fake.directory.lowercaseEmails = true
	config := userInvitationConfig("Ann.Person@Example.com", "Ann", []string{"DEVELOPER"}, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(invitationAddress, "email", "Ann.Person@Example.com")},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				ResourceName:            invitationAddress,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"email"},
			},
		},
	})
}

func TestAccUserInvitation_ConfigValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		err    *regexp.Regexp
	}{
		"not an email":  {"email = \"ann\"\n  first_name = \"A\"\n  last_name = \"B\"\n  roles = [\"SALES\"]", regexp.MustCompile(`must be an email address`)},
		"unknown role":  {"email = \"a@example.com\"\n  first_name = \"A\"\n  last_name = \"B\"\n  roles = [\"OWNER\"]", regexp.MustCompile(`(?s)value must be one of`)},
		"no roles":      {"email = \"a@example.com\"\n  first_name = \"A\"\n  last_name = \"B\"\n  roles = []", regexp.MustCompile(`(?s)at\s+least\s+1`)},
		"missing roles": {"email = \"a@example.com\"\n  first_name = \"A\"\n  last_name = \"B\"", regexp.MustCompile(`(?s)roles.*required`)},
		"empty name":    {"email = \"a@example.com\"\n  first_name = \"\"\n  last_name = \"B\"\n  roles = [\"SALES\"]", regexp.MustCompile(`string length must be at least 1`)},
		"empty app id":  {"email = \"a@example.com\"\n  first_name = \"A\"\n  last_name = \"B\"\n  roles = [\"SALES\"]\n  visible_app_ids = [\"\"]", regexp.MustCompile(`string length must be at least 1`)},
	} {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testProviderConfig + "\nresource \"appstoreconnect_user_invitation\" \"test\" {\n  " + tc.config + "\n}\n",
					PlanOnly:    true,
					ExpectError: tc.err,
				}},
			})
		})
	}
}

func TestInvitationMatches(t *testing.T) {
	invitation := &userInvitationResource{Attributes: userInvitationAttributes{FirstName: "Ann", LastName: "Person", Roles: []string{"A", "B"}}}
	want := userInvitationCreateAttributes{FirstName: "Ann", LastName: "Person", Roles: []string{"B", "A"}}
	if !invitationMatches(invitation, want) {
		t.Fatal("expected the same roles in another order to match")
	}
	for name, mutate := range map[string]func(*userInvitationCreateAttributes){
		"first name": func(a *userInvitationCreateAttributes) { a.FirstName = "Anne" },
		"last name":  func(a *userInvitationCreateAttributes) { a.LastName = "Other" },
		"roles":      func(a *userInvitationCreateAttributes) { a.Roles = []string{"A"} },
	} {
		changed := want
		changed.Roles = slices.Clone(want.Roles)
		mutate(&changed)
		if invitationMatches(invitation, changed) {
			t.Errorf("expected a different %s not to match", name)
		}
	}
}
