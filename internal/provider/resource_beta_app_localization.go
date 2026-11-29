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
	_ resource.Resource                = &betaAppLocalizationResourceImpl{}
	_ resource.ResourceWithImportState = &betaAppLocalizationResourceImpl{}
)

func newBetaAppLocalization() resource.Resource { return &betaAppLocalizationResourceImpl{} }

type betaAppLocalizationResourceImpl struct {
	client *apiClient
}

type betaAppLocalizationResourceModel struct {
	Id                types.String `tfsdk:"id"`
	AppId             types.String `tfsdk:"app_id"`
	Locale            types.String `tfsdk:"locale"`
	Description       types.String `tfsdk:"description"`
	FeedbackEmail     types.String `tfsdk:"feedback_email"`
	MarketingUrl      types.String `tfsdk:"marketing_url"`
	PrivacyPolicyUrl  types.String `tfsdk:"privacy_policy_url"`
	TvOsPrivacyPolicy types.String `tfsdk:"tv_os_privacy_policy"`
}

func (r *betaAppLocalizationResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_beta_app_localization"
}

func (r *betaAppLocalizationResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the TestFlight "Test Information" of an app for one locale: the beta app description, the feedback email, the marketing URL and the privacy policy URLs that testers see.

Changing ` + "`app_id`" + ` or ` + "`locale`" + ` replaces the localization, because App Store Connect only accepts them when the localization is created. The other attributes are updated in place.

Optional attributes are authoritative: an attribute left out of the configuration is cleared in App Store Connect, and a value changed outside Terraform shows up as a diff. An empty string is rejected at plan time, so leave an attribute out to have it empty.

App Store Connect can create a localization for an app's primary locale by itself. Creating a localization for a locale the app already has fails with a message that points to ` + "`terraform import`" + `, rather than silently taking over an object Terraform did not create. Import it with the app ID and locale, then let Terraform converge it to the configuration.

Creating a localization is never retried, because App Store Connect can fail after it has already created the localization. When a create fails with a server or network error, the provider looks for a localization with exactly the configured locale on the app and adopts it if one exists.

This resource covers the app-level test information. The per-build "What to Test" text belongs to a build and is not managed here.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				MarkdownDescription: "The App Store Connect ID of the app the localization belongs to.",
			},
			"locale": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The locale of the localization, such as `en-US`, matched exactly. The API does not enumerate the accepted values; App Store Connect rejects a locale it does not support.",
			},
			"description": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The beta app description shown to testers in TestFlight.",
			},
			"feedback_email": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The email address testers' feedback is sent to.",
			},
			"marketing_url": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The URL of the app's marketing page.",
			},
			"privacy_policy_url": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The URL of the app's privacy policy.",
			},
			"tv_os_privacy_policy": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The privacy policy text for the tvOS app. App Store Connect describes it as text, not a URL.",
			},
		},
	}
}

func (r *betaAppLocalizationResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *betaAppLocalizationResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan betaAppLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.createBetaAppLocalization(ctx, plan.AppId.ValueString(), betaAppLocalizationCreateAttributes{
		Locale:            plan.Locale.ValueString(),
		Description:       optionalString(plan.Description),
		FeedbackEmail:     optionalString(plan.FeedbackEmail),
		MarketingURL:      optionalString(plan.MarketingUrl),
		PrivacyPolicyURL:  optionalString(plan.PrivacyPolicyUrl),
		TvOsPrivacyPolicy: optionalString(plan.TvOsPrivacyPolicy),
	})
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findBetaAppLocalizationByLocale(ctx, plan.AppId.ValueString(), plan.Locale.ValueString()); lookupErr == nil && adopted != nil {
			if !betaAppLocalizationMatches(adopted, plan) {
				resp.Diagnostics.AddError("Conflicting Beta App Localization", fmt.Sprintf("Creating the beta app localization failed with %q, and a localization for locale %s (ID %s) exists with different values, so it was not adopted. Import it with `terraform import <address> %s/%s`, review the differences and apply again.", err, plan.Locale.ValueString(), adopted.ID, plan.AppId.ValueString(), plan.Locale.ValueString()))
				return
			}
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendBetaAppLocalizationError(&resp.Diagnostics, "Unable to create beta app localization", err, plan)
		return
	}

	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	applyBetaAppLocalization(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func betaAppLocalizationMatches(localization *betaAppLocalizationResource, plan betaAppLocalizationResourceModel) bool {
	a := localization.Attributes
	return a.Description == plannedString(plan.Description) &&
		a.FeedbackEmail == plannedString(plan.FeedbackEmail) &&
		a.MarketingURL == plannedString(plan.MarketingUrl) &&
		a.PrivacyPolicyURL == plannedString(plan.PrivacyPolicyUrl) &&
		a.TvOsPrivacyPolicy == plannedString(plan.TvOsPrivacyPolicy)
}

func (r *betaAppLocalizationResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state betaAppLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	localization, err := r.client.getBetaAppLocalization(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read beta app localization: %s", err))
		return
	}

	applyBetaAppLocalization(&state, localization)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *betaAppLocalizationResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state betaAppLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := betaAppLocalizationUpdateAttributes{}
	changedString(changes, "description", plan.Description, state.Description)
	changedString(changes, "feedbackEmail", plan.FeedbackEmail, state.FeedbackEmail)
	changedString(changes, "marketingUrl", plan.MarketingUrl, state.MarketingUrl)
	changedString(changes, "privacyPolicyUrl", plan.PrivacyPolicyUrl, state.PrivacyPolicyUrl)
	changedString(changes, "tvOsPrivacyPolicy", plan.TvOsPrivacyPolicy, state.TvOsPrivacyPolicy)
	if len(changes) > 0 {
		localization, err := r.client.updateBetaAppLocalization(ctx, plan.Id.ValueString(), changes)
		if err != nil {
			appendBetaAppLocalizationError(&resp.Diagnostics, "Unable to update beta app localization", err, plan)
			return
		}
		applyBetaAppLocalization(&plan, localization)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *betaAppLocalizationResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state betaAppLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteBetaAppLocalization(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete beta app localization: %s", err))
	}
}

type betaAppLocalizationImportID struct {
	id     string
	appID  string
	locale string
}

func parseBetaAppLocalizationImportID(raw string) (betaAppLocalizationImportID, error) {
	appID, locale, byLocale := strings.Cut(raw, "/")
	switch {
	case !byLocale && raw != "":
		return betaAppLocalizationImportID{id: raw}, nil
	case byLocale && appID != "" && locale != "":
		return betaAppLocalizationImportID{appID: appID, locale: locale}, nil
	default:
		return betaAppLocalizationImportID{}, fmt.Errorf("expected a beta app localization ID or <app_id>/<locale>, got %q", raw)
	}
}

func (i betaAppLocalizationImportID) String() string {
	if i.id != "" {
		return i.id
	}
	return i.appID + "/" + i.locale
}

func (r *betaAppLocalizationResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID, err := parseBetaAppLocalizationImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	if importID.id != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), importID.id)...)
		return
	}

	localization, err := r.client.findBetaAppLocalizationByLocale(ctx, importID.appID, importID.locale)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up beta app localization %q for app %s: %s", importID.locale, importID.appID, err))
		return
	}
	if localization == nil {
		resp.Diagnostics.AddError("Beta App Localization Not Found", fmt.Sprintf("App %s has no beta app localization for the locale %q.", importID.appID, importID.locale))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), localization.ID)...)
}

var betaAppLocalizationAttributePointers = map[string]string{
	"/data/attributes/locale":            "locale",
	"/data/attributes/description":       "description",
	"/data/attributes/feedbackEmail":     "feedback_email",
	"/data/attributes/marketingUrl":      "marketing_url",
	"/data/attributes/privacyPolicyUrl":  "privacy_policy_url",
	"/data/attributes/tvOsPrivacyPolicy": "tv_os_privacy_policy",
	"/data/relationships/app":            "app_id",
}

func appendBetaAppLocalizationError(diags *diag.Diagnostics, summary string, err error, plan betaAppLocalizationResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			diags.AddAttributeError(path.Root("locale"), "Beta App Localization Already Exists",
				fmt.Sprintf("%s: the app already has a beta app localization for the locale %q (%s). App Store Connect may have created it for the app's primary locale. To manage it with Terraform, import it instead: terraform import <address> %q",
					summary, plan.Locale.ValueString(), d.Code, betaAppLocalizationImportID{appID: plan.AppId.ValueString(), locale: plan.Locale.ValueString()}))
			continue
		}
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := betaAppLocalizationAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "Beta App Localization Rejected", detail)
				continue
			}
		}
		diags.AddError("Beta App Localization Rejected", detail)
	}
}

func applyBetaAppLocalization(model *betaAppLocalizationResourceModel, localization *betaAppLocalizationResource) {
	a := localization.Attributes
	model.Id = types.StringValue(localization.ID)
	if app := localization.Relationships.App.Data; app != nil {
		model.AppId = types.StringValue(app.ID)
	}
	model.Locale = types.StringValue(a.Locale)
	model.Description = stringOrNull(a.Description)
	model.FeedbackEmail = stringOrNull(a.FeedbackEmail)
	model.MarketingUrl = stringOrNull(a.MarketingURL)
	model.PrivacyPolicyUrl = stringOrNull(a.PrivacyPolicyURL)
	model.TvOsPrivacyPolicy = stringOrNull(a.TvOsPrivacyPolicy)
}
