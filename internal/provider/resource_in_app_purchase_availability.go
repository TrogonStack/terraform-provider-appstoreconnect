package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &inAppPurchaseAvailabilityResourceImpl{}
	_ resource.ResourceWithImportState = &inAppPurchaseAvailabilityResourceImpl{}
)

func newInAppPurchaseAvailability() resource.Resource {
	return &inAppPurchaseAvailabilityResourceImpl{}
}

type inAppPurchaseAvailabilityResourceImpl struct {
	client *apiClient
}

type inAppPurchaseAvailabilityResourceModel struct {
	Id                        types.String `tfsdk:"id"`
	InAppPurchaseId           types.String `tfsdk:"in_app_purchase_id"`
	AvailableInNewTerritories types.Bool   `tfsdk:"available_in_new_territories"`
	AvailableTerritories      types.Set    `tfsdk:"available_territories"`
}

func (r *inAppPurchaseAvailabilityResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_in_app_purchase_availability"
}

func (r *inAppPurchaseAvailabilityResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages in which territories an in-app purchase is sold, using the App Store Connect in-app purchase availabilities API.

Every apply sends the whole availability: whether the in-app purchase becomes available in territories App Store Connect adds later, and the list of territories it is available in. App Store Connect replaces the availability with the one sent, so both attributes are updated in place. The ` + "`appstoreconnect_territories`" + ` data source lists every territory, for an in-app purchase sold everywhere.

If the in-app purchase already has an availability, creating the resource fails with a message that points to ` + "`terraform import`" + `, rather than silently replacing an availability Terraform did not set.

App Store Connect has no operation to delete an in-app purchase availability. Destroying the resource only removes it from Terraform state: the in-app purchase stays available in the same territories. Empty ` + "`available_territories`" + ` before destroying to take it off sale.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the availability, as assigned by App Store Connect.",
			},
			"in_app_purchase_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The App Store Connect ID of the in-app purchase. Changing it replaces the resource, which leaves the old in-app purchase's availability untouched.",
			},
			"available_in_new_territories": schema.BoolAttribute{
				Required:            true,
				MarkdownDescription: "Whether the in-app purchase becomes available in territories App Store Connect adds in the future.",
			},
			"available_territories": schema.SetAttribute{
				Required:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.RegexMatches(territoryIDPattern, "must be a territory ID of three uppercase letters, such as USA, CAN or GBR")),
				},
				MarkdownDescription: "The IDs of the territories the in-app purchase is available in, such as `USA`, `CAN` or `GBR`. The set is authoritative: a territory not in it is made unavailable, and a territory changed outside Terraform shows up as a diff. An empty set takes the in-app purchase off sale everywhere.",
			},
		},
	}
}

func (r *inAppPurchaseAvailabilityResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (m inAppPurchaseAvailabilityResourceModel) plannedTerritories() ([]string, error) {
	ids := []string{}
	for _, element := range m.AvailableTerritories.Elements() {
		s, ok := element.(types.String)
		if !ok || s.IsNull() || s.IsUnknown() {
			return nil, fmt.Errorf("available_territories must be known before the availability can be applied")
		}
		ids = append(ids, s.ValueString())
	}
	slices.Sort(ids)
	return ids, nil
}

// refresh reads the availability into the model.
func (r *inAppPurchaseAvailabilityResourceImpl) refresh(ctx context.Context, id string, model *inAppPurchaseAvailabilityResourceModel) error {
	availability, err := r.client.getInAppPurchaseAvailability(ctx, id)
	if err != nil {
		return err
	}
	territories, err := r.client.listInAppPurchaseAvailableTerritories(ctx, availability.ID)
	if err != nil {
		return fmt.Errorf("reading the available territories: %w", err)
	}
	model.Id = types.StringValue(availability.ID)
	model.AvailableInNewTerritories = types.BoolValue(availability.Attributes.AvailableInNewTerritories)
	model.AvailableTerritories = territorySet(territories)
	return nil
}

// apply sends the planned availability and reads back what App Store Connect
// stored.
func (r *inAppPurchaseAvailabilityResourceImpl) apply(ctx context.Context, plan *inAppPurchaseAvailabilityResourceModel) (string, error) {
	planned, err := plan.plannedTerritories()
	if err != nil {
		return "", err
	}
	purchaseID := plan.InAppPurchaseId.ValueString()
	newTerritories := plan.AvailableInNewTerritories
	availability, err := r.client.createInAppPurchaseAvailability(ctx, purchaseID, newTerritories.ValueBool(), planned)
	if err != nil {
		if !createOutcomeUnknown(err) {
			return "", err
		}
		// The client never retries a POST: look at what was stored instead.
		existing, lookupErr := r.client.getInAppPurchaseAvailabilityFor(ctx, purchaseID)
		if lookupErr != nil || existing == nil {
			return "", err
		}
		availability = existing
	}
	if err := r.refresh(ctx, availability.ID, plan); err != nil {
		return availability.ID, err
	}
	if !plan.AvailableInNewTerritories.Equal(newTerritories) {
		return availability.ID, fmt.Errorf("the requested available_in_new_territories setting was not stored")
	}
	stored, _ := plan.plannedTerritories()
	if !slices.Equal(stored, planned) {
		return availability.ID, fmt.Errorf("the availability was not stored as sent: App Store Connect lists the territories %v instead of %v", stored, planned)
	}
	return availability.ID, nil
}

func (r *inAppPurchaseAvailabilityResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inAppPurchaseAvailabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	purchaseID := plan.InAppPurchaseId.ValueString()
	existing, err := r.client.getInAppPurchaseAvailabilityFor(ctx, purchaseID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the availability of in-app purchase %s: %s", purchaseID, err))
		return
	}
	if existing != nil {
		resp.Diagnostics.AddAttributeError(path.Root("in_app_purchase_id"), "In-App Purchase Availability Already Exists",
			fmt.Sprintf("In-app purchase %s already has an availability (%s). To manage it with Terraform, import it instead: terraform import <address> %s", purchaseID, existing.ID, purchaseID))
		return
	}

	id, err := r.apply(ctx, &plan)
	if id != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("in_app_purchase_id"), purchaseID)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the availability of in-app purchase %s: %s", purchaseID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *inAppPurchaseAvailabilityResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inAppPurchaseAvailabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.refresh(ctx, state.Id.ValueString(), &state); err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read in-app purchase availability: %s", err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *inAppPurchaseAvailabilityResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan inAppPurchaseAvailabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the availability of in-app purchase %s: %s", plan.InAppPurchaseId.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the availability: App Store Connect has no delete
// operation, and making every territory unavailable would take the in-app
// purchase off sale.
func (r *inAppPurchaseAvailabilityResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the in-app purchase.
func (r *inAppPurchaseAvailabilityResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the in-app purchase")
		return
	}
	availability, err := r.client.getInAppPurchaseAvailabilityFor(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the availability of in-app purchase %s: %s", req.ID, err))
		return
	}
	if availability == nil {
		resp.Diagnostics.AddError("In-App Purchase Availability Not Found", fmt.Sprintf("In-app purchase %s has no availability: App Store Connect has either no such in-app purchase or no availability set up for it yet.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), availability.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("in_app_purchase_id"), req.ID)...)
}
