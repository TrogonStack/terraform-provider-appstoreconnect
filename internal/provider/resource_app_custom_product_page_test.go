package provider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCustomProductPagePayload(t *testing.T) {
	m := pageModel{ID: types.StringValue("page"), App: types.StringValue("app"), Name: types.StringValue("Routes"), Template: types.StringValue("template"), Texts: types.MapValueMust(types.StringType, map[string]attr.Value{"ja": types.StringValue("山"), "en-US": types.StringValue("Trail")})}
	b, err := json.Marshal(pagePayload(m, true))
	if err != nil {
		t.Fatal(err)
	}
	type ref struct{ ID, Type string }
	type record struct {
		ID, Type      string
		Attributes    map[string]string
		Relationships map[string]struct{ Data []ref }
	}
	var body struct{ Included []record }
	if err = json.Unmarshal(b, &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Included) != 3 {
		t.Fatal(string(b))
	}
	v := body.Included[2]
	refs := v.Relationships["appCustomProductPageLocalizations"].Data
	if v.Type != "appCustomProductPageVersions" || len(refs) != 2 {
		t.Fatal(string(b))
	}
	for i, locale := range []string{"en-US", "ja"} {
		l := body.Included[i]
		if l.ID != refs[i].ID || l.Type != refs[i].Type || l.Attributes["locale"] != locale || l.Attributes["promotionalText"] != m.Texts.Elements()[locale].(types.String).ValueString() {
			t.Fatal(string(b))
		}
	}
	b, err = json.Marshal(pagePayload(m, false))
	if err != nil || string(b) != `{"data":{"attributes":{"name":"Routes"},"id":"page","type":"appCustomProductPages"}}` {
		t.Fatalf("unexpected patch %s: %v", b, err)
	}
}

func TestCustomProductPageLookup(t *testing.T) {
	for _, tc := range []struct {
		body             string
		duplicate, found bool
	}{
		{`{"data":[]}`, false, false},
		{`{"data":[{"id":"a","attributes":{"name":"Other"}},{"id":"b","attributes":{"name":"Routes"}}]}`, false, true},
		{`{"data":[{"id":"a","attributes":{"name":"Routes"}},{"id":"b","attributes":{"name":"Routes"}}]}`, true, false},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v1/apps/123/appCustomProductPages" || r.Method != "GET" {
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			}
			_, _ = w.Write([]byte(tc.body))
		}))
		credentials, _ := newTestCredentials(t)
		client := newAPIClient(server.URL, server.Client(), newTokenSource(credentials))
		p, err := (&productPage{client: client}).find(t.Context(), pageModel{App: types.StringValue("123"), Name: types.StringValue("Routes")})
		server.Close()
		if (err != nil) != tc.duplicate || (p != nil) != tc.found || p != nil && p.ID != "b" {
			t.Errorf("lookup returned %v, %v", p, err)
		}
	}
}
