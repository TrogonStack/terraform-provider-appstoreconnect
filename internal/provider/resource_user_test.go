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

const userAddress = "appstoreconnect_user.test"

func userConfig(email, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_user" "test" {
  email = %q
  %s
}
`, email, body)
}

func expectUser(fake *fakeAppStoreConnect, roles []string, apps ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id := s.RootModule().Resources[userAddress].Primary.ID
		attributes, gotApps, ok := fake.userSnapshot(id)
		if !ok {
			return fmt.Errorf("user %s does not exist", id)
		}
		slices.Sort(apps)
		if !sameStrings(attributes.Roles, roles) || !slices.Equal(gotApps, apps) {
			return fmt.Errorf("expected roles %v and apps %v, got roles %v and apps %v", roles, apps, attributes.Roles, gotApps)
		}
		return nil
	}
}

func expectUserCalls(fake *fakeAppStoreConnect, patches, replaces int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if len(fake.directory.userPatches) != patches || len(fake.directory.visibleAppReplaces) != replaces {
			return fmt.Errorf("expected %d user patches and %d visible app replacements, got %d and %d (%+v, %v)", patches, replaces, len(fake.directory.userPatches), len(fake.directory.visibleAppReplaces), fake.directory.userPatches, fake.directory.visibleAppReplaces)
		}
		return nil
	}
}

func resetUserCalls(fake *fakeAppStoreConnect) func() {
	return func() {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		fake.directory.userPatches = nil
		fake.directory.visibleAppReplaces = nil
	}
}

func TestAccUser_AdoptsAndManages(t *testing.T) {
	fake := setupFake(t)
	a1 := fake.addApp(appAttributes{Name: "One", BundleID: "com.example.one"})
	a2 := fake.addApp(appAttributes{Name: "Two", BundleID: "com.example.two"})
	id := fake.addUser("Ann@Example.com", "Ann", "Person", []string{"DEVELOPER"}, a1)
	fake.addUser("ann@example.com.au", "Other", "Person", []string{"SALES"})
	fake.addUser("xann@example.com", "Another", "Person", []string{"SALES"})
	fake.addUser("zed@example.com", "Zed", "Person", []string{"SALES"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				// Everything already matches, so adopting sends nothing.
				Config: userConfig("ann@example.com", fmt.Sprintf("roles = [\"DEVELOPER\"]\n  visible_app_ids = [%q]", a1)),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "id", id),
					resource.TestCheckResourceAttr(userAddress, "email", "ann@example.com"),
					resource.TestCheckResourceAttr(userAddress, "username", "Ann@Example.com"),
					resource.TestCheckResourceAttr(userAddress, "first_name", "Ann"),
					resource.TestCheckResourceAttr(userAddress, "last_name", "Person"),
					resource.TestCheckResourceAttr(userAddress, "remove_from_team_on_destroy", "false"),
					expectUserCalls(fake, 0, 0),
				),
			},
			{
				Config:           userConfig("ann@example.com", fmt.Sprintf("roles = [\"DEVELOPER\"]\n  visible_app_ids = [%q]", a1)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				PreConfig: resetUserCalls(fake),
				Config:    userConfig("ann@example.com", fmt.Sprintf("roles = [\"DEVELOPER\", \"MARKETING\"]\n  visible_app_ids = [%q, %q]\n  provisioning_allowed = true", a1, a2)),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddress, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "roles.#", "2"),
					resource.TestCheckResourceAttr(userAddress, "provisioning_allowed", "true"),
					resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "2"),
					expectUser(fake, []string{"DEVELOPER", "MARKETING"}, a1, a2),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						patch := fake.directory.userPatches[0]
						if len(fake.directory.userPatches) != 1 || patch.Roles == nil || patch.ProvisioningAllowed == nil || *patch.ProvisioningAllowed != true || patch.AllAppsVisible != nil {
							return fmt.Errorf("expected one patch of roles and provisioning only, got %+v", fake.directory.userPatches)
						}
						return nil
					},
					expectUserCalls(fake, 1, 1),
				),
			},
			{
				PreConfig: resetUserCalls(fake),
				Config:    userConfig("ann@example.com", "roles = [\"DEVELOPER\"]\n  visible_app_ids = []\n  provisioning_allowed = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "0"),
					expectUser(fake, []string{"DEVELOPER"}),
					expectUserCalls(fake, 1, 1),
				),
			},
			{
				PreConfig: resetUserCalls(fake),
				Config:    userConfig("ann@example.com", "roles = [\"DEVELOPER\"]\n  all_apps_visible = true\n  provisioning_allowed = true"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "all_apps_visible", "true"),
					expectUserCalls(fake, 1, 0),
				),
			},
			{
				ResourceName:            userAddress,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"email"}, // The configured spelling differs in case from the username.
			},
		},
	})
}

func TestAccUser_UnmanagedAttributesFollowTheAPI(t *testing.T) {
	fake := setupFake(t)
	a1 := fake.addApp(appAttributes{Name: "One", BundleID: "com.example.one"})
	id := fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"}, a1)
	config := userConfig("ann@example.com", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "roles.#", "1"),
					resource.TestCheckTypeSetElemAttr(userAddress, "roles.*", "DEVELOPER"),
					resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "1"),
					resource.TestCheckResourceAttr(userAddress, "all_apps_visible", "false"),
					expectUserCalls(fake, 0, 0),
				),
			},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.directory.users[id].attributes.Roles = []string{"ADMIN", "FINANCE"}
					fake.directory.users[id].apps = map[string]bool{}
				},
				Config:           config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "roles.#", "2"),
					resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "0"),
					expectUserCalls(fake, 0, 0),
				),
			},
		},
	})
}

func TestAccUser_DriftIsReportedAndCorrected(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})
	config := userConfig("ann@example.com", "roles = [\"DEVELOPER\"]")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.directory.users[id].attributes.Roles = []string{"ADMIN"}
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: config, Check: expectUser(fake, []string{"DEVELOPER"})},
		},
	})
}

func TestAccUser_NoSuchUserPointsToInvitation(t *testing.T) {
	fake := setupFake(t)
	fake.addUser("zed@example.com", "Zed", "Person", []string{"SALES"})
	fake.addUserInvitation("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      userConfig("ann@example.com", ""),
				ExpectError: regexp.MustCompile(`(?s)User\s+Not\s+Found.*no\s+user\s+with\s+the\s+username\s+"ann@example.com".*appstoreconnect_user_invitation`),
			},
		},
	})
}

func TestAccUser_DestroyKeepsTheUserByDefault(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			if _, _, ok := fake.userSnapshot(id); !ok {
				return fmt.Errorf("expected destroy to leave the user on the team")
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if len(fake.directory.deletedUsers) != 0 {
				return fmt.Errorf("expected no DELETE, got %v", fake.directory.deletedUsers)
			}
			return nil
		},
		Steps: []resource.TestStep{{Config: userConfig("ann@example.com", "roles = [\"DEVELOPER\"]")}},
	})
}

func TestAccUser_RemoveFromTeamOnDestroy(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})
	other := fake.addUser("zed@example.com", "Zed", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			if _, _, ok := fake.userSnapshot(id); ok {
				return fmt.Errorf("expected destroy to remove the user from the team")
			}
			if _, _, ok := fake.userSnapshot(other); !ok {
				return fmt.Errorf("expected destroy to leave other users alone")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: userConfig("ann@example.com", "")},
			{
				PreConfig: resetUserCalls(fake),
				Config:    userConfig("ann@example.com", "remove_from_team_on_destroy = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddress, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(userAddress, "remove_from_team_on_destroy", "true"),
					// Changing only the destroy behaviour touches nothing in App Store Connect.
					expectUserCalls(fake, 0, 0),
				),
			},
		},
	})
}

func TestAccUser_RemoveFromTeamIsIdempotent(t *testing.T) {
	fake := setupFake(t)
	fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userConfig("ann@example.com", "remove_from_team_on_destroy = true"),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.directory.userDeleteNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccUser_RemovedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})
	config := userConfig("ann@example.com", "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.directory.users)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccUser_ChangingTheEmailReplaces(t *testing.T) {
	fake := setupFake(t)
	fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})
	fake.addUser("anne@example.com", "Anne", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: userConfig("ann@example.com", "")},
			{
				Config: userConfig("anne@example.com", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(userAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr(userAddress, "first_name", "Anne"),
			},
		},
	})
}

func TestAccUser_ReadsEveryPageOfVisibleApps(t *testing.T) {
	fake := setupFake(t)
	var appIDs []string
	for i := range 5 {
		appIDs = append(appIDs, fake.addApp(appAttributes{Name: fmt.Sprintf("App %d", i), BundleID: bundleIdentifier(fmt.Sprintf("com.example.app%d", i))}))
	}
	fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"}, appIDs...)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: userConfig("ann@example.com", "visible_app_ids = "+hclList(appIDs)),
				Check:  resource.TestCheckResourceAttr(userAddress, "visible_app_ids.#", "5"),
			},
			{
				Config:           userConfig("ann@example.com", "visible_app_ids = "+hclList(appIDs)),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
		},
	})
}

func TestAccUser_ImportByEmailAndID(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUser("Ann@Example.com", "Ann", "Person", []string{"DEVELOPER"})
	fake.addUser("ann.other@example.com", "Other", "Person", []string{"SALES"})
	config := userConfig("Ann@Example.com", "roles = [\"DEVELOPER\"]")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       userAddress,
				ImportState:        true,
				ImportStateId:      "ann@example.com",
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].ID != id || states[0].Attributes["email"] != "Ann@Example.com" || states[0].Attributes["remove_from_team_on_destroy"] != "false" {
						return fmt.Errorf("expected the user to be imported by email, got %+v", states)
					}
					return nil
				},
			},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
			{
				Config:        config,
				ResourceName:  userAddress,
				ImportState:   true,
				ImportStateId: "nobody@example.com",
				ExpectError:   regexp.MustCompile(`no user with the username "nobody@example.com"`),
			},
			{
				Config:        config,
				ResourceName:  userAddress,
				ImportState:   true,
				ImportStateId: "MISSING-ID",
				ExpectError:   regexp.MustCompile(`(?s)Cannot import non-existent remote object|NOT_FOUND`),
			},
		},
	})
}

func TestAccUser_ImportByIDTakesTheEmailFromTheUsername(t *testing.T) {
	fake := setupFake(t)
	id := fake.addUser("ann@example.com", "Ann", "Person", []string{"DEVELOPER"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             userConfig("ann@example.com", ""),
				ResourceName:       userAddress,
				ImportState:        true,
				ImportStateId:      id,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["email"] != "ann@example.com" {
						return fmt.Errorf("expected the email to come from the username, got %+v", states)
					}
					return nil
				},
			},
			{Config: userConfig("ann@example.com", ""), PlanOnly: true},
		},
	})
}

func TestAccUser_ConfigValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		err    *regexp.Regexp
	}{
		"not an email": {`email = "ann"`, regexp.MustCompile(`must be an email address`)},
		"unknown role": {"email = \"a@example.com\"\n  roles = [\"OWNER\"]", regexp.MustCompile(`value must be one of`)},
		"no roles":     {"email = \"a@example.com\"\n  roles = []", regexp.MustCompile(`(?s)at\s+least\s+1`)},
		"empty app id": {"email = \"a@example.com\"\n  visible_app_ids = [\"\"]", regexp.MustCompile(`string length must be at least 1`)},
	} {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testProviderConfig + "\nresource \"appstoreconnect_user\" \"test\" {\n  " + tc.config + "\n}\n",
					PlanOnly:    true,
					ExpectError: tc.err,
				}},
			})
		})
	}
}
