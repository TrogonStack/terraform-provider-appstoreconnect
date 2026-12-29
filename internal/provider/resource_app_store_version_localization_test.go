package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

const versionLocalizationAddress = "appstoreconnect_app_store_version_localization.test"

func versionLocalizationConfig(host string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_store_version_localization" "test" {
  app_store_version_id = "version"
  locale = "en-US"
  marketing_url = "https://%s"
  support_url = "https://%s/support"
}
`, host, host)
}

type versionLocalizationFake struct {
	mu         sync.Mutex
	attributes map[string]string
	posted     bool
	patches    []map[string]string
	postError  int
	conflict   bool
}

func setupVersionLocalization(t *testing.T) *versionLocalizationFake {
	t.Helper()
	f := &versionLocalizationFake{}
	testAPIClient, _ = newTestServer(t, f.handle)
	t.Cleanup(func() { testAPIClient = nil })
	return f
}

func (f *versionLocalizationFake) handle(w http.ResponseWriter, req *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	item := versionLocalization{ID: "loc", Type: "appStoreVersionLocalizations", Attributes: f.attributes}
	switch req.Method + " " + req.URL.Path {
	case "GET /v1/appStoreVersions/version/appStoreVersionLocalizations":
		if req.URL.Query().Get("filter[locale]") != "en-US" {
			writeError(w, 400, "BAD_REQUEST", "wrong locale filter")
			return
		}
		items := []versionLocalization{{ID: "different", Attributes: map[string]string{"locale": "en-GB"}}}
		if f.attributes != nil {
			items = append(items, item)
		}
		writeJSON(w, 200, document[[]versionLocalization]{Data: items})
	case "POST /v1/appStoreVersionLocalizations":
		var body document[versionLocalization]
		if json.NewDecoder(req.Body).Decode(&body) != nil || body.Data.Type != "appStoreVersionLocalizations" || body.Data.Relationships == nil || body.Data.Relationships.AppStoreVersion.Data == nil || *body.Data.Relationships.AppStoreVersion.Data != (resourceIdentifier{Type: "appStoreVersions", ID: "version"}) || body.Data.Attributes["locale"] != "en-US" || len(body.Data.Attributes) != 3 || f.posted {
			writeError(w, 400, "BAD_REQUEST", "invalid create request")
			return
		}
		f.posted = true
		f.attributes = body.Data.Attributes
		f.attributes["description"] = "Existing copy"
		f.attributes["whatsNew"] = "Existing notes"
		item.Attributes = f.attributes
		if f.postError != 0 {
			if f.conflict {
				f.attributes["marketingUrl"] = "https://other.example.com"
			}
			writeError(w, f.postError, "UNEXPECTED_ERROR", "create failed")
			return
		}
		writeJSON(w, 201, document[versionLocalization]{Data: item})
	case "GET /v1/appStoreVersionLocalizations/loc":
		if f.attributes == nil {
			writeError(w, 404, "NOT_FOUND", "missing")
			return
		}
		if req.URL.Query().Get("include") == "appStoreVersion" {
			item.Relationships = &versionLocalizationRelationships{AppStoreVersion: toOneRelationship{Data: &resourceIdentifier{Type: "appStoreVersions", ID: "version"}}}
		}
		writeJSON(w, 200, document[versionLocalization]{Data: item})
	case "PATCH /v1/appStoreVersionLocalizations/loc":
		var body document[versionLocalization]
		if json.NewDecoder(req.Body).Decode(&body) != nil || body.Data.Type != "appStoreVersionLocalizations" || body.Data.ID != "loc" || body.Data.Relationships != nil {
			writeError(w, 400, "BAD_REQUEST", "invalid patch")
			return
		}
		f.patches = append(f.patches, body.Data.Attributes)
		maps.Copy(f.attributes, body.Data.Attributes)
		writeJSON(w, 200, document[versionLocalization]{Data: item})
	case "DELETE /v1/appStoreVersionLocalizations/loc":
		f.attributes = nil
		w.WriteHeader(http.StatusNoContent)
	default:
		writeError(w, 400, "BAD_REQUEST", "unexpected API call")
	}
}

func TestAccAppStoreVersionLocalization_Lifecycle(t *testing.T) {
	f := setupVersionLocalization(t)
	const addr = versionLocalizationAddress
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy: func(_ *terraform.State) error {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.attributes != nil {
				return fmt.Errorf("localization still present")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{Config: versionLocalizationConfig("example.org"), Check: resource.TestCheckResourceAttr(addr, "id", "loc")},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{ResourceName: addr, ImportState: true, ImportStateId: "version/en-US", ImportStateVerify: true},
			{Config: versionLocalizationConfig("example.com"), PreConfig: func() {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.attributes["description"] = "Edited by publisher"
			}, Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckResourceAttr(addr, "description", "Edited by publisher"),
				resource.TestCheckResourceAttr(addr, "whats_new", "Existing notes"),
				resource.TestCheckResourceAttr(addr, "marketing_url", "https://example.com"),
				resource.TestCheckResourceAttr(addr, "support_url", "https://example.com/support"),
				func(_ *terraform.State) error {
					f.mu.Lock()
					defer f.mu.Unlock()
					if len(f.patches) != 1 || !maps.Equal(f.patches[0], map[string]string{"marketingUrl": "https://example.com", "supportUrl": "https://example.com/support"}) {
						return fmt.Errorf("unexpected updates: %v", f.patches)
					}
					return nil
				},
			)},
		},
	})
}

func TestAccAppStoreVersionLocalization_Existing(t *testing.T) {
	f := setupVersionLocalization(t)
	f.attributes = map[string]string{"locale": "en-US"}
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    []resource.TestStep{{Config: versionLocalizationConfig("example.com"), ExpectError: regexp.MustCompile("localization already exists")}},
	})
}

func TestAccAppStoreVersionLocalization_UnknownOutcome(t *testing.T) {
	for _, conflict := range []bool{true, false} {
		t.Run(fmt.Sprintf("conflict=%v", conflict), func(t *testing.T) {
			f := setupVersionLocalization(t)
			f.postError = http.StatusInternalServerError
			f.conflict = conflict
			step := resource.TestStep{Config: versionLocalizationConfig("example.com")}
			if conflict {
				step.ExpectError = regexp.MustCompile("Conflicting App Store version localization")
			} else {
				step.Check = resource.TestCheckResourceAttr(versionLocalizationAddress, "id", "loc")
			}
			resource.Test(t, resource.TestCase{ProtoV6ProviderFactories: testAccProtoV6ProviderFactories, Steps: []resource.TestStep{step}})
		})
	}
}

func TestAccAppStoreVersionLocalization_RequiresImportAfterRejectedCreate(t *testing.T) {
	f := setupVersionLocalization(t)
	f.postError = http.StatusTooManyRequests
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config:      versionLocalizationConfig("example.com"),
			ExpectError: regexp.MustCompile("localization already exists"),
		}},
	})
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.attributes == nil || len(f.patches) != 0 {
		t.Fatal("a localization created by another publisher was changed or deleted")
	}
}

func TestAccAppStoreVersionLocalization_RequiresImportForCopiedLocale(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	fake.setAppStoreVersionState(versionID, "READY_FOR_DISTRIBUTION")
	id := fake.addAppStoreVersionLocalization(versionID, appStoreVersionLocalizationAttributes{Locale: "en-US", Description: "Preserve this"})
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testProviderConfig + fmt.Sprintf(`resource "appstoreconnect_app_store_version_localization" "existing" {
				app_store_version_id = %q
				locale = "en-US"
				description = "Replacement"
			}`, versionID),
			ExpectError: regexp.MustCompile("localization already exists"),
		}},
	})
	if current, ok := fake.appStoreVersionLocalization(id); !ok || current.Description != "Preserve this" {
		t.Fatal("existing localization changed before import")
	}
}

func appStoreVersionLocalizationConfig(versionID, locale, body string) string {
	return testProviderConfig + fmt.Sprintf(`
resource "appstoreconnect_app_store_version_localization" "test" {
  app_store_version_id = %q
  locale               = %q
%s}
`, versionID, locale, body)
}

func TestAccAppStoreVersionLocalization_CreateAdoptsLocalizationAfterServerError(t *testing.T) {
	fastLocalizationCreateRetries(t)
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	fake.createFailure = createFailsAfterPersisting

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appStoreVersionLocalizationConfig(versionID, "de-DE", `  description = "Beschreibung"`+"\n"),
				Check: func(s *terraform.State) error {
					fake.mu.Lock()
					defer fake.mu.Unlock()
					if n := len(fake.appStoreVersions.localizations); n != 1 {
						return fmt.Errorf("expected the failed create to leave exactly one localization, got %d", n)
					}
					if n := fake.appStoreVersions.localizationCreates; n != 1 {
						return fmt.Errorf("expected the persisted create to be adopted without a second POST, got %d POSTs", n)
					}
					id := s.RootModule().Resources[versionLocalizationAddress].Primary.ID
					if localization, ok := fake.appStoreVersions.localizations[id]; !ok || localization.attributes.Description != "Beschreibung" {
						return fmt.Errorf("expected state to adopt the localization the failed create persisted, got %q", id)
					}
					return nil
				},
			},
		},
	})
}

// fastLocalizationCreateRetries removes the waits between the attempts of a create.
func fastLocalizationCreateRetries(t *testing.T) {
	t.Helper()
	saved := createRetryDelays
	createRetryDelays = make([]time.Duration, len(saved))
	t.Cleanup(func() { createRetryDelays = saved })
}

func expectLocalizationCreates(fake *fakeAppStoreConnect, want int) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if got := fake.appStoreVersions.localizationCreates; got != want {
			return fmt.Errorf("expected %d create requests to reach App Store Connect, got %d", want, got)
		}
		return nil
	}
}

func expectNoPendingFaults(fake *fakeAppStoreConnect) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		if n := len(fake.faults); n != 0 {
			return fmt.Errorf("expected every injected failure to have been hit, %d left", n)
		}
		return nil
	}
}

func TestAccAppStoreVersionLocalization_CreateRetriesUnauthorizedAndRateLimit(t *testing.T) {
	fastLocalizationCreateRetries(t)
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	fake.failRequest("POST", "/appStoreVersionLocalizations", 0, http.StatusUnauthorized)
	fake.failRequest("POST", "/appStoreVersionLocalizations", 0, http.StatusTooManyRequests)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: appStoreVersionLocalizationConfig(versionID, "de-DE", `  description = "Beschreibung"`+"\n"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(versionLocalizationAddress, "description", "Beschreibung"),
					expectLocalizationCreates(fake, 1),
					expectNoPendingFaults(fake),
				),
			},
		},
	})
}

func TestAccAppStoreVersionLocalization_CreateGivesUpAfterFourServerErrors(t *testing.T) {
	fastLocalizationCreateRetries(t)
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	for range len(createRetryDelays) + 1 {
		fake.failRequest("POST", "/appStoreVersionLocalizations", 0, http.StatusInternalServerError)
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appStoreVersionLocalizationConfig(versionID, "de-DE", `  description = "Beschreibung"`+"\n"),
				ExpectError: regexp.MustCompile(`HTTP\s+500:\s+UNEXPECTED_ERROR`),
			},
		},
		CheckDestroy: resource.ComposeAggregateTestCheckFunc(
			expectLocalizationCreates(fake, 0),
			expectNoPendingFaults(fake),
		),
	})
}

func TestAccAppStoreVersionLocalization_CreateDoesNotRetryClientErrors(t *testing.T) {
	fastLocalizationCreateRetries(t)
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	fake.failRequest("POST", "/appStoreVersionLocalizations", 0, http.StatusBadRequest)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      appStoreVersionLocalizationConfig(versionID, "de-DE", `  description = "Beschreibung"`+"\n"),
				ExpectError: regexp.MustCompile(`HTTP\s+400:\s+UNEXPECTED_ERROR`),
			},
		},
		CheckDestroy: func(_ *terraform.State) error {
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if fake.appStoreVersions.localizationCreates != 0 || len(fake.appStoreVersions.localizations) != 0 {
				return fmt.Errorf("expected the rejected create not to be tried again, %d creates reached App Store Connect", fake.appStoreVersions.localizationCreates)
			}
			return nil
		},
	})
}

func TestAccAppStoreVersionLocalization_ConfigValidation(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)

	// Lengths count characters, not bytes, keywords included.
	longest := fmt.Sprintf(`
  description      = %q
  whats_new        = %q
  promotional_text = %q
  keywords         = %q
`, strings.Repeat("ä", 4000), strings.Repeat("ü", 4000), strings.Repeat("ö", 170), strings.Repeat("ß", 100))
	steps := []resource.TestStep{
		{
			Config:             appStoreVersionLocalizationConfig(versionID, "de-DE", longest),
			PlanOnly:           true,
			ExpectNonEmptyPlan: true,
		},
	}
	for attribute, value := range map[string]string{
		"description":      strings.Repeat("a", 4001),
		"whats_new":        strings.Repeat("a", 4001),
		"promotional_text": strings.Repeat("a", 171),
		"keywords":         strings.Repeat("a", 101),
	} {
		steps = append(steps, resource.TestStep{
			Config:      appStoreVersionLocalizationConfig(versionID, "de-DE", fmt.Sprintf("  %s = %q\n", attribute, value)),
			ExpectError: regexp.MustCompile(`(?s)Invalid\s+Attribute\s+Value\s+Length.*Attribute\s+` + attribute + `\s`),
		})
	}
	steps = append(steps,
		resource.TestStep{
			Config:      appStoreVersionLocalizationConfig(versionID, "", ""),
			ExpectError: regexp.MustCompile(`(?s)locale.*at least 1`),
		},
		resource.TestStep{
			Config:      appStoreVersionLocalizationConfig("", "de-DE", ""),
			ExpectError: regexp.MustCompile(`(?s)app_store_version_id.*at least 1`),
		},
	)

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

func expectLocalizationUpdates(fake *fakeAppStoreConnect, want ...map[string]string) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		fake.mu.Lock()
		defer fake.mu.Unlock()
		got := fake.appStoreVersions.localizationUpdates
		if len(got) != len(want) {
			return fmt.Errorf("expected %d updates, got %d: %+v", len(want), len(got), got)
		}
		for i := range want {
			if len(got[i]) != len(want[i]) {
				return fmt.Errorf("update %d: expected exactly %v to be sent, got %v", i, want[i], got[i])
			}
			for name, value := range want[i] {
				sent, ok := got[i][name]
				switch {
				case !ok:
					return fmt.Errorf("update %d: expected %s to be sent, got %v", i, name, got[i])
				case value == "<null>" && sent != nil:
					return fmt.Errorf("update %d: expected %s to be sent as null, got %q", i, name, *sent)
				case value != "<null>" && (sent == nil || *sent != value):
					return fmt.Errorf("update %d: expected %s=%q, got %v", i, name, value, sent)
				}
			}
		}
		fake.appStoreVersions.localizationUpdates = nil
		return nil
	}
}

func TestAccAppStoreVersionLocalization_ExplicitClear(t *testing.T) {
	fake := setupFake(t)
	_, versionID := seedEditableVersion(fake)
	config := func(body string) string {
		return appStoreVersionLocalizationConfig(versionID, "de-DE", body+"\n")
	}
	cleared := config(`  promotional_text = ""`)
	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: config(`  keywords = "beispiel,spiel"
  promotional_text = "Neu"
  marketing_url = ""`),
				Check: expectLocalizationUpdates(fake),
			},
			{
				Config: cleared,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(versionLocalizationAddress, "keywords", "beispiel,spiel"),
					resource.TestCheckResourceAttr(versionLocalizationAddress, "promotional_text", ""),
					expectLocalizationUpdates(fake, map[string]string{"promotionalText": "<null>"}),
				),
			},
			{Config: cleared, PlanOnly: true},
			{Config: config(""), PlanOnly: true},
		},
	})
}
