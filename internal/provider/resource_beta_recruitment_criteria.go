package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &betaRecruitmentCriteriaResourceImpl{}
	_ resource.ResourceWithImportState = &betaRecruitmentCriteriaResourceImpl{}
)

func newBetaRecruitmentCriteria() resource.Resource { return &betaRecruitmentCriteriaResourceImpl{} }

type betaRecruitmentCriteriaResourceImpl struct {
	client *apiClient
}

type betaRecruitmentCriteriaResourceModel struct {
	Id                     types.String `tfsdk:"id"`
	BetaGroupId            types.String `tfsdk:"beta_group_id"`
	DeviceFamilyOsVersions types.Set    `tfsdk:"device_family_os_versions"`
	LastModifiedDate       types.String `tfsdk:"last_modified_date"`
}

type deviceFamilyOsVersionModel struct {
	DeviceFamily       types.String `tfsdk:"device_family"`
	MinimumOsInclusive types.String `tfsdk:"minimum_os_inclusive"`
	MaximumOsInclusive types.String `tfsdk:"maximum_os_inclusive"`
}

var deviceFamilyOsVersionType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"device_family":        types.StringType,
	"minimum_os_inclusive": types.StringType,
	"maximum_os_inclusive": types.StringType,
}}

func (r *betaRecruitmentCriteriaResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_beta_recruitment_criteria"
}

func (r *betaRecruitmentCriteriaResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the device and operating system filters of a beta group's public link, so only testers whose devices match can join through it.

A beta group has at most one set of recruitment criteria. Creating this resource when the group already has one fails: adopt the existing criteria with ` + "`terraform import <address> <beta group ID>`" + ` and declare it. Destroying this resource deletes the criteria, which removes every filter from the group.

Creating the criteria is never retried, because App Store Connect can fail after it has already stored them. When a create fails with a server or network error, the provider reads the group's criteria and, if they exist, brings them to the configuration.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"beta_group_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          nonEmpty,
				MarkdownDescription: "The ID of the beta group the filters apply to. A change replaces the resource. Importing accepts the same value.",
			},
			"device_family_os_versions": schema.SetNestedAttribute{
				Required: true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"device_family": schema.StringAttribute{
							Required:            true,
							Validators:          []validator.String{stringvalidator.OneOf(deviceFamilies...)},
							MarkdownDescription: "The device family the filter applies to. One of: `" + strings.Join(deviceFamilies, "`, `") + "`.",
						},
						"minimum_os_inclusive": schema.StringAttribute{
							Optional:            true,
							Validators:          nonEmpty,
							MarkdownDescription: "The lowest operating system version that may join, inclusive, for example `17.0`. Left unset, there is no lower bound.",
						},
						"maximum_os_inclusive": schema.StringAttribute{
							Optional:            true,
							Validators:          nonEmpty,
							MarkdownDescription: "The highest operating system version that may join, inclusive, for example `18.9`. Left unset, there is no upper bound.",
						},
					},
				},
				MarkdownDescription: "The filters, the complete list. The OpenAPI specification does not say how filters for several device families combine, nor whether a family may appear more than once, nor whether an empty list is accepted, so the provider applies none of those rules itself and reports what App Store Connect says.",
			},
			"last_modified_date": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "When the criteria were last modified, as the timestamp App Store Connect returns, unchanged.",
			},
		},
	}
}

func (r *betaRecruitmentCriteriaResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	client, ok := req.ProviderData.(*apiClient)
	if !ok {
		resp.Diagnostics.AddError("Unexpected Resource Configure Type", fmt.Sprintf("Expected *apiClient, got: %T", req.ProviderData))
		return
	}
	r.client = client
}

func optionalFilterString(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func plannedFilters(ctx context.Context, set types.Set) ([]deviceFamilyOsVersionFilter, diag.Diagnostics) {
	var models []deviceFamilyOsVersionModel
	diags := set.ElementsAs(ctx, &models, false)
	filters := make([]deviceFamilyOsVersionFilter, 0, len(models))
	for _, m := range models {
		filters = append(filters, deviceFamilyOsVersionFilter{
			DeviceFamily:       m.DeviceFamily.ValueString(),
			MinimumOsInclusive: optionalFilterString(m.MinimumOsInclusive),
			MaximumOsInclusive: optionalFilterString(m.MaximumOsInclusive),
		})
	}
	return filters, diags
}

func filtersSet(ctx context.Context, filters []deviceFamilyOsVersionFilter) (types.Set, diag.Diagnostics) {
	models := make([]deviceFamilyOsVersionModel, 0, len(filters))
	for _, f := range filters {
		m := deviceFamilyOsVersionModel{DeviceFamily: types.StringValue(f.DeviceFamily), MinimumOsInclusive: types.StringNull(), MaximumOsInclusive: types.StringNull()}
		if f.MinimumOsInclusive != nil && *f.MinimumOsInclusive != "" {
			m.MinimumOsInclusive = types.StringValue(*f.MinimumOsInclusive)
		}
		if f.MaximumOsInclusive != nil && *f.MaximumOsInclusive != "" {
			m.MaximumOsInclusive = types.StringValue(*f.MaximumOsInclusive)
		}
		models = append(models, m)
	}
	return types.SetValueFrom(ctx, deviceFamilyOsVersionType, models)
}

func (r *betaRecruitmentCriteriaResourceImpl) apply(ctx context.Context, model *betaRecruitmentCriteriaResourceModel, criteria *betaRecruitmentCriteriaResource) diag.Diagnostics {
	filters, diags := filtersSet(ctx, criteria.Attributes.DeviceFamilyOsVersionFilters)
	model.Id = types.StringValue(criteria.ID)
	model.DeviceFamilyOsVersions = filters
	model.LastModifiedDate = stringOrNull(criteria.Attributes.LastModifiedDate)
	return diags
}

func (r *betaRecruitmentCriteriaResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan betaRecruitmentCriteriaResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	filters, diags := plannedFilters(ctx, plan.DeviceFamilyOsVersions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	groupID := plan.BetaGroupId.ValueString()
	created, err := r.client.createBetaRecruitmentCriteria(ctx, groupID, filters)
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.getBetaGroupRecruitmentCriteria(ctx, groupID); lookupErr == nil && adopted != nil {
			if !sameFilters(adopted.Attributes.DeviceFamilyOsVersionFilters, filters) {
				// Keep the located criteria recoverable should the update fail.
				resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(adopted.ID))...)
				resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("beta_group_id"), plan.BetaGroupId)...)
				if resp.Diagnostics.HasError() {
					return
				}
			}
			created, err = r.adopt(ctx, adopted, filters)
		}
	}
	if err != nil {
		appendBetaRecruitmentCriteriaError(&resp.Diagnostics, "Unable to create beta recruitment criteria", err, groupID)
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &plan, created)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// adopt returns criteria a failed create left behind, updated to the filters
// when they differ.
func (r *betaRecruitmentCriteriaResourceImpl) adopt(ctx context.Context, adopted *betaRecruitmentCriteriaResource, filters []deviceFamilyOsVersionFilter) (*betaRecruitmentCriteriaResource, error) {
	if sameFilters(adopted.Attributes.DeviceFamilyOsVersionFilters, filters) {
		return adopted, nil
	}
	return r.client.updateBetaRecruitmentCriteria(ctx, adopted.ID, filters)
}

func sameFilters(a, b []deviceFamilyOsVersionFilter) bool {
	norm := func(filters []deviceFamilyOsVersionFilter) map[string]int {
		counts := map[string]int{}
		for _, f := range filters {
			key := f.DeviceFamily + "\x00"
			if f.MinimumOsInclusive != nil {
				key += *f.MinimumOsInclusive
			}
			key += "\x00"
			if f.MaximumOsInclusive != nil {
				key += *f.MaximumOsInclusive
			}
			counts[key]++
		}
		return counts
	}
	x, y := norm(a), norm(b)
	if len(x) != len(y) {
		return false
	}
	for k, v := range x {
		if y[k] != v {
			return false
		}
	}
	return true
}

func (r *betaRecruitmentCriteriaResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state betaRecruitmentCriteriaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	criteria, err := r.client.getBetaGroupRecruitmentCriteria(ctx, state.BetaGroupId.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read beta recruitment criteria: %s", err))
		return
	}
	if criteria == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &state, criteria)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *betaRecruitmentCriteriaResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan betaRecruitmentCriteriaResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	filters, diags := plannedFilters(ctx, plan.DeviceFamilyOsVersions)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	updated, err := r.client.updateBetaRecruitmentCriteria(ctx, plan.Id.ValueString(), filters)
	if err != nil {
		appendBetaRecruitmentCriteriaError(&resp.Diagnostics, "Unable to update beta recruitment criteria", err, plan.BetaGroupId.ValueString())
		return
	}
	resp.Diagnostics.Append(r.apply(ctx, &plan, updated)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *betaRecruitmentCriteriaResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state betaRecruitmentCriteriaResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteBetaRecruitmentCriteria(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete beta recruitment criteria: %s", err))
	}
}

func (r *betaRecruitmentCriteriaResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected a beta group ID, got an empty string")
		return
	}
	criteria, err := r.client.getBetaGroupRecruitmentCriteria(ctx, req.ID)
	if err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the recruitment criteria of beta group %q: %s", req.ID, err))
		return
	}
	if criteria == nil {
		resp.Diagnostics.AddError("Beta Recruitment Criteria Not Found", fmt.Sprintf("Beta group %q does not exist or has no recruitment criteria.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), criteria.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("beta_group_id"), req.ID)...)
}

func appendBetaRecruitmentCriteriaError(diags *diag.Diagnostics, summary string, err error, groupID string) {
	if hasStatus(err, http.StatusConflict) {
		diags.AddError("Beta Recruitment Criteria Rejected", fmt.Sprintf("%s: %s\n\nThe beta group may already have recruitment criteria, which App Store Connect allows only once. To manage them with Terraform, import them instead: terraform import <address> %s", summary, err, groupID))
		return
	}
	diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
}
