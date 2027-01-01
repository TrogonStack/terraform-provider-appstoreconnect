package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestEventRoundTrip(t *testing.T) {
	for _, factory := range []func() resource.Resource{newAppEvent, newAppEventLocalization} {
		r := factory().(*eventResource)
		t.Run(r.suffix, func(t *testing.T) {
			ctx := context.Background()
			var schema resource.SchemaResponse
			r.Schema(ctx, resource.SchemaRequest{}, &schema)
			p := tfsdk.Plan{Schema: schema.Schema}
			values := map[string]attr.Value{"id": types.StringUnknown(), r.parentKey: types.StringValue("123")}
			for k := range r.fields {
				values[k] = types.StringValue(k)
			}
			if r.parent == "app" {
				values["purchase_requirement"] = types.StringValue("NO_COST_ASSOCIATED")
				values["additional_territories"] = types.SetValueMust(types.StringType, []attr.Value{types.StringValue("CAN"), types.StringValue("FRA")})
				for k, v := range map[string]string{"publish_start": "2030-01-01T00:00:00Z", "event_start": "2030-01-02T00:00:00Z", "event_end": "2030-01-09T00:00:00Z", "territory": "USA"} {
					values[k] = types.StringValue(v)
				}
			}
			if d := p.Set(ctx, types.ObjectValueMust(schema.Schema.Type().(types.ObjectType).AttrTypes, values)); d.HasError() {
				t.Fatal(d)
			}
			var stored map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				expected := "/v1/" + r.collection
				if q.Method != "POST" {
					expected += "/456"
				}
				if q.URL.Path != expected {
					t.Errorf("unexpected path %s", q.URL.Path)
				}
				switch q.Method {
				case "POST", "PATCH":
					var body struct{ Data map[string]any }
					if err := json.NewDecoder(q.Body).Decode(&body); err != nil {
						t.Error(err)
						return
					}
					stored = body.Data
					if q.Method == "POST" {
						if stored["relationships"] == nil {
							t.Error("missing parent")
						}
						stored["id"] = "456"
					} else if stored["relationships"] != nil || stored["attributes"].(map[string]any)["locale"] != nil {
						t.Error("immutable field in patch")
					}
				case "DELETE":
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if err := json.NewEncoder(w).Encode(map[string]any{"data": stored}); err != nil {
					t.Error(err)
				}
			}))
			defer server.Close()
			credentials, _ := newTestCredentials(t)
			r.client = newAPIClient(server.URL, server.Client(), newTokenSource(credentials))
			var c resource.CreateResponse
			r.Create(ctx, resource.CreateRequest{Plan: p}, &c)
			if c.Diagnostics.HasError() {
				t.Fatal(c.Diagnostics)
			}
			var read resource.ReadResponse
			r.Read(ctx, resource.ReadRequest{State: c.State}, &read)
			if read.Diagnostics.HasError() || !read.State.Raw.Equal(c.State.Raw) {
				t.Fatal(read.Diagnostics, read.State.Raw)
			}
			p.Raw = read.State.Raw
			var update resource.UpdateResponse
			r.Update(ctx, resource.UpdateRequest{Plan: p}, &update)
			if update.Diagnostics.HasError() {
				t.Fatal(update.Diagnostics)
			}
			var del resource.DeleteResponse
			r.Delete(ctx, resource.DeleteRequest{State: update.State}, &del)
			if del.Diagnostics.HasError() {
				t.Fatal(del.Diagnostics)
			}
		})
	}
}
func TestInvalidSchedule(t *testing.T) {
	if _, err := eventSchedule(map[string]string{"publish_start": "2030-01-01T00:00:00Z", "event_start": "2030-01-04T00:00:00Z", "event_end": "2030-01-03T00:00:00Z"}); err == nil {
		t.Fatal("accepted reversed dates")
	}
}
