package provider

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const testCSR = "-----BEGIN CERTIFICATE REQUEST-----\nMIIexample1\n-----END CERTIFICATE REQUEST-----\n"
const testOtherCSR = "-----BEGIN CERTIFICATE REQUEST-----\nMIIexample2\n-----END CERTIFICATE REQUEST-----\n"

func certificateConfig(certificateType, csr, extra string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_certificate" "test" {
  certificate_type = %q
  csr_content      = %q
%s}
`, certificateType, csr, extra)
}

func expectNoCertificates(fake *fakeAppStoreConnect) func(*terraform.State) error {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.signing().certificates); n != 0 {
			return fmt.Errorf("expected every certificate to be deleted, %d remain", n)
		}
		return nil
	}
}

func TestAccCertificate_Lifecycle(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCertificates(fake),
		Steps: []resource.TestStep{
			{
				Config: certificateConfig("DEVELOPMENT", testCSR, ""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("appstoreconnect_certificate.test", "id"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "certificate_type", "DEVELOPMENT"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "csr_content", testCSR),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "name", "Example Certificate"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "display_name", "Example Developer"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "platform", "IOS"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "expiration_date", "2027-01-01T00:00:00.000+0000"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "certificate_content", fakeCertificateContent(testCSR)),
					resource.TestCheckResourceAttrSet("appstoreconnect_certificate.test", "serial_number"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "activated", "true"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						state := fake.signing()
						if state.certificateReads != 0 {
							return fmt.Errorf("expected create to build state from the write response, got %d reads", state.certificateReads)
						}
						if sent := state.lastCertificateCreate; sent.CSRContent != testCSR || sent.CertificateType != "DEVELOPMENT" {
							return fmt.Errorf("expected the CSR and type to be sent as configured, got %+v", sent)
						}
						if state.certificateUpdates != 0 {
							return fmt.Errorf("expected no update after create, got %d", state.certificateUpdates)
						}
						return nil
					},
				),
			},
			{
				Config: certificateConfig("DEVELOPMENT", testCSR, "  activated        = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_certificate.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "activated", "false"),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "csr_content", testCSR),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "certificate_content", fakeCertificateContent(testCSR)),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						sent := fake.signing().lastCertificateUpdate
						if sent.Activated == nil || *sent.Activated {
							return fmt.Errorf("expected activated=false to be sent, got %+v", sent)
						}
						return nil
					},
				),
			},
			{
				ResourceName:            "appstoreconnect_certificate.test",
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"csr_content"},
			},
			{
				Config: certificateConfig("DEVELOPMENT", testOtherCSR, "  activated        = false\n"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_certificate.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "csr_content", testOtherCSR),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "certificate_content", fakeCertificateContent(testOtherCSR)),
				),
			},
			{
				Config: certificateConfig("DISTRIBUTION", testOtherCSR, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_certificate.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "certificate_type", "DISTRIBUTION"),
			},
		},
	})
}

func TestAccCertificate_CreateAppliesConfiguredActivated(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCertificates(fake),
		Steps: []resource.TestStep{
			{
				Config: certificateConfig("DEVELOPMENT", testCSR, "  activated        = false\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "activated", "false"),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if n := fake.signing().certificateUpdates; n != 1 {
							return fmt.Errorf("expected one update to apply activated, got %d", n)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestAccCertificate_ImportedCertificateAdoptsCSRWithoutReplacing(t *testing.T) {
	fake := setupFake(t)
	id := fake.addCertificate("DEVELOPMENT")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:             certificateConfig("DEVELOPMENT", testCSR, ""),
				ResourceName:       "appstoreconnect_certificate.test",
				ImportState:        true,
				ImportStateId:      id,
				ImportStatePersist: true,
			},
			{
				Config: certificateConfig("DEVELOPMENT", testCSR, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("appstoreconnect_certificate.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "id", id),
					resource.TestCheckResourceAttr("appstoreconnect_certificate.test", "csr_content", testCSR),
					func(_ *terraform.State) error {
						fake.mu.Lock()
						defer fake.mu.Unlock()
						if n := len(fake.signing().certificates); n != 1 {
							return fmt.Errorf("expected the imported certificate to be kept, got %d certificates", n)
						}
						if fake.signing().certificateUpdates != 0 {
							return fmt.Errorf("expected recording the CSR not to call the API")
						}
						return nil
					},
				),
			},
			{
				Config:   certificateConfig("DEVELOPMENT", testCSR, ""),
				PlanOnly: true,
			},
		},
	})
}

func TestAccCertificate_DeletedOutOfBand(t *testing.T) {
	fake := setupFake(t)
	config := certificateConfig("DEVELOPMENT", testCSR, "")

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: config},
			{
				PreConfig: func() {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					clear(fake.signing().certificates)
				},
				Config:             config,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: config,
				Check:  resource.TestCheckResourceAttrSet("appstoreconnect_certificate.test", "id"),
			},
		},
	})
}

func TestAccCertificate_DeleteIsIdempotent(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCertificates(fake),
		Steps: []resource.TestStep{
			{
				Config: certificateConfig("DEVELOPMENT", testCSR, ""),
				Check: func(_ *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					fake.signing().certificateDeleteReportsNotFound = true
					return nil
				},
			},
		},
	})
}

func TestAccCertificate_ConfigValidation(t *testing.T) {
	invalid := map[string]struct {
		certificateType, csr string
		err                  *regexp.Regexp
	}{
		"unknown type":   {"DEVELOPER", testCSR, regexp.MustCompile(`value must be one of`)},
		"apple pay type": {"APPLE_PAY", testCSR, regexp.MustCompile(`value must be one of`)},
		"pass type id":   {"PASS_TYPE_ID", testCSR, regexp.MustCompile(`value must be one of`)},
		"lowercase type": {"development", testCSR, regexp.MustCompile(`value must be one of`)},
		"empty csr":      {"DEVELOPMENT", "", regexp.MustCompile(`string length must be at least 1`)},
	}

	for name, tc := range invalid {
		t.Run(name, func(t *testing.T) {
			setupFake(t)
			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      certificateConfig(tc.certificateType, tc.csr, ""),
						PlanOnly:    true,
						ExpectError: tc.err,
					},
				},
			})
		})
	}
}

func TestAccCertificate_RejectedCSRIsAnAPIError(t *testing.T) {
	fake := setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             expectNoCertificates(fake),
		Steps: []resource.TestStep{
			{
				Config:      certificateConfig("DEVELOPMENT", "not a csr", ""),
				ExpectError: regexp.MustCompile(`(?s)Unable to create certificate.*ENTITY_ERROR.ATTRIBUTE.INVALID`),
			},
		},
	})
}

func TestAccCertificate_FailedCreateIsNeverAdopted(t *testing.T) {
	for name, failure := range map[string]fakeCreateFailure{
		"after persisting":  createFailsAfterPersisting,
		"before persisting": createFailsBeforePersisting,
	} {
		t.Run(name, func(t *testing.T) {
			fake := setupFake(t)
			fake.mu.Lock()
			fake.signing().certificateCreateFailure = failure
			fake.mu.Unlock()

			resource.Test(t, resource.TestCase{
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						Config:      certificateConfig("DEVELOPMENT", testCSR, ""),
						ExpectError: regexp.MustCompile(`(?s)Certificate May Have Been Created.*HTTP 500.*terraform\s+import\s+<address>\s+<id>`),
						Check: func(_ *terraform.State) error {
							fake.mu.Lock()
							defer fake.mu.Unlock()
							if n := fake.signing().certificateCreates; n != 1 {
								return fmt.Errorf("expected the create not to be retried, got %d requests", n)
							}
							return nil
						},
					},
				},
			})
		})
	}
}

func TestAccCertificate_ImportMissingCertificate(t *testing.T) {
	setupFake(t)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:        certificateConfig("DEVELOPMENT", testCSR, ""),
				ResourceName:  "appstoreconnect_certificate.test",
				ImportState:   true,
				ImportStateId: "NOSUCHID",
				ExpectError:   regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}
