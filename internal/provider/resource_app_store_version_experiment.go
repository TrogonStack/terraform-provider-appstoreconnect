package provider

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const (
	experiments      = "appStoreVersionExperiments"
	treatments       = "appStoreVersionExperimentTreatments"
	treatmentLocales = "appStoreVersionExperimentTreatmentLocalizations"
)

type experimentResource struct {
	client                                            *apiClient
	suffix, kind, parentKey, parentType, relationship string
}

func newExperiment() resource.Resource {
	return &experimentResource{suffix: "app_store_version_experiment", kind: experiments, parentKey: "app_id", parentType: "apps", relationship: "app"}
}
func newTreatment() resource.Resource {
	return &experimentResource{suffix: "app_store_version_experiment_treatment", kind: treatments, parentKey: "experiment_id", parentType: experiments, relationship: "appStoreVersionExperimentV2"}
}
func newTreatmentLocale() resource.Resource {
	return &experimentResource{suffix: "app_store_version_experiment_treatment_localization", kind: treatmentLocales, parentKey: "treatment_id", parentType: treatments, relationship: "appStoreVersionExperimentTreatment"}
}
func (r *experimentResource) endpoint() string {
	if r.kind == experiments {
		return "/v2/" + experiments
	}
	return "/v1/" + r.kind
}
func (r *experimentResource) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_" + r.suffix
}
func (r *experimentResource) Configure(_ context.Context, q resource.ConfigureRequest, s *resource.ConfigureResponse) {
	if q.ProviderData == nil {
		return
	}
	var ok bool
	r.client, ok = q.ProviderData.(*apiClient)
	if !ok {
		s.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *apiClient, got %T", q.ProviderData))
	}
}
func (r *experimentResource) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	required := func(desc string) schema.StringAttribute {
		return schema.StringAttribute{Required: true, MarkdownDescription: desc, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	a := map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true, MarkdownDescription: "App Store Connect identifier."}, r.parentKey: required("Parent " + r.parentType + " identifier.")}
	if r.kind == treatmentLocales {
		a["locale"] = required("Localization code, for example en-US.")
	} else {
		a["name"] = required("Internal name.")
	}
	switch r.kind {
	case experiments:
		a["platform"] = required("App Store platform, for example IOS.")
		a["traffic_proportion"] = schema.Int64Attribute{Required: true, MarkdownDescription: "Percentage of traffic allocated to treatments.", Validators: []validator.Int64{int64validator.Between(1, 100)}, PlanModifiers: []planmodifier.Int64{int64planmodifier.RequiresReplace()}}
		a["state"] = schema.StringAttribute{Computed: true, MarkdownDescription: "Current experiment state."}
	case treatments:
		a["app_icon_name"] = schema.StringAttribute{Optional: true, MarkdownDescription: "Name of an alternate icon included in the app binary.", PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	s.Schema = schema.Schema{MarkdownDescription: "Manages " + r.kind + " for product page optimization. Creation does not submit or start a test. Configuration changes require replacement. Protect experiments with prevent_destroy.", Attributes: a}
}

type experimentRecord struct {
	ID         string
	Attributes struct {
		Name, Platform, Locale, State string
		AppIconName                   *string
		TrafficProportion             int64
	}
}

func experimentRef(kind, id string) map[string]any {
	return map[string]any{"data": map[string]string{"type": kind, "id": id}}
}
func (r *experimentResource) payload(parent string, attrs map[string]any) map[string]any {
	return map[string]any{"data": map[string]any{"type": r.kind, "attributes": attrs, "relationships": map[string]any{r.relationship: experimentRef(r.parentType, parent)}}}
}
func (r *experimentResource) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	field := func(k string) types.String {
		var v types.String
		s.Diagnostics.Append(q.Plan.GetAttribute(ctx, path.Root(k), &v)...)
		return v
	}
	parent := field(r.parentKey).ValueString()
	attrs := map[string]any{}
	if r.kind == treatmentLocales {
		attrs["locale"] = field("locale").ValueString()
	} else {
		attrs["name"] = field("name").ValueString()
	}
	switch r.kind {
	case experiments:
		var pct types.Int64
		s.Diagnostics.Append(q.Plan.GetAttribute(ctx, path.Root("traffic_proportion"), &pct)...)
		attrs["trafficProportion"] = pct.ValueInt64()
		attrs["platform"] = field("platform").ValueString()
	case treatments:
		if icon := field("app_icon_name"); !icon.IsNull() {
			attrs["appIconName"] = icon.ValueString()
		}
	}
	if s.Diagnostics.HasError() {
		return
	}
	var out struct{ Data experimentRecord }
	if err := r.client.post(ctx, r.endpoint(), r.payload(parent, attrs), &out); err != nil {
		s.Diagnostics.AddError("Creating "+r.kind, err.Error())
		return
	}
	if out.Data.ID == "" {
		s.Diagnostics.AddError("Missing identifier", r.kind)
		return
	}
	s.State.Raw = q.Plan.Raw
	s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root("id"), out.Data.ID)...)
	if r.kind == experiments {
		s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root("state"), out.Data.Attributes.State)...)
	}
}
func (r *experimentResource) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var id string
	s.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if s.Diagnostics.HasError() {
		return
	}
	var out struct{ Data experimentRecord }
	err := r.client.get(ctx, r.endpoint()+"/"+url.PathEscape(id), nil, &out)
	if isNotFound(err) {
		s.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		s.Diagnostics.AddError("Reading "+r.kind, err.Error())
		return
	}
	set := func(k string, v any) { s.Diagnostics.Append(s.State.SetAttribute(ctx, path.Root(k), v)...) }
	a := out.Data.Attributes
	if r.kind == treatmentLocales {
		set("locale", a.Locale)
		return
	}
	set("name", a.Name)
	if r.kind == treatments {
		set("app_icon_name", types.StringPointerValue(a.AppIconName))
		return
	}
	set("platform", a.Platform)
	set("traffic_proportion", a.TrafficProportion)
	set("state", a.State)
}
func (*experimentResource) Update(_ context.Context, _ resource.UpdateRequest, s *resource.UpdateResponse) {
	s.Diagnostics.AddError("Unexpected update", "All experiment inputs require replacement.")
}
func (r *experimentResource) Delete(ctx context.Context, q resource.DeleteRequest, s *resource.DeleteResponse) {
	var id string
	s.Diagnostics.Append(q.State.GetAttribute(ctx, path.Root("id"), &id)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.client.delete(ctx, r.endpoint()+"/"+url.PathEscape(id), nil); err != nil && !isNotFound(err) {
		s.Diagnostics.AddError("Deleting "+r.kind, err.Error())
	}
}
