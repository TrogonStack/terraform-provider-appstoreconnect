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
	_ resource.Resource                = &appInfoLocalizationResourceImpl{}
	_ resource.ResourceWithImportState = &appInfoLocalizationResourceImpl{}
)

func newAppInfoLocalization() resource.Resource { return &appInfoLocalizationResourceImpl{} }

type appInfoLocalizationResourceImpl struct {
	client *apiClient
}

type appInfoLocalizationResourceModel struct {
	Id                types.String `tfsdk:"id"`
	AppId             types.String `tfsdk:"app_id"`
	AppInfoId         types.String `tfsdk:"app_info_id"`
	Locale            types.String `tfsdk:"locale"`
	Name              types.String `tfsdk:"name"`
	Subtitle          types.String `tfsdk:"subtitle"`
	PrivacyPolicyUrl  types.String `tfsdk:"privacy_policy_url"`
	PrivacyChoicesUrl types.String `tfsdk:"privacy_choices_url"`
	PrivacyPolicyText types.String `tfsdk:"privacy_policy_text"`
}

func (r *appInfoLocalizationResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_info_localization"
}

func (r *appInfoLocalizationResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the App Store listing texts of an app for one locale: its name, subtitle and privacy policy links, as App Store Connect shows them on the app's App Information page.

The localization belongs to the app's editable app info. ` + editableAppInfoRule + `

Changing ` + "`app_id`" + ` or ` + "`locale`" + ` replaces the localization, because App Store Connect only accepts them when the localization is created. The other attributes are updated in place.

Optional attributes are authoritative: an attribute left out of the configuration is cleared in App Store Connect, and a value changed outside Terraform shows up as a diff. An empty string is rejected at plan time, so leave an attribute out to have it empty.

The localization of the app's primary locale already exists when the app record is created. Creating a localization for a locale the app info already has fails with a message that points to ` + "`terraform import`" + `, rather than silently taking over an object Terraform did not create. Import it with the app ID and locale, then let Terraform converge it to the configuration. Destroying a localization deletes it from App Store Connect, which App Store Connect may refuse for the primary locale.

Creating a localization is never retried, because App Store Connect can fail after it has already created the localization. When a create fails with a server or network error, the provider looks for a localization with exactly the configured locale on the app info and adopts it if one exists.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				MarkdownDescription: "The App Store Connect ID of the app. The localization is created on its editable app info.",
			},
			"app_info_id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the app info the localization belongs to. Read only.",
			},
			"locale": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replace,
				Validators:          nonEmpty,
				MarkdownDescription: "The locale of the localization, such as `en-US`, matched exactly. The API does not enumerate the accepted values; App Store Connect rejects a locale it does not support.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The name of the app in this locale.",
			},
			"subtitle": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The subtitle of the app in this locale.",
			},
			"privacy_policy_url": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The URL of the app's privacy policy.",
			},
			"privacy_choices_url": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The URL where users can manage their privacy choices.",
			},
			"privacy_policy_text": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The privacy policy text. App Store Connect describes it as text, not a URL.",
			},
		},
	}
}

func (r *appInfoLocalizationResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *appInfoLocalizationResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appInfoLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	appID := plan.AppId.ValueString()
	info, err := r.client.findEditableAppInfo(ctx, appID)
	if err != nil {
		if isAppInfoSelectionError(err) {
			appendAppInfoSelectionError(&resp.Diagnostics, appID, err)
			return
		}
		if isNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("app_id"), "App Not Found", fmt.Sprintf("App Store Connect has no app %q: %s", appID, err))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the app infos of app %s: %s", appID, err))
		return
	}

	created, err := r.client.createAppInfoLocalization(ctx, info.ID, appInfoLocalizationCreateAttributes{
		Locale:            plan.Locale.ValueString(),
		Name:              plan.Name.ValueString(),
		Subtitle:          optionalString(plan.Subtitle),
		PrivacyPolicyURL:  optionalString(plan.PrivacyPolicyUrl),
		PrivacyChoicesURL: optionalString(plan.PrivacyChoicesUrl),
		PrivacyPolicyText: optionalString(plan.PrivacyPolicyText),
	})
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findAppInfoLocalizationByLocale(ctx, info.ID, plan.Locale.ValueString()); lookupErr == nil && adopted != nil {
			if !appInfoLocalizationMatches(adopted, plan) {
				resp.Diagnostics.AddError("Conflicting App Info Localization", fmt.Sprintf("Creating the app info localization failed with %q, and a localization for locale %s (ID %s) exists with different values, so it was not adopted. Import it with `terraform import <address> %s/%s`, review the differences and apply again.", err, plan.Locale.ValueString(), adopted.ID, appID, plan.Locale.ValueString()))
				return
			}
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendAppInfoLocalizationError(&resp.Diagnostics, "Unable to create app info localization", err, plan)
		return
	}

	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	applyAppInfoLocalization(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func appInfoLocalizationMatches(localization *appInfoLocalizationResource, plan appInfoLocalizationResourceModel) bool {
	a := localization.Attributes
	return a.Name == plan.Name.ValueString() &&
		a.Subtitle == plannedString(plan.Subtitle) &&
		a.PrivacyPolicyURL == plannedString(plan.PrivacyPolicyUrl) &&
		a.PrivacyChoicesURL == plannedString(plan.PrivacyChoicesUrl) &&
		a.PrivacyPolicyText == plannedString(plan.PrivacyPolicyText)
}

func (r *appInfoLocalizationResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appInfoLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	localization, err := r.client.getAppInfoLocalization(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app info localization: %s", err))
		return
	}

	applyAppInfoLocalization(&state, localization)
	// After an import by ID the app is not known yet: it is the one the
	// localization's app info belongs to.
	if state.AppId.IsNull() && !state.AppInfoId.IsNull() {
		info, err := r.client.getAppInfo(ctx, state.AppInfoId.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app info %s of the localization: %s", state.AppInfoId.ValueString(), err))
			return
		}
		if app := info.Relationships.App.Data; app != nil {
			state.AppId = types.StringValue(app.ID)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appInfoLocalizationResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state appInfoLocalizationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	changes := appInfoLocalizationUpdateAttributes{}
	changedString(changes, "name", plan.Name, state.Name)
	changedString(changes, "subtitle", plan.Subtitle, state.Subtitle)
	changedString(changes, "privacyPolicyUrl", plan.PrivacyPolicyUrl, state.PrivacyPolicyUrl)
	changedString(changes, "privacyChoicesUrl", plan.PrivacyChoicesUrl, state.PrivacyChoicesUrl)
	changedString(changes, "privacyPolicyText", plan.PrivacyPolicyText, state.PrivacyPolicyText)
	if len(changes) > 0 {
		localization, err := r.client.updateAppInfoLocalization(ctx, plan.Id.ValueString(), changes)
		if err != nil {
			appendAppInfoLocalizationError(&resp.Diagnostics, "Unable to update app info localization", err, plan)
			return
		}
		// The response of an update carries no app info linkage, so keep the
		// one already known.
		if localization.Relationships.AppInfo.Data == nil && !state.AppInfoId.IsNull() {
			localization.Relationships.AppInfo.Data = &resourceIdentifier{Type: resourceTypeAppInfos, ID: state.AppInfoId.ValueString()}
		}
		applyAppInfoLocalization(&plan, localization)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *appInfoLocalizationResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state appInfoLocalizationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteAppInfoLocalization(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete app info localization: %s", err))
	}
}

type appInfoLocalizationImportID struct {
	id     string
	appID  string
	locale string
}

func parseAppInfoLocalizationImportID(raw string) (appInfoLocalizationImportID, error) {
	appID, locale, byLocale := strings.Cut(raw, "/")
	switch {
	case !byLocale && raw != "":
		return appInfoLocalizationImportID{id: raw}, nil
	case byLocale && appID != "" && locale != "":
		return appInfoLocalizationImportID{appID: appID, locale: locale}, nil
	default:
		return appInfoLocalizationImportID{}, fmt.Errorf("expected an app info localization ID or <app_id>/<locale>, got %q", raw)
	}
}

func (i appInfoLocalizationImportID) String() string {
	if i.id != "" {
		return i.id
	}
	return i.appID + "/" + i.locale
}

func (r *appInfoLocalizationResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID, err := parseAppInfoLocalizationImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}
	if importID.id != "" {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), importID.id)...)
		return
	}

	info, err := r.client.findEditableAppInfo(ctx, importID.appID)
	if err != nil {
		if isAppInfoSelectionError(err) {
			appendAppInfoSelectionError(&resp.Diagnostics, importID.appID, err)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the app infos of app %s: %s", importID.appID, err))
		return
	}
	localization, err := r.client.findAppInfoLocalizationByLocale(ctx, info.ID, importID.locale)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up app info localization %q for app %s: %s", importID.locale, importID.appID, err))
		return
	}
	if localization == nil {
		resp.Diagnostics.AddError("App Info Localization Not Found", fmt.Sprintf("The editable app info of app %s has no localization for the locale %q.", importID.appID, importID.locale))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), localization.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), importID.appID)...)
}

var appInfoLocalizationAttributePointers = map[string]string{
	"/data/attributes/locale":            "locale",
	"/data/attributes/name":              "name",
	"/data/attributes/subtitle":          "subtitle",
	"/data/attributes/privacyPolicyUrl":  "privacy_policy_url",
	"/data/attributes/privacyChoicesUrl": "privacy_choices_url",
	"/data/attributes/privacyPolicyText": "privacy_policy_text",
}

func appendAppInfoLocalizationError(diags *diag.Diagnostics, summary string, err error, plan appInfoLocalizationResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			diags.AddAttributeError(path.Root("locale"), "App Info Localization Already Exists",
				fmt.Sprintf("%s: the app info already has an app info localization for the locale %q (%s). App Store Connect creates one for the app's primary locale. To manage it with Terraform, import it instead: terraform import <address> %q",
					summary, plan.Locale.ValueString(), d.Code, appInfoLocalizationImportID{appID: plan.AppId.ValueString(), locale: plan.Locale.ValueString()}))
			continue
		}
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := appInfoLocalizationAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "App Info Localization Rejected", detail)
				continue
			}
		}
		diags.AddError("App Info Localization Rejected", detail)
	}
}

func applyAppInfoLocalization(model *appInfoLocalizationResourceModel, localization *appInfoLocalizationResource) {
	a := localization.Attributes
	model.Id = types.StringValue(localization.ID)
	if info := localization.Relationships.AppInfo.Data; info != nil {
		model.AppInfoId = types.StringValue(info.ID)
	}
	model.Locale = types.StringValue(a.Locale)
	model.Name = types.StringValue(a.Name)
	model.Subtitle = stringOrNull(a.Subtitle)
	model.PrivacyPolicyUrl = stringOrNull(a.PrivacyPolicyURL)
	model.PrivacyChoicesUrl = stringOrNull(a.PrivacyChoicesURL)
	model.PrivacyPolicyText = stringOrNull(a.PrivacyPolicyText)
}
