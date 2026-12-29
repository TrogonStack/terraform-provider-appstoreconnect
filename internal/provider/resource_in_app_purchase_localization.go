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
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &inAppPurchaseLocalizationResourceImpl{}
	_ resource.ResourceWithImportState = &inAppPurchaseLocalizationResourceImpl{}
)

func newInAppPurchaseLocalization() resource.Resource {
	return &inAppPurchaseLocalizationResourceImpl{}
}

type inAppPurchaseLocalizationResourceImpl struct {
	client *apiClient
}

type inAppPurchaseLocalizationResourceModel struct {
	Id              types.String `tfsdk:"id"`
	InAppPurchaseId types.String `tfsdk:"in_app_purchase_id"`
	Locale          types.String `tfsdk:"locale"`
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	State           types.String `tfsdk:"state"`
}

func (r *inAppPurchaseLocalizationResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_in_app_purchase_localization"
}

func (r *inAppPurchaseLocalizationResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the display name and description customers see for an in-app purchase in one locale.

Changing ` + "`in_app_purchase_id`" + ` or ` + "`locale`" + ` replaces the localization, because App Store Connect only accepts them when the localization is created. The name and description are updated in place. ` + "`description`" + ` is authoritative: leaving it out clears it in App Store Connect, and a value changed outside Terraform shows up as a diff.

Creating a localization for a locale the in-app purchase already has fails; import the existing one with the in-app purchase ID and locale instead. Destroying a localization deletes it from App Store Connect.

Creating a localization is never retried, because App Store Connect can fail after it has already created it. When a create fails with a server or network error, the provider looks for a localization with exactly the configured locale on the in-app purchase and adopts it if one exists and matches the configuration.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"in_app_purchase_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The App Store Connect ID of the in-app purchase.",
			},
			"locale": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The locale of the localization, such as `en-US`, matched exactly. App Store Connect rejects a locale it does not support.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The display name of the in-app purchase in this locale.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The description of the in-app purchase in this locale.",
			},
			"state": schema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "The review state of the localization, such as `PREPARE_FOR_SUBMISSION` or `APPROVED`. Read only.",
			},
		},
	}
}

func (r *inAppPurchaseLocalizationResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *inAppPurchaseLocalizationResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan inAppPurchaseLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	purchaseID := plan.InAppPurchaseId.ValueString()
	created, err := r.client.createInAppPurchaseLocalization(ctx, purchaseID, inAppPurchaseLocalizationCreateAttributes{
		Locale:      plan.Locale.ValueString(),
		Name:        plan.Name.ValueString(),
		Description: optionalString(plan.Description),
	})
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findInAppPurchaseLocalizationByLocale(ctx, purchaseID, plan.Locale.ValueString()); lookupErr == nil && adopted != nil {
			if adopted.Attributes.Name != plan.Name.ValueString() || adopted.Attributes.Description != plannedString(plan.Description) {
				resp.Diagnostics.AddError("Conflicting In-App Purchase Localization", fmt.Sprintf("Creating the in-app purchase localization failed with %q, and a localization for locale %s (ID %s) exists with different values, so it was not adopted. Import it with `terraform import <address> %s/%s`, review the differences and apply again.", err, plan.Locale.ValueString(), adopted.ID, purchaseID, plan.Locale.ValueString()))
				return
			}
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendInAppPurchaseLocalizationError(&resp.Diagnostics, "Unable to create in-app purchase localization", err, plan)
		return
	}

	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	applyInAppPurchaseLocalization(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *inAppPurchaseLocalizationResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state inAppPurchaseLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	localization, err := r.client.getInAppPurchaseLocalization(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read in-app purchase localization: %s", err))
		return
	}
	applyInAppPurchaseLocalization(&state, localization)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *inAppPurchaseLocalizationResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state inAppPurchaseLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := inAppPurchaseLocalizationUpdateAttributes{}
	changedString(changes, "name", plan.Name, state.Name)
	changedString(changes, "description", plan.Description, state.Description)
	plan.State = state.State
	if len(changes) > 0 {
		localization, err := r.client.updateInAppPurchaseLocalization(ctx, plan.Id.ValueString(), changes)
		if err != nil {
			appendInAppPurchaseLocalizationError(&resp.Diagnostics, "Unable to update in-app purchase localization", err, plan)
			return
		}
		// The response of an update carries no linkage to the in-app
		// purchase, so keep the one already known.
		localization.Relationships.InAppPurchaseV2 = inAppPurchaseLink(state.InAppPurchaseId.ValueString())
		applyInAppPurchaseLocalization(&plan, localization)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *inAppPurchaseLocalizationResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state inAppPurchaseLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteInAppPurchaseLocalization(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete in-app purchase localization: %s", err))
	}
}

// ImportState takes the ID of the localization, or
// <in_app_purchase_id>/<locale>.
func (r *inAppPurchaseLocalizationResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	purchaseID, locale, byLocale := strings.Cut(req.ID, "/")
	switch {
	case !byLocale && req.ID != "":
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
		return
	case byLocale && purchaseID != "" && locale != "":
	default:
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("expected an in-app purchase localization ID or <in_app_purchase_id>/<locale>, got %q", req.ID))
		return
	}

	localization, err := r.client.findInAppPurchaseLocalizationByLocale(ctx, purchaseID, locale)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up in-app purchase localization %q of in-app purchase %s: %s", locale, purchaseID, err))
		return
	}
	if localization == nil {
		resp.Diagnostics.AddError("In-App Purchase Localization Not Found", fmt.Sprintf("In-app purchase %s has no localization for the locale %q.", purchaseID, locale))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), localization.ID)...)
}

var inAppPurchaseLocalizationAttributePointers = map[string]string{
	"/data/attributes/locale":      "locale",
	"/data/attributes/name":        "name",
	"/data/attributes/description": "description",
}

func appendInAppPurchaseLocalizationError(diags *diag.Diagnostics, summary string, err error, plan inAppPurchaseLocalizationResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.message())
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			diags.AddAttributeError(path.Root("locale"), "In-App Purchase Localization Already Exists",
				fmt.Sprintf("%s. To manage the existing localization with Terraform, import it instead: terraform import <address> %s/%s", detail, plan.InAppPurchaseId.ValueString(), plan.Locale.ValueString()))
			continue
		}
		if d.Source != nil {
			if attribute, ok := inAppPurchaseLocalizationAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "In-App Purchase Localization Rejected", detail)
				continue
			}
		}
		diags.AddError("In-App Purchase Localization Rejected", detail)
	}
}

func applyInAppPurchaseLocalization(model *inAppPurchaseLocalizationResourceModel, localization *inAppPurchaseLocalizationResource) {
	a := localization.Attributes
	model.Id = types.StringValue(localization.ID)
	if purchase := localization.Relationships.InAppPurchaseV2.Data; purchase != nil {
		model.InAppPurchaseId = types.StringValue(purchase.ID)
	}
	model.Locale = types.StringValue(a.Locale)
	model.Name = types.StringValue(a.Name)
	model.Description = stringOrNull(a.Description)
	model.State = stringOrNull(a.State)
}
