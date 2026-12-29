package provider

import (
	"context"
	"fmt"
	"strings"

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
	_ resource.Resource                = &appPriceScheduleResourceImpl{}
	_ resource.ResourceWithImportState = &appPriceScheduleResourceImpl{}
)

func newAppPriceSchedule() resource.Resource {
	return &appPriceScheduleResourceImpl{}
}

type appPriceScheduleResourceImpl struct {
	client *apiClient
}

type appPriceScheduleResourceModel struct {
	Id            types.String `tfsdk:"id"`
	AppId         types.String `tfsdk:"app_id"`
	BaseTerritory types.String `tfsdk:"base_territory"`
	CustomerPrice types.String `tfsdk:"customer_price"`
	PricePointId  types.String `tfsdk:"price_point_id"`
}

func (r *appPriceScheduleResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_price_schedule"
}

func (r *appPriceScheduleResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the price of an app: its base territory and the price customers pay there, using the App Store Connect app price schedules API. A free app has the customer price ` + "`0`" + `.

The provider finds the app's price point in the base territory whose customer price equals ` + "`customer_price`" + ` and sends a price schedule with that one manual price, starting at once. App Store Connect sets the prices of the other territories from it by its own equalization. A price that is not one of the price points of the territory fails the apply.

App Store Connect replaces the entire schedule on update. The provider reads the current base price and refuses to replace a schedule with other active manual prices or scheduled changes. Review those prices in App Store Connect before updating. Avoid concurrent edits during apply. The final check and the replacement are separate API requests.

If the app already has a price schedule, creating the resource fails with a message that points to ` + "`terraform import`" + `, rather than silently replacing a price Terraform did not set.

App Store Connect has no operation to delete a price schedule. Destroying the resource only removes it from Terraform state: the app keeps its price.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the price schedule, as assigned by App Store Connect.",
			},
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The App Store Connect ID of the app. Changing it replaces the resource, which leaves the old app's price untouched.",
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
					stringvalidator.RegexMatches(customerPricePattern, "must be a decimal number such as 0 or 7.99"),
				},
				MarkdownDescription: "The price customers pay in the base territory, in its currency, as a decimal number such as `0` (free) or `7.99`. It is compared with App Store Connect's value as a number, so `0`, `0.0` and `0.00` all match a free app. An import writes it in its shortest form, such as `0`, `8` or `7.99`.",
			},
			"price_point_id": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The ID of the price point of the base territory's price. Read only.",
			},
		},
	}
}

func (r *appPriceScheduleResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *appPriceScheduleResourceImpl) checkSchedule(ctx context.Context, appID string, state *appPriceScheduleResourceModel) error {
	existing, err := r.client.getAppPriceScheduleFor(ctx, appID)
	if err != nil {
		return fmt.Errorf("reading the price schedule of app %s: %w", appID, err)
	}
	if state == nil {
		if existing != nil {
			return fmt.Errorf("app %s already has a price schedule (%s). To manage it with Terraform, import it instead: terraform import <address> %s", appID, existing.ID, appID)
		}
		return nil
	}
	if existing == nil || existing.ID != state.Id.ValueString() || existing.Relationships.BaseTerritory.Data == nil || existing.Relationships.BaseTerritory.Data.ID != state.BaseTerritory.ValueString() {
		return fmt.Errorf("the price schedule or base territory changed. Review the app in App Store Connect and run a fresh plan")
	}
	prices, err := r.client.listAppManualPrices(ctx, existing.ID)
	if err != nil {
		return fmt.Errorf("checking manual prices: %w", err)
	}
	if !canReplaceManualPrice(prices, state.BaseTerritory.ValueString(), state.PricePointId.ValueString(), today()) {
		return fmt.Errorf("unsafe price schedule update: the schedule contains other manual prices, scheduled changes, or a different base price. Review it in App Store Connect and run a fresh plan before replacing it")
	}
	return nil
}

// apply sends the planned price schedule and reads back what App Store
// Connect stored.
func (r *appPriceScheduleResourceImpl) apply(ctx context.Context, plan, state *appPriceScheduleResourceModel) (string, error) {
	appID := plan.AppId.ValueString()
	territory := plan.BaseTerritory.ValueString()
	point, err := r.client.findAppPricePoint(ctx, appID, territory, plan.CustomerPrice.ValueString())
	if err != nil {
		return "", fmt.Errorf("listing the price points of app %s in %s: %w", appID, territory, err)
	}
	if point == nil {
		return "", fmt.Errorf("app %s has no price point in %s with the customer price %s", appID, territory, plan.CustomerPrice.ValueString())
	}
	if err := r.checkSchedule(ctx, appID, state); err != nil {
		return "", err
	}
	schedule, err := r.client.createAppPriceSchedule(ctx, appID, territory, point.ID)
	confirmedID := ""
	if err == nil {
		confirmedID = schedule.ID
	} else {
		if !createOutcomeUnknown(err) {
			return "", err
		}
		// A concurrent writer may own the schedule returned after a failed POST.
		existing, lookupErr := r.client.getAppPriceScheduleFor(ctx, appID)
		if lookupErr != nil || existing == nil {
			return "", err
		}
		schedule = existing
	}
	verified := *plan
	if err := r.refresh(ctx, schedule.ID, &verified); err != nil {
		return confirmedID, err
	}
	if verified.Id.ValueString() != schedule.ID || verified.PricePointId.ValueString() != point.ID || verified.BaseTerritory.ValueString() != territory {
		return confirmedID, fmt.Errorf("the price was not stored as sent: the price schedule has %s at price point %s instead of %s in %s", verified.BaseTerritory.ValueString(), verified.PricePointId.ValueString(), point.ID, territory)
	}
	*plan = verified
	return schedule.ID, nil
}

// refresh reads the price schedule into the model: its base territory and the
// manual price in effect there today. A customer price that is the same
// number as the one in the model keeps the model's spelling; otherwise it is
// written in its shortest form, so an import of App Store Connect's "0.0"
// matches a configured "0".
func (r *appPriceScheduleResourceImpl) refresh(ctx context.Context, scheduleID string, model *appPriceScheduleResourceModel) error {
	schedule, err := r.client.getAppPriceSchedule(ctx, scheduleID)
	if err != nil {
		return err
	}
	model.Id = types.StringValue(schedule.ID)
	territory := ""
	if base := schedule.Relationships.BaseTerritory.Data; base != nil {
		territory = base.ID
	}
	model.BaseTerritory = stringOrNull(territory)
	prices, err := r.client.listAppManualPrices(ctx, scheduleID)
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
		model.CustomerPrice = types.StringValue(shortestPrice(current.customerPrice))
	}
	model.PricePointId = types.StringValue(current.pricePointID)
	return nil
}

func (r *appPriceScheduleResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appPriceScheduleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	appID := plan.AppId.ValueString()
	id, err := r.apply(ctx, &plan, nil)
	if id != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), appID)...)
	}
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the price of app %s: %s", appID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *appPriceScheduleResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appPriceScheduleResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.refresh(ctx, state.Id.ValueString(), &state); err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app price schedule: %s", err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appPriceScheduleResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state appPriceScheduleResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.apply(ctx, &plan, &state); err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to set the price of app %s: %s", plan.AppId.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the price schedule: App Store Connect has no delete
// operation for it.
func (r *appPriceScheduleResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the app.
func (r *appPriceScheduleResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the app")
		return
	}
	schedule, err := r.client.getAppPriceScheduleFor(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the price schedule of app %s: %s", req.ID, err))
		return
	}
	if schedule == nil {
		resp.Diagnostics.AddError("App Price Schedule Not Found", fmt.Sprintf("App %s has no price schedule: App Store Connect has either no such app or no price set up for it yet.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), schedule.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), req.ID)...)
}

// shortestPrice writes a decimal price without trailing zeros: "0.0" is "0",
// "8.0" is "8" and "7.90" is "7.9". Anything else is returned as it is.
func shortestPrice(price string) string {
	if !customerPricePattern.MatchString(price) || !strings.Contains(price, ".") {
		return price
	}
	return strings.TrimSuffix(strings.TrimRight(price, "0"), ".")
}
