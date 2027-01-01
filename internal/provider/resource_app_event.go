package provider

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// Both endpoints have an immutable parent which Apple omits in GET responses.
type eventResource struct {
	client                                            *apiClient
	suffix, collection, parent, parentType, parentKey string
	fields                                            map[string]string
}

func newAppEvent() resource.Resource {
	return &eventResource{suffix: "app_event", collection: "appEvents", parent: "app", parentType: "apps", parentKey: "app_id", fields: map[string]string{"reference_name": "referenceName", "badge": "badge", "deep_link": "deepLink", "primary_locale": "primaryLocale", "priority": "priority", "purpose": "purpose", "purchase_requirement": "purchaseRequirement"}}
}
func newAppEventLocalization() resource.Resource {
	return &eventResource{suffix: "app_event_localization", collection: "appEventLocalizations", parent: "appEvent", parentType: "appEvents", parentKey: "app_event_id", fields: map[string]string{"locale": "locale", "name": "name", "short_description": "shortDescription", "long_description": "longDescription"}}
}
func (r *eventResource) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_" + r.suffix
}
func (r *eventResource) Configure(_ context.Context, q resource.ConfigureRequest, s *resource.ConfigureResponse) {
	if q.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = q.ProviderData.(*apiClient)
	if !ok {
		s.Diagnostics.AddError("Unexpected client", fmt.Sprintf("Expected *apiClient, got %T", q.ProviderData))
	}
}

var scheduleKeys = map[string]string{"publish_start": "publishStart", "event_start": "eventStart", "event_end": "eventEnd", "territory": "territories"}

func (r *eventResource) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	fixed := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	a := map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}, r.parentKey: schema.StringAttribute{Required: true, PlanModifiers: fixed}}
	for k := range r.fields {
		f := schema.StringAttribute{Required: true}
		switch k {
		case "locale":
			f.PlanModifiers = fixed
		case "name", "short_description", "long_description":
			f.Validators = []validator.String{stringvalidator.UTF8LengthBetween(1, map[string]int{"name": 30, "short_description": 50, "long_description": 120}[k])}
		case "badge":
			f.Validators = []validator.String{stringvalidator.OneOf("LIVE_EVENT", "PREMIERE", "CHALLENGE", "COMPETITION", "NEW_SEASON", "MAJOR_UPDATE", "SPECIAL_EVENT")}
		case "priority":
			f.Validators = []validator.String{stringvalidator.OneOf("NORMAL", "HIGH")}
		case "purchase_requirement":
			f = schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()}}
		case "purpose":
			f.Validators = []validator.String{stringvalidator.OneOf("APPROPRIATE_FOR_ALL_USERS", "ATTRACT_NEW_USERS", "KEEP_ACTIVE_USERS_INFORMED", "BRING_BACK_LAPSED_USERS")}
		}
		a[k] = f
	}
	if r.parent == "app" {
		a["additional_territories"] = schema.SetAttribute{Optional: true, ElementType: types.StringType, Description: "Other storefront codes sharing the same schedule."}
		for k := range scheduleKeys {
			a[k] = schema.StringAttribute{Required: true, Description: "UTC timestamp (YYYY-MM-DDTHH:MM:SSZ) or three-letter territory code for territory."}
		}
	}
	s.Schema = schema.Schema{Attributes: a, Description: "Manages in-app event metadata. All territories share one schedule. Import with " + r.parentKey + "/id. Does not submit for review."}
}

type eventReply struct {
	Data struct {
		ID         string         `json:"id"`
		Attributes map[string]any `json:"attributes"`
	} `json:"data"`
}

func eventValue(ctx context.Context, state tfsdk.State, k string, d *diag.Diagnostics) string {
	var v types.String
	d.Append(state.GetAttribute(ctx, path.Root(k), &v)...)
	return v.ValueString()
}
func (r *eventResource) endpoint(id string) string {
	return "/v1/" + r.collection + "/" + url.PathEscape(id)
}
func eventSchedule(v map[string]string) (map[string]any, error) {
	a := map[string]any{"territories": []string{v["territory"]}}
	for _, k := range []string{"publish_start", "event_start", "event_end"} {
		t, err := time.Parse(time.RFC3339, v[k])
		if err != nil || t.UTC().Format(time.RFC3339) != v[k] {
			return nil, fmt.Errorf("expected UTC seconds for %s", k)
		}
		a[scheduleKeys[k]] = v[k]
	}
	if v["publish_start"] > v["event_start"] || v["event_start"] >= v["event_end"] {
		return nil, fmt.Errorf("publish_start must precede or equal event_start and event_end must be later")
	}
	return a, nil
}
func (r *eventResource) write(ctx context.Context, p tfsdk.Plan, create bool, state *tfsdk.State, d *diag.Diagnostics) {
	planned := tfsdk.State(p)
	attrs := map[string]any{}
	for k, api := range r.fields {
		if create || k != "locale" {
			val := eventValue(ctx, planned, k, d)
			if k != "purchase_requirement" || val != "" {
				attrs[api] = val
			}
		}
	}
	if r.parent == "app" {
		v := map[string]string{}
		for k := range scheduleKeys {
			v[k] = eventValue(ctx, planned, k, d)
		}
		schedule, err := eventSchedule(v)
		if err != nil {
			d.AddError("Invalid schedule", err.Error())
			return
		}
		var extra types.Set
		d.Append(planned.GetAttribute(ctx, path.Root("additional_territories"), &extra)...)
		if !extra.IsNull() {
			var codes []string
			d.Append(extra.ElementsAs(ctx, &codes, false)...)
			if d.HasError() {
				return
			}
			if slices.Contains(codes, v["territory"]) {
				d.AddError("Duplicate territory", "Exclude territory from additional_territories.")
				return
			}
			slices.Sort(codes)
			schedule["territories"] = append([]string{v["territory"]}, codes...)
		}
		attrs["territorySchedules"] = []any{schedule}
	}
	data := map[string]any{"type": r.collection, "attributes": attrs}
	body := map[string]any{"data": data}
	var reply eventReply
	var err error
	if create {
		parent := eventValue(ctx, planned, r.parentKey, d)
		data["relationships"] = map[string]any{r.parent: map[string]any{"data": map[string]string{"type": r.parentType, "id": parent}}}
		if d.HasError() {
			return
		}
		err = r.client.post(ctx, "/v1/"+r.collection, body, &reply)
	} else {
		id := eventValue(ctx, planned, "id", d)
		if d.HasError() {
			return
		}
		data["id"] = id
		err = r.client.patch(ctx, r.endpoint(id), body, &reply)
	}
	if err != nil {
		d.AddError("Writing "+r.collection, err.Error())
		return
	}
	if reply.Data.ID == "" {
		d.AddError("Missing resource ID", "Check App Store Connect before retrying.")
		return
	}
	*state = planned
	d.Append(state.SetAttribute(ctx, path.Root("id"), reply.Data.ID)...)
}
func (r *eventResource) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	r.write(ctx, q.Plan, true, &s.State, &s.Diagnostics)
}
func (r *eventResource) Update(ctx context.Context, q resource.UpdateRequest, s *resource.UpdateResponse) {
	r.write(ctx, q.Plan, false, &s.State, &s.Diagnostics)
}
func (r *eventResource) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	id := eventValue(ctx, q.State, "id", &s.Diagnostics)
	if s.Diagnostics.HasError() {
		return
	}
	var reply eventReply
	err := r.client.get(ctx, r.endpoint(id), nil, &reply)
	if isNotFound(err) {
		s.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		s.Diagnostics.AddError("Reading "+r.collection, err.Error())
		return
	}
	s.State = q.State
	a := reply.Data.Attributes
	for k, api := range r.fields {
		if a[api] == nil {
			s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root(k), types.StringNull())...)
			continue
		}
		s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root(k), a[api])...)
	}
	if r.parent != "app" {
		return
	}
	schedules, _ := a["territorySchedules"].([]any)
	if len(schedules) != 1 {
		s.Diagnostics.AddError("Unsupported event", "Expected exactly one schedule.")
		return
	}
	schedule, _ := schedules[0].(map[string]any)
	territories, _ := schedule["territories"].([]any)
	if len(territories) == 0 {
		s.Diagnostics.AddError("Unsupported schedule", "Expected at least one territory.")
		return
	}
	base := eventValue(ctx, q.State, "territory", &s.Diagnostics)
	if !slices.Contains(territories, any(base)) {
		base = fmt.Sprint(territories[0])
	}
	var extra []string
	for _, code := range territories {
		if code != base {
			extra = append(extra, fmt.Sprint(code))
		}
	}
	var prior types.Set
	s.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root("additional_territories"), &prior)...)
	if len(extra) > 0 || !prior.IsNull() {
		if extra == nil {
			extra = []string{}
		}
		s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root("additional_territories"), extra)...)
	}
	for k, api := range scheduleKeys {
		v := any(base)
		if k != "territory" {
			t, e := time.Parse(time.RFC3339, fmt.Sprint(schedule[api]))
			if e != nil {
				s.Diagnostics.AddError("Invalid timestamp", e.Error())
				return
			}
			v = t.UTC().Format(time.RFC3339)
		}
		s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root(k), v)...)
	}
}
func (r *eventResource) Delete(ctx context.Context, q resource.DeleteRequest, s *resource.DeleteResponse) {
	id := eventValue(ctx, q.State, "id", &s.Diagnostics)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.client.delete(ctx, r.endpoint(id), nil); err != nil && !isNotFound(err) {
		s.Diagnostics.AddError("Deleting "+r.collection, err.Error())
	}
}
func (r *eventResource) ImportState(ctx context.Context, q resource.ImportStateRequest, s *resource.ImportStateResponse) {
	p, id, ok := strings.Cut(q.ID, "/")
	if !ok || p == "" || id == "" || strings.Contains(id, "/") {
		s.Diagnostics.AddError("Invalid import ID", "Expected "+r.parentKey+"/id")
		return
	}
	s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root(r.parentKey), p)...)
	s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root("id"), id)...)
}
