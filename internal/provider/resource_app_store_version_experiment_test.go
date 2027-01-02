package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"reflect"
	"testing"
)

func TestExperimentEndpointsAndRelationships(t *testing.T) {
	for _, tc := range []struct {
		r                           resource.Resource
		endpoint, kind, key, parent string
	}{
		{newExperiment(), "/v2/appStoreVersionExperiments", "appStoreVersionExperiments", "app", "apps"},
		{newTreatment(), "/v1/appStoreVersionExperimentTreatments", "appStoreVersionExperimentTreatments", "appStoreVersionExperimentV2", "appStoreVersionExperiments"},
		{newTreatmentLocale(), "/v1/appStoreVersionExperimentTreatmentLocalizations", "appStoreVersionExperimentTreatmentLocalizations", "appStoreVersionExperimentTreatment", "appStoreVersionExperimentTreatments"},
	} {
		r := tc.r.(*experimentResource)
		if r.endpoint() != tc.endpoint {
			t.Fatal(r.endpoint())
		}
		want := map[string]any{"data": map[string]any{"type": tc.kind, "attributes": map[string]any{}, "relationships": map[string]any{tc.key: map[string]any{"data": map[string]string{"type": tc.parent, "id": "parent"}}}}}
		if got := r.payload("parent", map[string]any{}); !reflect.DeepEqual(got, want) {
			t.Fatalf("%#v", got)
		}
	}
}
func TestExperimentCoverOrder(t *testing.T) {
	got := coverOrder("b", []screenshotPlacement{{ID: "a"}, {ID: "b"}, {ID: "c"}}).Data
	if len(got) != 3 || got[0].ID != "b" || got[1].ID != "a" || got[2].ID != "c" {
		t.Fatalf("%#v", got)
	}
}

func TestDisplacedPlacement(t *testing.T) {
	rows := []screenshotPlacement{{ID: "cover"}, {ID: "old"}, {ID: "later"}}
	rows[0].Image.ID = "a"
	rows[1].Image.ID = "b"
	rows[2].Image.ID = "c"
	for _, tc := range []struct {
		image, want string
		fail        bool
	}{{"b", "old", false}, {"a", "", true}, {"c", "", true}, {"absent", "", false}} {
		got, err := displacedPlacement(rows, "cover", tc.image)
		if got != tc.want || (err != nil) != tc.fail {
			t.Fatalf("%s: %q %v", tc.image, got, err)
		}
	}
}
