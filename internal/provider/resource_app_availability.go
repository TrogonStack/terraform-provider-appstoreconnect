package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &appAvailabilityResourceImpl{}
	_ resource.ResourceWithImportState = &appAvailabilityResourceImpl{}
	_ resource.ResourceWithModifyPlan  = &appAvailabilityResourceImpl{}
)

func newAppAvailability() resource.Resource { return &appAvailabilityResourceImpl{} }

type appAvailabilityResourceImpl struct {
	client *apiClient
}

type appAvailabilityResourceModel struct {
	Id                        types.String `tfsdk:"id"`
	AppId                     types.String `tfsdk:"app_id"`
	AvailableInNewTerritories types.Bool   `tfsdk:"available_in_new_territories"`
	Territories               types.Set    `tfsdk:"territories"`
}

var territoryIDPattern = regexp.MustCompile(`^[A-Z]{3}$`)

func (r *appAvailabilityResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_availability"
}

func (r *appAvailabilityResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages in which territories an app is available on the App Store, using the App Store Connect app availability (v2) API.

An app's availability is created once. Creating the resource sends a single request that carries a territory availability for every territory App Store Connect knows, marked available for the territories in ` + "`territories`" + ` and unavailable for the rest. If the app already has an availability, creating fails with a message that points to ` + "`terraform import`" + `, rather than silently taking over an object Terraform did not create. Later changes to ` + "`territories`" + ` update the territory availabilities one by one, each set to available or unavailable. A territory that App Store Connect refuses to make available, for instance because the app lacks a rating or a tax ID the territory requires, makes the apply fail.

` + "`available_in_new_territories`" + ` can only be given when the availability is created: App Store Connect has no operation to update it, so changing it is rejected at plan time. Pre-orders and release dates are not managed.

App Store Connect has no operation to delete an app availability. Destroying the resource only removes it from Terraform state: the app stays available in the same territories. Marking every territory unavailable on destroy would take the app off sale, so the provider never does it. Remove territories from ` + "`territories`" + ` before destroying to take the app off sale in them.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the app availability, as assigned by App Store Connect.",
			},
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				MarkdownDescription: "The App Store Connect ID of the app. Changing it replaces the resource, which leaves the old app's availability untouched.",
			},
			"available_in_new_territories": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "Whether the app becomes available in territories App Store Connect adds in the future. Cannot be changed after the availability is created.",
			},
			"territories": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(territoryIDPattern, "must be a territory ID of three uppercase letters, such as USA, CAN or GBR")),
				},
				MarkdownDescription: "The IDs of the territories the app is available in, such as `USA`, `CAN` or `GBR`. The set is authoritative: a territory not in it is made unavailable, and a territory changed outside Terraform shows up as a diff. An empty set makes the app unavailable everywhere.",
			},
		},
	}
}

func (r *appAvailabilityResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// ModifyPlan rejects a change to available_in_new_territories of an existing
// availability, which the API cannot update, before anything is applied.
func (r *appAvailabilityResourceImpl) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var plan, state appAvailabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if plan.AppId.IsUnknown() || !plan.AppId.Equal(state.AppId) {
		return
	}
	if plan.AvailableInNewTerritories.IsUnknown() || plan.AvailableInNewTerritories.Equal(state.AvailableInNewTerritories) {
		return
	}
	resp.Diagnostics.AddAttributeError(path.Root("available_in_new_territories"), "Cannot Change Availability In New Territories",
		"App Store Connect can only set available_in_new_territories when the app availability is created and has no operation to update it. Set it back to its current value.")
}

func territorySet(ids []string) types.Set {
	elements := make([]attr.Value, 0, len(ids))
	for _, id := range slices.Sorted(slices.Values(ids)) {
		elements = append(elements, types.StringValue(id))
	}
	return types.SetValueMust(types.StringType, elements)
}

func (m appAvailabilityResourceModel) plannedTerritories() (map[string]bool, error) {
	var ids []string
	for _, element := range m.Territories.Elements() {
		s, ok := element.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, fmt.Errorf("territories must be known before the availability can be applied")
		}
		ids = append(ids, s.ValueString())
	}
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// currentTerritories reads the territory availabilities of an availability and
// returns them by territory ID.
func (r *appAvailabilityResourceImpl) currentTerritories(ctx context.Context, availabilityID string) (map[string]territoryAvailabilityResource, error) {
	items, err := r.client.listTerritoryAvailabilities(ctx, availabilityID)
	if err != nil {
		return nil, err
	}
	byTerritory := map[string]territoryAvailabilityResource{}
	for _, item := range items {
		if territory := item.Relationships.Territory.Data; territory != nil {
			byTerritory[territory.ID] = item
		}
	}
	return byTerritory, nil
}

func availableTerritoryIDs(byTerritory map[string]territoryAvailabilityResource) []string {
	ids := []string{}
	for id, item := range byTerritory {
		if item.Attributes.Available {
			ids = append(ids, id)
		}
	}
	return ids
}

// converge sets the territory availabilities of an availability to the
// planned set and returns the territories that are available afterwards.
func (r *appAvailabilityResourceImpl) converge(ctx context.Context, availabilityID string, planned map[string]bool) ([]string, error) {
	current, err := r.currentTerritories(ctx, availabilityID)
	if err != nil {
		return nil, fmt.Errorf("reading the territory availabilities: %w", err)
	}
	var unknown []string
	for id := range planned {
		if _, ok := current[id]; !ok {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return nil, fmt.Errorf("the API lists no territory availability for %s; check the territory IDs", strings.Join(unknown, ", "))
	}
	changed := false
	for _, id := range slices.Sorted(mapKeys(current)) {
		item := current[id]
		if item.Attributes.Available == planned[id] {
			continue
		}
		if err := r.client.setTerritoryAvailable(ctx, item.ID, planned[id]); err != nil {
			return nil, fmt.Errorf("setting territory %s to available=%t: %w", id, planned[id], err)
		}
		changed = true
	}
	if changed {
		if current, err = r.currentTerritories(ctx, availabilityID); err != nil {
			return nil, fmt.Errorf("reading the territory availabilities after updating them: %w", err)
		}
	}
	return availableTerritoryIDs(current), nil
}

func mapKeys[V any](m map[string]V) func(yield func(string) bool) {
	return func(yield func(string) bool) {
		for k := range m {
			if !yield(k) {
				return
			}
		}
	}
}

func (r *appAvailabilityResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appAvailabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, err := plan.plannedTerritories()
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("territories"), "Unknown Territories", err.Error())
		return
	}

	appID := plan.AppId.ValueString()
	existing, err := r.client.getAppAvailabilityForApp(ctx, appID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the availability of app %s: %s", appID, err))
		return
	}
	if existing != nil {
		resp.Diagnostics.AddAttributeError(path.Root("app_id"), "App Availability Already Exists",
			fmt.Sprintf("App %s already has an app availability (%s), and App Store Connect creates one only once. To manage it with Terraform, import it instead: terraform import <address> %s", appID, existing.ID, appID))
		return
	}

	all, err := r.client.listTerritoryIDs(ctx)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to list the territories: %s", err))
		return
	}
	var missing []string
	for id := range planned {
		if !slices.Contains(all, id) {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		slices.Sort(missing)
		resp.Diagnostics.AddAttributeError(path.Root("territories"), "Unknown Territories",
			fmt.Sprintf("App Store Connect has no territory %s.", strings.Join(missing, ", ")))
		return
	}

	created, err := r.client.createAppAvailability(ctx, appID, plan.AvailableInNewTerritories.ValueBool(), all, planned)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to create the availability of app %s: %s", appID, err))
		return
	}
	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	available, err := r.converge(ctx, created.ID, planned)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the territories of the availability %s: %s", created.ID, err))
		return
	}
	plan.AvailableInNewTerritories = types.BoolValue(created.Attributes.AvailableInNewTerritories)
	plan.Territories = territorySet(available)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *appAvailabilityResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appAvailabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	availability, err := r.client.getAppAvailability(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app availability: %s", err))
		return
	}
	current, err := r.currentTerritories(ctx, availability.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the territory availabilities: %s", err))
		return
	}

	state.AvailableInNewTerritories = types.BoolValue(availability.Attributes.AvailableInNewTerritories)
	state.Territories = territorySet(availableTerritoryIDs(current))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appAvailabilityResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan appAvailabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	planned, err := plan.plannedTerritories()
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("territories"), "Unknown Territories", err.Error())
		return
	}

	available, err := r.converge(ctx, plan.Id.ValueString(), planned)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the territories of the availability %s: %s", plan.Id.ValueString(), err))
		return
	}
	plan.Territories = territorySet(available)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the availability: App Store Connect has no delete
// operation, and making every territory unavailable would take the app off sale.
func (r *appAvailabilityResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the app. The availability has no relationship
// to its app in the API, so its own ID cannot be imported.
func (r *appAvailabilityResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the app")
		return
	}
	availability, err := r.client.getAppAvailabilityForApp(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the availability of app %s: %s", req.ID, err))
		return
	}
	if availability == nil {
		resp.Diagnostics.AddError("App Availability Not Found", fmt.Sprintf("App %s has no app availability: App Store Connect has either no such app or no availability set up for it yet.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), availability.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), req.ID)...)
}
