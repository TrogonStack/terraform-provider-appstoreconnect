package provider

import (
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestUploadHistory(t *testing.T) {
	t.Setenv("APP_STORE_CONNECT_EMPTY_UPLOAD_ID", "")
	const empty = `{"data":[]}`
	const next = `{"data":[{"id":"previous","attributes":{"cfBundleVersion":"4","platform":"IOS"}}],"links":{"next":"/v1/apps/123/buildUploads?cursor=2"}}`
	const duplicate = `{"data":[{"id":"current","attributes":{"cfBundleVersion":"5","platform":"IOS"}}]}`
	for _, tc := range []struct {
		name, builds, first, second string
		allow                       bool
	}{
		{"empty history", empty, empty, "", true},
		{"incomplete builds", `{"data":[],"links":{"next":"/v1/builds?cursor=2"}}`, empty, "", false},
		{"missing data", empty, `{}`, "", false},
		{"null data", empty, `{"data":null}`, "", false},
		{"null entry", empty, `{"data":[null]}`, "", false},
		{"missing build", empty, `{"data":[{"id":"current","attributes":{"platform":"IOS"}}]}`, "", false},
		{"missing identity", empty, `{"data":[{"attributes":{"cfBundleVersion":"4","platform":"IOS"}}]}`, "", false},
		{"unknown platform", empty, `{"data":[{"id":"current","attributes":{"cfBundleVersion":"5","platform":"UNKNOWN"}}]}`, "", false},
		{"incomplete second page", empty, next, `{"data":null}`, false},
		{"duplicate on second page", empty, next, duplicate, false},
		{"other platform on second page", empty, next, `{"data":[{"id":"other","attributes":{"cfBundleVersion":"5","platform":"TV_OS"}}]}`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, _ := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/v1/apps/123":
					_, _ = w.Write([]byte(`{"data":{"attributes":{"bundleId":"com.example.test"}}}`))
				case "/v1/builds":
					_, _ = w.Write([]byte(tc.builds))
				case "/v1/apps/123/buildUploads":
					if r.URL.Query().Get("cursor") == "2" {
						_, _ = w.Write([]byte(tc.second))
					} else {
						_, _ = w.Write([]byte(tc.first))
					}
				default:
					t.Errorf("unexpected path %q", r.URL.Path)
					http.NotFound(w, r)
				}
			})
			a := uploadIPA{cfg: &uploadConfig{client: client}}
			v := uploadInput{App: types.StringValue("123"), Version: types.StringValue("1.0"), Build: types.StringValue("5"), Platform: types.StringValue("IOS")}
			info := ipaInfo{Bundle: "com.example.test", Version: "1.0", Build: "5", Platforms: []string{"iPhoneOS"}}
			_, err := a.preflight(t.Context(), v, info)
			if (err == nil) != tc.allow {
				t.Fatalf("allow = %t, got error %v", tc.allow, err)
			}
		})
	}
}
