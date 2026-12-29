package provider

import (
	"context"
	"fmt"
	"regexp"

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
	_ resource.Resource                = &inAppPurchasePriceScheduleResourceImpl{}
	_ resource.ResourceWithImportState = &inAppPurchasePriceScheduleResourceImpl{}
)

func newInAppPurchasePriceSchedule() resource.Resource {
	return &inAppPurchasePriceScheduleResourceImpl{}
}

type inAppPurchasePriceScheduleResourceImpl struct {
	client *apiClient
}

type inAppPurchasePriceScheduleResourceModel struct {
	Id              types.String `tfsdk:"id"`
	InAppPurchaseId types.String `tfsdk:"in_app_purchase_id"`
	BaseTerritory   types.String `tfsdk:"base_territory"`
	CustomerPrice   types.String `tfsdk:"customer_price"`
	PricePointId    types.String `tfsdk:"price_point_id"`
}

var customerPricePattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

func (r *inAppPurchasePriceScheduleResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_in_app_purchase_price_schedule"
}

func (r *inAppPurchasePriceScheduleResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the price of an in-app purchase: its base territory and the price customers pay there, using the App Store Connect in-app purchase price schedules API.

The provider finds the in-app purchase's price point in the base territory whose customer price equals ` + "`customer_price`" + ` and sends a price schedule with that one manual price, starting at once. App Store Connect sets the prices of the other territories from it by its own equalization. A price that is not one of the price points of the territory fails the apply.

App Store Connect replaces the entire schedule on update. The provider reads the current base price and refuses to replace a schedule with other active manual prices or scheduled changes. Review those prices in App Store Connect before updating.

If the in-app purchase already has a price schedule, creating the resource fails with a message that points to ` + "`terraform import`" + `, rather than silently replacing a price Terraform did not set.

App Store Connect has no operation to delete a price schedule. Destroying the resource only removes it from Terraform state: the in-app purchase keeps its price.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the price schedule, as assigned by App Store Connect.",
			},
			"in_app_purchase_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The App Store Connect ID of the in-app purchase. Changing it replaces the resource, which leaves the old in-app purchase's price untouched.",
			},
			"base_territory": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(territoryIDPattern, "must be a territory ID of three uppercase letters, such as USA, CAN or GBR"),
				},
				MarkdownDescription: "The ID of the territory whose price the others are equalized from, such as `USA`.",
			},
			"customer_price": schema.StringAttribute{
				Required: true,
				Validators: []validator.String{
					stringvalidator.RegexMatches(customerPricePattern, "must be a decimal number such as 7.99"),
				},
				MarkdownDescription: "The price customers pay in the base territory, in its currency, as a decimal number such as `7.99`. It is compared with App Store Connect's value as a number, so `8` and `8.00` both match a price of 8.",
			},
			"price_point_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the price point of the base territory's price. Read only.",
			},
		},
	}
}

func (r *inAppPurchasePriceScheduleResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// apply sends the planned price schedule and reads back what App Store
// Connect stored.
func (r *inAppPurchasePriceScheduleResourceImpl) apply(ctx context.Context, plan *inAppPurchasePriceScheduleResourceModel) (string, error) {
	purchaseID := plan.InAppPurchaseId.ValueString()
	territory := plan.BaseTerritory.ValueString()
	point, err := r.client.findInAppPurchasePricePoint(ctx, purchaseID, territory, plan.CustomerPrice.ValueString())
	if err != nil {
		return "", fmt.Errorf("listing the price points of in-app purchase %s in %s: %w", purchaseID, territory, err)
	}
	if point == nil {
		return "", fmt.Errorf("in-app purchase %s has no price point in %s with the customer price %s", purchaseID, territory, plan.CustomerPrice.ValueString())
	}
	schedule, err := r.client.createInAppPurchasePriceSchedule(ctx, purchaseID, territory, point.ID)
	if err != nil {
		if !createOutcomeUnknown(err) {
			return "", err
		}
		// Sending the same schedule again would be harmless, but the
		// client never retries a POST: look at what was stored instead.
		existing, lookupErr := r.client.getInAppPurchasePriceScheduleFor(ctx, purchaseID)
		if lookupErr != nil || existing == nil {
			return "", err
		}
		schedule = existing
	}
	if err := r.refresh(ctx, schedule.ID, plan); err != nil {
		return schedule.ID, err
	}
	if plan.PricePointId.ValueString() != point.ID || plan.BaseTerritory.ValueString() != territory {
		return schedule.ID, fmt.Errorf("the price was not stored as sent: the price schedule has %s at price point %s instead of %s in %s", plan.BaseTerritory.ValueString(), plan.PricePointId.ValueString(), point.ID, territory)
	}
	return schedule.ID, nil
}

// refresh reads the price schedule into the model: its base territory and the
// manual price in effect there today. A customer price that is the same
// number as the one in the model keeps the model's spelling.
func (r *inAppPurchasePriceScheduleResourceImpl) refresh(ctx context.Context, scheduleID string, model *inAppPurchasePriceScheduleResourceModel) error {
	schedule, err := r.client.getInAppPurchasePriceSchedule(ctx, scheduleID)
	if err != nil {
		return err
	}
	model.Id = types.StringValue(schedule.ID)
	territory := ""
	if base := schedule.Relationships.BaseTerritory.Data; base != nil {
		territory = base.ID
	}
	model.BaseTerritory = stringOrNull(territory)
	prices, err := r.client.listInAppPurchaseManualPrices(ctx, scheduleID)
	if err != nil {
		return fmt.Errorf("reading the manual prices: %w", err)
	}
	current := currentManualPrice(prices, territory, today())
	if current == nil {
		model.CustomerPrice = types.StringNull()
		model.PricePointId = types.StringNull()
		return nil
	}
	if model.CustomerPrice.IsNull() || model.CustomerPrice.IsUnknown() || !samePrice(model.CustomerPrice.ValueString(), current.customerPrice) {
		model.CustomerPrice = types.StringValue(current.customerPrice)
	}
	model.PricePointId = types.StringValue(current.pricePointID)
	return nil
}

func (r *inAppPurchasePriceScheduleResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inAppPurchasePriceScheduleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	purchaseID := plan.InAppPurchaseId.ValueString()
	existing, err := r.client.getInAppPurchasePriceScheduleFor(ctx, purchaseID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the price schedule of in-app purchase %s: %s", purchaseID, err))
		return
	}
	if existing != nil {
		resp.Diagnostics.AddAttributeError(path.Root("in_app_purchase_id"), "In-App Purchase Price Schedule Already Exists",
			fmt.Sprintf("In-app purchase %s already has a price schedule (%s). To manage it with Terraform, import it instead: terraform import <address> %s", purchaseID, existing.ID, purchaseID))
		return
	}

	id, err := r.apply(ctx, &plan)
	if id != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("in_app_purchase_id"), purchaseID)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the price of in-app purchase %s: %s", purchaseID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *inAppPurchasePriceScheduleResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inAppPurchasePriceScheduleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.refresh(ctx, state.Id.ValueString(), &state); err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read in-app purchase price schedule: %s", err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *inAppPurchasePriceScheduleResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state inAppPurchasePriceScheduleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	prices, err := r.client.listInAppPurchaseManualPrices(ctx, state.Id.ValueString())
	if err != nil {
		resp.Diagnostics.AddError("Unable to check manual prices", err.Error())
		return
	}
	if !canReplaceManualPrice(prices, state.BaseTerritory.ValueString(), state.PricePointId.ValueString(), today()) {
		resp.Diagnostics.AddError("Unsafe price schedule update", "The schedule contains other manual prices, scheduled changes, or a different base price. Review it in App Store Connect and run a fresh plan before replacing it.")
		return
	}
	if _, err := r.apply(ctx, &plan); err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the price of in-app purchase %s: %s", plan.InAppPurchaseId.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the price schedule: App Store Connect has no delete
// operation for it.
func (r *inAppPurchasePriceScheduleResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the in-app purchase.
func (r *inAppPurchasePriceScheduleResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the in-app purchase")
		return
	}
	schedule, err := r.client.getInAppPurchasePriceScheduleFor(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the price schedule of in-app purchase %s: %s", req.ID, err))
		return
	}
	if schedule == nil {
		resp.Diagnostics.AddError("In-App Purchase Price Schedule Not Found", fmt.Sprintf("In-app purchase %s has no price schedule: App Store Connect has either no such in-app purchase or no price set up for it yet.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), schedule.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("in_app_purchase_id"), req.ID)...)
}
