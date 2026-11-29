package provider

import (
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// stringSetOf builds a set of strings. It never returns a null set, because an
// empty list from the API is a real value.
func stringSetOf(values []string) types.Set {
	elements := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elements = append(elements, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elements)
}

// stringsFromSet returns the elements of a set and whether the set holds a
// value, which is false for a null or unknown set.
func stringsFromSet(ctx context.Context, set types.Set) ([]string, bool, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, false, nil
	}
	var values []string
	diags := set.ElementsAs(ctx, &values, false)
	return values, true, diags
}

// sameStrings reports whether both lists hold the same elements, ignoring order and repeats.
func sameStrings(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}
