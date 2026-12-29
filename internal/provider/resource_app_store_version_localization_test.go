package provider

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"sync"
	"testing"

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
	failPost   bool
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
		if f.failPost {
			if f.conflict {
				f.attributes["marketingUrl"] = "https://other.example.com"
			}
			writeError(w, 500, "UNEXPECTED_ERROR", "write outcome unknown")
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
			f.failPost = true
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
