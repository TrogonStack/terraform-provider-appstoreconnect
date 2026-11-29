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

const testerAddress = "appstoreconnect_beta_tester.test"

func groupIDsHCL(ids []string) string {
	quoted := make([]string, 0, len(ids))
	for _, id := range ids {
		quoted = append(quoted, fmt.Sprintf("%q", id))
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func betaTesterConfig(email, firstName string, groupIDs []string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_tester" "test" {
  email          = %q
  first_name     = %q
  last_name      = "Tester"
  beta_group_ids = %s
}
`, email, firstName, groupIDsHCL(groupIDs))
}

func betaTesterUnmanagedConfig(email string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_tester" "test" {
  email = %q
}
`, email)
}

func expectNoBetaTesters(fake *fakeAppStoreConnect) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if len(fake.testers.testers) != 0 {
			return fmt.Errorf("expected every beta tester to be deleted, %d remain", len(fake.testers.testers))
		}
		return nil
	}
}

func expectGroups(fake *fakeAppStoreConnect, address string, want ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		id := s.RootModule().Resources[address].Primary.ID
		got := fake.betaTesterGroups(id)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			return fmt.Errorf("expected the tester to belong to %v, got %v", want, got)
		}
		return nil
	}
}

func TestAccBetaTester_Lifecycle(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	g1 := fake.addBetaGroup(appID, "One", false)
	g2 := fake.addBetaGroup(appID, "Two", false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBetaTesters(fake),
		Steps: []resource.TestStep{
			{
				Config: betaTesterConfig("ann@example.com", "Ann", []string{g1}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(testerAddress, "id"),
					resource.TestCheckResourceAttr(testerAddress, "email", "ann@example.com"),
					resource.TestCheckResourceAttr(testerAddress, "first_name", "Ann"),
					resource.TestCheckResourceAttr(testerAddress, "last_name", "Tester"),
					resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "1"),
					resource.TestCheckTypeSetElemAttr(testerAddress, "beta_group_ids.*", g1),
					resource.TestCheckResourceAttr(testerAddress, "invite_type", "EMAIL"),
					resource.TestCheckResourceAttr(testerAddress, "state", "INVITED"),
					expectGroups(fake, testerAddress, g1),
				),
			},
			{
				Config: betaTesterConfig("ann@example.com", "Ann", []string{g1, g2}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testerAddress, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "2"),
					expectGroups(fake, testerAddress, g1, g2),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.testers.relationshipAdds) != 1 || !slices.Equal(fake.testers.relationshipAdds[0], []string{g2}) || len(fake.testers.relationshipRemoves) != 0 {
							return fmt.Errorf("expected one add of only the new group, got adds %v removes %v", fake.testers.relationshipAdds, fake.testers.relationshipRemoves)
						}
						return nil
					},
				),
			},
			{
				Config: betaTesterConfig("ann@example.com", "Ann", []string{g2}),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "1"),
					expectGroups(fake, testerAddress, g2),
				),
			},
			{
				ResourceName:      testerAddress,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				Config: betaTesterConfig("ann@example.com", "Annie", []string{g2}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testerAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "first_name", "Annie"),
					expectGroups(fake, testerAddress, g2),
				),
			},
			{
				Config: betaTesterConfig("anne@example.com", "Annie", []string{g2}),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testerAddress, plancheck.ResourceActionReplace)},
				},
				Check: resource.TestCheckResourceAttr(testerAddress, "email", "anne@example.com"),
			},
		},
	})
}

func TestAccBetaTester_EmptyGroupSetRemovesEveryGroup(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	g1 := fake.addBetaGroup(appID, "One", false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: betaTesterConfig("ann@example.com", "Ann", []string{g1}), Check: expectGroups(fake, testerAddress, g1)},
			{
				Config: betaTesterConfig("ann@example.com", "Ann", nil),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "0"),
					expectGroups(fake, testerAddress),
				),
			},
		},
	})
}

func TestAccBetaTester_MembershipDrift(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	g1 := fake.addBetaGroup(appID, "One", false)
	g2 := fake.addBetaGroup(appID, "Two", false)
	g3 := fake.addBetaGroup(appID, "Three", false)
	config := betaTesterConfig("ann@example.com", "Ann", []string{g1, g2})
	var testerID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: func(s *terraform.State) error {
					testerID = s.RootModule().Resources[testerAddress].Primary.ID
					return nil
				},
			},
			{
				// Removed from a managed group out of band: the next apply adds it back.
				PreConfig:          func() { fake.setBetaTesterGroups(testerID, g1) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  expectGroups(fake, testerAddress, g1, g2),
			},
			{
				// Added to a group Terraform does not list: the next apply removes it.
				PreConfig: func() { fake.setBetaTesterGroups(testerID, g1, g2, g3) },
				Config:    config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testerAddress, plancheck.ResourceActionUpdate)},
				},
				Check: expectGroups(fake, testerAddress, g1, g2),
			},
		},
	})
}

func TestAccBetaTester_UnmanagedMembershipFollowsAPI(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	g1 := fake.addBetaGroup(appID, "One", false)
	g2 := fake.addBetaGroup(appID, "Two", false)
	var testerID string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaTesterUnmanagedConfig("ann@example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "0"),
					func(s *terraform.State) error {
						testerID = s.RootModule().Resources[testerAddress].Primary.ID
						return nil
					},
				),
			},
			{
				PreConfig: func() { fake.setBetaTesterGroups(testerID, g1, g2) },
				Config:    betaTesterUnmanagedConfig("ann@example.com"),
				Check:     resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "2"),
			},
			{
				Config:   betaTesterUnmanagedConfig("ann@example.com"),
				PlanOnly: true,
			},
		},
	})
}

func TestAccBetaTester_ReadsEveryPageOfMembership(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	var groups []string
	for i := range 5 {
		groups = append(groups, fake.addBetaGroup(appID, fmt.Sprintf("Group %d", i), false))
	}
	config := betaTesterConfig("ann@example.com", "Ann", groups)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config, Check: resource.TestCheckResourceAttr(testerAddress, "beta_group_ids.#", "5")},
			{Config: config, PlanOnly: true},
			{ResourceName: testerAddress, ImportState: true, ImportStateVerify: true},
		},
	})
}

func TestAccBetaTester_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	config := betaTesterUnmanagedConfig("ann@example.com")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.testers.testers)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: config, Check: resource.TestCheckResourceAttrSet(testerAddress, "id")},
		},
	})
}

func TestAccBetaTester_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoBetaTesters(fake),
		Steps: []resource.TestStep{
			{
				Config: betaTesterUnmanagedConfig("ann@example.com"),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.testers.deleteReportsNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccBetaTester_CreateAdoptsTesterAfterServerError(t *testing.T) {
	fake := setupFake(t)
	for i := range 3 {
		fake.addBetaTester(fmt.Sprintf("other%d@example.com", i), "", "")
	}
	fake.testers.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaTesterUnmanagedConfig("ann@example.com"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "email", "ann@example.com"),
					func(s *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if len(fake.testers.testers) != 4 || fake.testers.createAttempts != 1 {
							return fmt.Errorf("expected one create attempt leaving 4 testers, got %d attempts and %d testers", fake.testers.createAttempts, len(fake.testers.testers))
						}
						id := s.RootModule().Resources[testerAddress].Primary.ID
						if tester, ok := fake.testers.testers[id]; !ok || tester.attributes.Email != "ann@example.com" {
							return fmt.Errorf("expected state to adopt the tester the failed create persisted, got %q", id)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccBetaTester_AdoptedTesterGetsTheConfiguredGroups(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	g1 := fake.addBetaGroup(appID, "One", false)
	fake.testers.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: betaTesterConfig("ann@example.com", "Ann", []string{g1}),
				Check:  expectGroups(fake, testerAddress, g1),
			},
		},
	})
}

func TestAccBetaTester_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake := setupFake(t)
	fake.testers.createFailure = createFailsBeforePersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaTesterUnmanagedConfig("ann@example.com"),
				ExpectError: regexp.MustCompile(`HTTP 500:\s+UNEXPECTED_ERROR:\s+An unexpected error occurred`),
			},
		},
	})
}

func TestAccBetaTester_ExistingEmailPointsToImport(t *testing.T) {
	fake := setupFake(t)
	fake.addBetaTester("ann@example.com", "Ann", "Tester")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaTesterUnmanagedConfig("ann@example.com"),
				ExpectError: regexp.MustCompile(`(?s)Beta Tester Rejected.*ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE.*terraform\s+import\s+<address>\s+ann@example.com`),
			},
		},
	})
}

func TestAccBetaTester_ImportAdoptsExistingTeamUser(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	internal := fake.addBetaGroup(appID, "Internal", true)
	fake.addTeamUser("Ann@Example.com")
	fake.addBetaTester("Ann@Example.com", "Ann", "Teammate", internal)
	fake.addBetaTester("ann.other@example.com", "Other", "Person")

	config := testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_tester" "test" {
  email          = "Ann@Example.com"
  beta_group_ids = [%q]
}
`, internal)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       testerAddress,
				ImportState:        true,
				ImportStateId:      "ann@example.com",
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].Attributes["email"] != "Ann@Example.com" || states[0].Attributes["first_name"] != "Ann" {
						return fmt.Errorf("expected the team user to be imported by email, got %+v", states)
					}
					return nil
				},
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestAccBetaTester_ImportByIDAndErrors(t *testing.T) {
	fake := setupFake(t)
	id := fake.addBetaTester("ann@example.com", "Ann", "Tester")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: betaTesterUnmanagedConfig("ann@example.com"), ResourceName: testerAddress, ImportState: true, ImportStateId: id, ImportStatePersist: true},
			{Config: betaTesterUnmanagedConfig("ann@example.com"), PlanOnly: true},
			{
				Config:        betaTesterUnmanagedConfig("ann@example.com"),
				ResourceName:  testerAddress,
				ImportState:   true,
				ImportStateId: "nobody@example.com",
				ExpectError:   regexp.MustCompile(`no beta tester with the email "nobody@example.com"`),
			},
			{
				Config:        betaTesterUnmanagedConfig("ann@example.com"),
				ResourceName:  testerAddress,
				ImportState:   true,
				ImportStateId: "MISSING-ID",
				ExpectError:   regexp.MustCompile(`(?s)Cannot import non-existent remote object|no beta tester`),
			},
		},
	})
}

func TestAccBetaTester_InternalGroupRejectsNonTeamUser(t *testing.T) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	internal := fake.addBetaGroup(appID, "Internal", true)
	external := fake.addBetaGroup(appID, "External", false)
	fake.addTeamUser("team@example.com")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      betaTesterConfig("outsider@example.com", "Out", []string{internal}),
				ExpectError: regexp.MustCompile(`(?s)Beta Tester Rejected.*only\s+team\s+users\s+can\s+be\s+added.*internal\s+groups\s+only\s+accept\s+members`),
			},
			{
				Config: betaTesterConfig("team@example.com", "Team", []string{internal, external}),
				Check:  expectGroups(fake, testerAddress, internal, external),
			},
			{
				// An outsider moved into an internal group through an update is rejected too.
				Config: betaTesterConfig("outsider@example.com", "Out", []string{external}),
				Check:  expectGroups(fake, testerAddress, external),
			},
			{
				Config:      betaTesterConfig("outsider@example.com", "Out", []string{external, internal}),
				ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+update\s+beta\s+tester\s+groups.*only\s+team\s+users\s+can\s+be\s+added.*Internal\s+beta\s+groups\s+only\s+accept`),
			},
		},
	})
}

func TestAccBetaTester_ConfigValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		err    *regexp.Regexp
	}{
		"not an email":   {`email = "ann"`, regexp.MustCompile(`must be an email address`)},
		"empty group id": {"email = \"ann@example.com\"\n  beta_group_ids = [\"\"]", regexp.MustCompile(`string length must be at least 1`)},
	} {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testProviderConfig + "\nresource \"appstoreconnect_beta_tester\" \"test\" {\n  " + tc.config + "\n}\n",
					PlanOnly:    true,
					ExpectError: tc.err,
				}},
			})
		})
	}
}

func TestAccBetaTester_EmailCaseNormalizedByAPIIsNotDrift(t *testing.T) {
	fake := setupFake(t)
	fake.testers.lowercaseEmails = true
	config := betaTesterUnmanagedConfig("Ann.Tester@Example.com")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(testerAddress, "email", "Ann.Tester@Example.com"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						for _, tester := range fake.testers.testers {
							if tester.attributes.Email != "ann.tester@example.com" {
								return fmt.Errorf("expected the fake to store a lowercased email, got %q", tester.attributes.Email)
							}
						}
						return nil
					},
				),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// Import has no prior email, so it takes the API's spelling.
				ResourceName:            testerAddress,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"email"},
			},
		},
	})
}
