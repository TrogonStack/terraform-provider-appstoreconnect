package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &inAppPurchaseResourceImpl{}
	_ resource.ResourceWithImportState = &inAppPurchaseResourceImpl{}
)

func newInAppPurchase() resource.Resource { return &inAppPurchaseResourceImpl{} }

type inAppPurchaseResourceImpl struct {
	client *apiClient
}

type inAppPurchaseResourceModel struct {
	Id                types.String `tfsdk:"id"`
	AppId             types.String `tfsdk:"app_id"`
	ProductId         types.String `tfsdk:"product_id"`
	Name              types.String `tfsdk:"name"`
	InAppPurchaseType types.String `tfsdk:"in_app_purchase_type"`
	ReviewNote        types.String `tfsdk:"review_note"`
	FamilySharable    types.Bool   `tfsdk:"family_sharable"`
	State             types.String `tfsdk:"state"`
}

func (r *inAppPurchaseResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_in_app_purchase"
}

func (r *inAppPurchaseResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages an in-app purchase of an app (a consumable, a non-consumable or a non-renewing subscription), using the App Store Connect in-app purchases (v2) API.

Its display names and descriptions are managed with ` + "`appstoreconnect_in_app_purchase_localization`" + `, its price with ` + "`appstoreconnect_in_app_purchase_price_schedule`" + ` and the territories it is sold in with ` + "`appstoreconnect_in_app_purchase_availability`" + `. Auto-renewable subscriptions are a different API and are not managed here.

Changing ` + "`app_id`" + `, ` + "`product_id`" + ` or ` + "`in_app_purchase_type`" + ` replaces the in-app purchase, because App Store Connect only accepts them when it is created. A product ID stays taken after its in-app purchase is deleted, so a replacement needs a new product ID. The other attributes are updated in place. App Store Connect may refuse to turn family sharing off once it is on.

Creating an in-app purchase is never retried, because App Store Connect can fail after it has already created it. When a create fails with a server or network error, the provider looks for an in-app purchase of the app with exactly the configured product ID and adopts it if one exists and matches the configuration.

Destroying the resource deletes the in-app purchase, which App Store Connect refuses for one that has been approved; remove such a purchase from sale through its availability instead.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The App Store Connect ID of the app the in-app purchase belongs to.",
			},
			"product_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The product ID the app uses to sell the in-app purchase, such as `com.example.app.full_version`. It must be unique across the team's apps.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The reference name of the in-app purchase, shown only in App Store Connect and in sales reports. Customers see the names of its localizations.",
			},
			"in_app_purchase_type": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          []validator.String{stringvalidator.OneOf(inAppPurchaseTypes...)},
				MarkdownDescription: "The type of the in-app purchase: `CONSUMABLE`, `NON_CONSUMABLE` or `NON_RENEWING_SUBSCRIPTION`.",
			},
			"review_note": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "A note for App Review on how to find and test the in-app purchase. Leaving it out clears the note.",
			},
			"family_sharable": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the in-app purchase can be shared with Family Sharing. Defaults to `false`.",
			},
			"state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The review state of the in-app purchase, such as `MISSING_METADATA`, `READY_TO_SUBMIT` or `APPROVED`. Read only.",
			},
		},
	}
}

func (r *inAppPurchaseResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *inAppPurchaseResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inAppPurchaseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	appID := plan.AppId.ValueString()
	created, err := r.client.createInAppPurchase(ctx, appID, inAppPurchaseCreateAttributes{
		Name:              plan.Name.ValueString(),
		ProductID:         plan.ProductId.ValueString(),
		InAppPurchaseType: plan.InAppPurchaseType.ValueString(),
		ReviewNote:        optionalString(plan.ReviewNote),
		FamilySharable:    optionalBool(plan.FamilySharable),
	})
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findInAppPurchase(ctx, appID, plan.ProductId.ValueString(), false); lookupErr == nil && adopted != nil {
			if !inAppPurchaseMatches(adopted, plan) {
				resp.Diagnostics.AddError("Conflicting In-App Purchase", fmt.Sprintf("Creating the in-app purchase failed with %q, and an in-app purchase with the product ID %s (ID %s) exists with different values, so it was not adopted. Import it with `terraform import <address> %s/%s`, review the differences and apply again.", err, plan.ProductId.ValueString(), adopted.ID, appID, adopted.ID))
				return
			}
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendInAppPurchaseError(&resp.Diagnostics, "Unable to create in-app purchase", err, plan)
		return
	}

	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	applyInAppPurchase(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func inAppPurchaseMatches(purchase *inAppPurchaseResource, plan inAppPurchaseResourceModel) bool {
	a := purchase.Attributes
	return a.Name == plan.Name.ValueString() &&
		a.InAppPurchaseType == plan.InAppPurchaseType.ValueString() &&
		a.ReviewNote == plannedString(plan.ReviewNote) &&
		a.FamilySharable == plan.FamilySharable.ValueBool()
}

func (r *inAppPurchaseResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inAppPurchaseResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	purchase, err := r.client.getInAppPurchase(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read in-app purchase: %s", err))
		return
	}
	applyInAppPurchase(&state, purchase)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *inAppPurchaseResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state inAppPurchaseResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := inAppPurchaseUpdateAttributes{}
	changedAny(changes, "name", plan.Name, state.Name)
	changedAny(changes, "reviewNote", plan.ReviewNote, state.ReviewNote)
	if v := changedBool(plan.FamilySharable, state.FamilySharable); v != nil {
		changes["familySharable"] = *v
	}
	plan.State = state.State
	if len(changes) > 0 {
		purchase, err := r.client.updateInAppPurchase(ctx, plan.Id.ValueString(), changes)
		if err != nil {
			appendInAppPurchaseError(&resp.Diagnostics, "Unable to update in-app purchase", err, plan)
			return
		}
		applyInAppPurchase(&plan, purchase)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *inAppPurchaseResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state inAppPurchaseResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteInAppPurchase(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete in-app purchase: %s", err))
	}
}

// ImportState takes <app_id>/<in-app purchase ID or product ID>. The API
// offers no way to read the app an in-app purchase belongs to, so the app is
// part of the import ID, and the purchase is looked up among the app's own.
func (r *inAppPurchaseResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	appID, key, ok := strings.Cut(req.ID, "/")
	if !ok || appID == "" || key == "" || strings.Contains(key, "/") {
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("expected <app_id>/<in_app_purchase_id> or <app_id>/<product_id>, got %q", req.ID))
		return
	}
	purchase, err := r.client.findInAppPurchase(ctx, appID, key, true)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to list the in-app purchases of app %s: %s", appID, err))
		return
	}
	if purchase == nil {
		resp.Diagnostics.AddError("In-App Purchase Not Found", fmt.Sprintf("App %s has no in-app purchase with the ID or product ID %q.", appID, key))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), purchase.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), appID)...)
}

var inAppPurchaseAttributePointers = map[string]string{
	"/data/attributes/name":              "name",
	"/data/attributes/productId":         "product_id",
	"/data/attributes/inAppPurchaseType": "in_app_purchase_type",
	"/data/attributes/reviewNote":        "review_note",
	"/data/attributes/familySharable":    "family_sharable",
}

func appendInAppPurchaseError(diags *diag.Diagnostics, summary string, err error, plan inAppPurchaseResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.message())
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			detail += fmt.Sprintf(". If the in-app purchase already exists in this app, import it instead: terraform import <address> %s/%s", plan.AppId.ValueString(), plan.ProductId.ValueString())
		}
		if d.Source != nil {
			if attribute, ok := inAppPurchaseAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "In-App Purchase Rejected", detail)
				continue
			}
		}
		diags.AddError("In-App Purchase Rejected", detail)
	}
}

func applyInAppPurchase(model *inAppPurchaseResourceModel, purchase *inAppPurchaseResource) {
	a := purchase.Attributes
	model.Id = types.StringValue(purchase.ID)
	model.ProductId = types.StringValue(a.ProductID)
	model.Name = types.StringValue(a.Name)
	model.InAppPurchaseType = types.StringValue(a.InAppPurchaseType)
	model.ReviewNote = stringOrNull(a.ReviewNote)
	model.FamilySharable = types.BoolValue(a.FamilySharable)
	model.State = stringOrNull(a.State)
}
