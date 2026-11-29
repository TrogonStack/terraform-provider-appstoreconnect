package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const criteriaAddress = "appstoreconnect_beta_recruitment_criteria.test"

func strPtr(s string) *string { return &s }

func criteriaConfig(groupID, filters string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_beta_recruitment_criteria" "test" {
  beta_group_id = %q
  device_family_os_versions = [
    %s
  ]
}
`, groupID, filters)
}

const (
	iphoneFilter = `{ device_family = "IPHONE", minimum_os_inclusive = "17.0" },`
	ipadFilter   = `{ device_family = "IPAD", minimum_os_inclusive = "16.0", maximum_os_inclusive = "18.9" },`
	macFilter    = `{ device_family = "MAC" },`
)

func expectFilters(fake *fakeAppStoreConnect, groupID string, want ...deviceFamilyOsVersionFilter) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		got, ok := fake.recruitmentFilters(groupID)
		if !ok {
			return fmt.Errorf("beta group %s has no recruitment criteria", groupID)
		}
		if !sameFilters(got, want) {
			return fmt.Errorf("expected filters %+v, got %+v", want, got)
		}
		return nil
	}
}

func expectNoRecruitmentCriteria(fake *fakeAppStoreConnect) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if n := fake.recruitmentCriteriaCount(); n != 0 {
			return fmt.Errorf("expected every recruitment criteria to be deleted, %d remain", n)
		}
		return nil
	}
}

func newCriteriaFake(t *testing.T) (*fakeAppStoreConnect, string) {
	fake := setupFake(t)
	appID := fake.addApp(appAttributes{Name: "Example", BundleID: "com.example.app"})
	return fake, fake.addBetaGroup(appID, "Friends", false)
}

func TestAccBetaRecruitmentCriteria_Lifecycle(t *testing.T) {
	fake, group := newCriteriaFake(t)
	iphone := deviceFamilyOsVersionFilter{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")}
	ipad := deviceFamilyOsVersionFilter{DeviceFamily: "IPAD", MinimumOsInclusive: strPtr("16.0"), MaximumOsInclusive: strPtr("18.9")}
	mac := deviceFamilyOsVersionFilter{DeviceFamily: "MAC"}
	var firstModified string

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoRecruitmentCriteria(fake),
		Steps: []resource.TestStep{
			{
				Config: criteriaConfig(group, iphoneFilter+"\n    "+ipadFilter),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet(criteriaAddress, "id"),
					resource.TestCheckResourceAttr(criteriaAddress, "beta_group_id", group),
					resource.TestCheckResourceAttr(criteriaAddress, "device_family_os_versions.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(criteriaAddress, "device_family_os_versions.*", map[string]string{"device_family": "IPHONE", "minimum_os_inclusive": "17.0"}),
					resource.TestCheckTypeSetElemNestedAttrs(criteriaAddress, "device_family_os_versions.*", map[string]string{"device_family": "IPAD", "minimum_os_inclusive": "16.0", "maximum_os_inclusive": "18.9"}),
					resource.TestCheckResourceAttrSet(criteriaAddress, "last_modified_date"),
					expectFilters(fake, group, iphone, ipad),
					func(s *terraform.State) error {
						firstModified = s.RootModule().Resources[criteriaAddress].Primary.Attributes["last_modified_date"]
						return nil
					},
				),
			},
			{
				Config:           criteriaConfig(group, iphoneFilter+"\n    "+ipadFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config: criteriaConfig(group, ipadFilter+"\n    "+macFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(criteriaAddress, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(criteriaAddress, "device_family_os_versions.#", "2"),
					resource.TestCheckTypeSetElemNestedAttrs(criteriaAddress, "device_family_os_versions.*", map[string]string{"device_family": "MAC"}),
					expectFilters(fake, group, ipad, mac),
					func(s *terraform.State) error {
						if got := s.RootModule().Resources[criteriaAddress].Primary.Attributes["last_modified_date"]; got == firstModified {
							return fmt.Errorf("expected last_modified_date to change on update, still %q", got)
						}
						return nil
					},
				),
			},
			{
				ResourceName:      criteriaAddress,
				ImportState:       true,
				ImportStateId:     group,
				ImportStateVerify: true,
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_OmittedBoundsAreNotSent(t *testing.T) {
	fake, group := newCriteriaFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: criteriaConfig(group, macFilter),
				Check: resource.ComposeAggregateTestCheckFunc(
					expectFilters(fake, group, deviceFamilyOsVersionFilter{DeviceFamily: "MAC"}),
					func(_ *terraform.State) error {
						filters, _ := fake.recruitmentFilters(group)
						if filters[0].MinimumOsInclusive != nil || filters[0].MaximumOsInclusive != nil {
							return fmt.Errorf("expected no bounds to be sent, got %+v", filters[0])
						}
						return nil
					},
				),
			},
			{Config: criteriaConfig(group, macFilter), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

func TestAccBetaRecruitmentCriteria_ChangingTheGroupReplaces(t *testing.T) {
	fake, group := newCriteriaFake(t)
	appID := fake.addApp(appAttributes{Name: "Second", BundleID: "com.example.second"})
	other := fake.addBetaGroup(appID, "Others", false)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoRecruitmentCriteria(fake),
		Steps: []resource.TestStep{
			{Config: criteriaConfig(group, iphoneFilter)},
			{
				Config: criteriaConfig(other, iphoneFilter),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(criteriaAddress, plancheck.ResourceActionReplace)},
				},
				Check: func(_ *terraform.State) error {
					if _, ok := fake.recruitmentFilters(group); ok {
						return fmt.Errorf("expected the old group's criteria to be deleted")
					}
					if _, ok := fake.recruitmentFilters(other); !ok {
						return fmt.Errorf("expected the new group to have criteria")
					}
					return nil
				},
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_ExistingCriteriaPointsToImport(t *testing.T) {
	fake, group := newCriteriaFake(t)
	fake.addRecruitmentCriteria(group, deviceFamilyOsVersionFilter{DeviceFamily: "IPHONE"})

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      criteriaConfig(group, iphoneFilter),
				ExpectError: regexp.MustCompile(`(?s)Beta\s+Recruitment\s+Criteria\s+Rejected.*already\s+have\s+recruitment\s+criteria.*terraform\s+import\s+<address>\s+` + group),
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_ImportAdoptsExistingCriteria(t *testing.T) {
	fake, group := newCriteriaFake(t)
	id := fake.addRecruitmentCriteria(group, deviceFamilyOsVersionFilter{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")})
	config := criteriaConfig(group, iphoneFilter)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       criteriaAddress,
				ImportState:        true,
				ImportStateId:      group,
				ImportStatePersist: true,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 || states[0].ID != id || states[0].Attributes["beta_group_id"] != group {
						return fmt.Errorf("expected the criteria to be imported by beta group ID, got %+v", states)
					}
					return nil
				},
			},
			{Config: config, ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}}},
		},
	})
}

func TestAccBetaRecruitmentCriteria_ImportErrors(t *testing.T) {
	_, group := newCriteriaFake(t)
	config := criteriaConfig(group, iphoneFilter)

	for name, mode := range map[string]bool{"null body": false, "not found": true} {
		t.Run(name, func(t *testing.T) {
			fake, group := newCriteriaFake(t)
			fake.directory.criteria.missingIsNotFound = mode
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:        criteriaConfig(group, iphoneFilter),
						ResourceName:  criteriaAddress,
						ImportState:   true,
						ImportStateId: group,
						ExpectError:   regexp.MustCompile(`has no recruitment criteria`),
					},
					{
						Config:        config,
						ResourceName:  criteriaAddress,
						ImportState:   true,
						ImportStateId: "MISSING-GROUP",
						ExpectError:   regexp.MustCompile(`does not exist or has no recruitment criteria`),
					},
				},
			})
		})
	}
}

func TestAccBetaRecruitmentCriteria_DriftIsReportedAndCorrected(t *testing.T) {
	fake, group := newCriteriaFake(t)
	config := criteriaConfig(group, iphoneFilter)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig:          func() { fake.setRecruitmentFilters(group, deviceFamilyOsVersionFilter{DeviceFamily: "IPAD"}) },
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{Config: config, Check: expectFilters(fake, group, deviceFamilyOsVersionFilter{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")})},
		},
	})
}

func TestAccBetaRecruitmentCriteria_RemovedOutOfBand(t *testing.T) {
	for name, notFound := range map[string]bool{"null body": false, "not found": true} {
		t.Run(name, func(t *testing.T) {
			fake, group := newCriteriaFake(t)
			config := criteriaConfig(group, iphoneFilter)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{Config: config},
					{
						PreConfig: func() {
							fake.removeRecruitmentCriteria(group)
							fake.mu.Lock()
							fake.directory.criteria.missingIsNotFound = notFound
							fake.mu.Unlock()
						},
						Config:             config,
						PlanOnly:           true,
						ExpectNonEmptyPlan: true,
					},
					{Config: config, Check: resource.TestCheckResourceAttrSet(criteriaAddress, "id")},
				},
			})
		})
	}
}

func TestAccBetaRecruitmentCriteria_DeleteIsIdempotent(t *testing.T) {
	fake, group := newCriteriaFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoRecruitmentCriteria(fake),
		Steps: []resource.TestStep{
			{
				Config: criteriaConfig(group, iphoneFilter),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.directory.criteria.deleteNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_CreateAdoptsCriteriaAfterServerError(t *testing.T) {
	fake, group := newCriteriaFake(t)
	fake.directory.criteria.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: criteriaConfig(group, iphoneFilter),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					state := fake.directory.criteria
					if state.createAttempts != 1 || len(state.criteria) != 1 || state.updates != 0 {
						return fmt.Errorf("expected one create attempt, one criteria and no update, got %d attempts, %d criteria, %d updates", state.createAttempts, len(state.criteria), state.updates)
					}
					if _, ok := state.criteria[s.RootModule().Resources[criteriaAddress].Primary.ID]; !ok {
						return fmt.Errorf("expected state to adopt the criteria the failed create persisted")
					}
					return nil
				},
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_AdoptedCriteriaGetsTheConfiguredFilters(t *testing.T) {
	fake, group := newCriteriaFake(t)
	fake.directory.criteria.createFailure = createFailsAfterPersisting
	// The failed create persists the configured filters, so make the lookup see
	// different ones by changing them before the provider reads them back.
	fake.directory.criteria.afterFailure = func() {
		for _, c := range fake.directory.criteria.criteria {
			c.filters = []deviceFamilyOsVersionFilter{{DeviceFamily: "IPAD"}}
		}
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: criteriaConfig(group, iphoneFilter),
				Check: resource.ComposeAggregateTestCheckFunc(
					expectFilters(fake, group, deviceFamilyOsVersionFilter{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")}),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if fake.directory.criteria.updates != 1 {
							return fmt.Errorf("expected the adopted criteria to be updated once, got %d", fake.directory.criteria.updates)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_CreateReportsServerErrorWhenNothingWasCreated(t *testing.T) {
	fake, group := newCriteriaFake(t)
	fake.directory.criteria.createFailure = createFailsBeforePersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      criteriaConfig(group, iphoneFilter),
				ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+create\s+beta\s+recruitment\s+criteria.*UNEXPECTED_ERROR`),
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_UnknownGroup(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      criteriaConfig("MISSING-GROUP", iphoneFilter),
				ExpectError: regexp.MustCompile(`(?s)Unable\s+to\s+create\s+beta\s+recruitment\s+criteria.*NOT_FOUND`),
			},
		},
	})
}

func TestAccBetaRecruitmentCriteria_ConfigValidation(t *testing.T) {
	for name, tc := range map[string]struct {
		config string
		err    *regexp.Regexp
	}{
		"unknown family":  {"beta_group_id = \"g\"\n  device_family_os_versions = [{ device_family = \"TOASTER\" }]", regexp.MustCompile(`value must be one of`)},
		"empty bound":     {"beta_group_id = \"g\"\n  device_family_os_versions = [{ device_family = \"MAC\", minimum_os_inclusive = \"\" }]", regexp.MustCompile(`string length must be at least 1`)},
		"empty group":     {"beta_group_id = \"\"\n  device_family_os_versions = [{ device_family = \"MAC\" }]", regexp.MustCompile(`string length must be at least 1`)},
		"missing filters": {"beta_group_id = \"g\"", regexp.MustCompile(`(?s)device_family_os_versions.*required`)},
		"missing family":  {"beta_group_id = \"g\"\n  device_family_os_versions = [{ minimum_os_inclusive = \"17.0\" }]", regexp.MustCompile(`(?s)device_family`)},
	} {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{{
					Config:      testProviderConfig + "\nresource \"appstoreconnect_beta_recruitment_criteria\" \"test\" {\n  " + tc.config + "\n}\n",
					PlanOnly:    true,
					ExpectError: tc.err,
				}},
			})
		})
	}
}

func TestSameFilters(t *testing.T) {
	a := []deviceFamilyOsVersionFilter{{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")}, {DeviceFamily: "MAC"}}
	b := []deviceFamilyOsVersionFilter{{DeviceFamily: "MAC"}, {DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0")}}
	if !sameFilters(a, b) {
		t.Fatal("expected the same filters in another order to match")
	}
	for name, other := range map[string][]deviceFamilyOsVersionFilter{
		"bound":   {{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("16.0")}, {DeviceFamily: "MAC"}},
		"family":  {{DeviceFamily: "IPAD", MinimumOsInclusive: strPtr("17.0")}, {DeviceFamily: "MAC"}},
		"length":  {{DeviceFamily: "MAC"}},
		"max set": {{DeviceFamily: "IPHONE", MinimumOsInclusive: strPtr("17.0"), MaximumOsInclusive: strPtr("18.0")}, {DeviceFamily: "MAC"}},
	} {
		if sameFilters(a, other) {
			t.Errorf("expected a different %s not to match", name)
		}
	}
}
