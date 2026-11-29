package provider

import "github.com/hashicorp/terraform-plugin-framework/types"

func optionalString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// changedString records a change of a nullable string attribute in an update
// body. A value that moved to null is recorded as nil, which clears it.
func changedString(changes map[string]*string, key string, plan, state types.String) {
	if plan.Equal(state) {
		return
	}
	changes[key] = optionalString(plan)
}

// changedAny is changedString for update bodies that also carry booleans.
func changedAny(changes map[string]any, key string, plan, state types.String) {
	if plan.Equal(state) {
		return
	}
	if v := optionalString(plan); v != nil {
		changes[key] = *v
		return
	}
	changes[key] = nil
}

// plannedString is the value a configured optional string attribute has on the
// API: a null one is the empty string.
func plannedString(v types.String) string {
	if v.IsNull() || v.IsUnknown() {
		return ""
	}
	return v.ValueString()
}
