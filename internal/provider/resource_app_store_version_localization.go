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

var _ resource.ResourceWithImportState = &appStoreVersionLocalizationResource{}

func newAppStoreVersionLocalization() resource.Resource {
	return &appStoreVersionLocalizationResource{}
}

type appStoreVersionLocalizationResource struct {
	client *apiClient
}

type versionLocalizationModel struct {
	ID                types.String `tfsdk:"id"`
	AppStoreVersionID types.String `tfsdk:"app_store_version_id"`
	Locale            types.String `tfsdk:"locale"`
	Description       types.String `tfsdk:"description"`
	Keywords          types.String `tfsdk:"keywords"`
	MarketingURL      types.String `tfsdk:"marketing_url"`
	PromotionalText   types.String `tfsdk:"promotional_text"`
	SupportURL        types.String `tfsdk:"support_url"`
	WhatsNew          types.String `tfsdk:"whats_new"`
}

func (r *appStoreVersionLocalizationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_store_version_localization"
}

func (r *appStoreVersionLocalizationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	field := func(description string, limits ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{Optional: true, Computed: true, PlanModifiers: []planmodifier.String{keepUnmanagedText{}}, Validators: limits, MarkdownDescription: description}
	}
	replace := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages one locale of an App Store version. Supply the version ID from App Store Connect. App Store Connect decides which fields the version's current state permits you to edit.

Import existing localizations before you apply. Only configured fields are managed. Omit a field to retain its current value, including after import. Removing a field from configuration stops managing it and does not clear it. Set a field to an empty string to clear it. Use appstoreconnect_app_info_localization for privacy policy URLs.

Destroy deletes the entire localization, including text outside Terraform. Changing the version ID or locale replaces the localization. Use a separate resource for a new version and consider prevent_destroy for existing listings.`,
		Attributes: map[string]schema.Attribute{
			"id":                   rsId(),
			"app_store_version_id": schema.StringAttribute{Required: true, PlanModifiers: replace, Validators: nonEmpty, MarkdownDescription: "The App Store Connect ID of the app store version."},
			"locale":               schema.StringAttribute{Required: true, PlanModifiers: replace, Validators: nonEmpty, MarkdownDescription: "Exact locale of the listing, such as en-US."},
			"description":          field("App description for this locale, at most 4000 characters.", stringvalidator.UTF8LengthAtMost(4000)),
			"keywords":             field("Keywords for this locale, at most 100 characters.", stringvalidator.UTF8LengthAtMost(100)),
			"marketing_url":        field("URL of the marketing website for this locale."),
			"promotional_text":     field("Promotional text for this locale, at most 170 characters.", stringvalidator.UTF8LengthAtMost(170)),
			"support_url":          field("URL of the support page for this locale."),
			"whats_new":            field("Release notes for this locale, at most 4000 characters.", stringvalidator.UTF8LengthAtMost(4000)),
		},
	}
}

func (r *appStoreVersionLocalizationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (m versionLocalizationModel) changes(previous versionLocalizationModel) appStoreVersionLocalizationUpdateAttributes {
	changes := make(appStoreVersionLocalizationUpdateAttributes)
	add := func(name string, value, old types.String) {
		if v := optionalString(value); v != nil && !value.Equal(old) {
			if *v == "" {
				changes[name] = nil
			} else {
				changes[name] = v
			}
		}
	}
	add("description", m.Description, previous.Description)
	add("keywords", m.Keywords, previous.Keywords)
	add("marketingUrl", m.MarketingURL, previous.MarketingURL)
	add("promotionalText", m.PromotionalText, previous.PromotionalText)
	add("supportUrl", m.SupportURL, previous.SupportURL)
	add("whatsNew", m.WhatsNew, previous.WhatsNew)
	return changes
}

func (m *versionLocalizationModel) apply(item *versionLocalization) {
	m.ID = types.StringValue(item.ID)
	if item.Relationships != nil && item.Relationships.AppStoreVersion.Data != nil {
		m.AppStoreVersionID = types.StringValue(item.Relationships.AppStoreVersion.Data.ID)
	}
	m.Locale = types.StringValue(item.Attributes["locale"])
	text := func(name string, previous types.String) types.String {
		value := item.Attributes[name]
		if value == "" && previous.Equal(types.StringValue("")) {
			return previous
		}
		return stringOrNull(value)
	}
	m.Description = text("description", m.Description)
	m.Keywords = text("keywords", m.Keywords)
	m.MarketingURL = text("marketingUrl", m.MarketingURL)
	m.PromotionalText = text("promotionalText", m.PromotionalText)
	m.SupportURL = text("supportUrl", m.SupportURL)
	m.WhatsNew = text("whatsNew", m.WhatsNew)
}

func (r *appStoreVersionLocalizationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan versionLocalizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	versionID, locale := plan.AppStoreVersionID.ValueString(), plan.Locale.ValueString()
	existing, err := r.client.findVersionLocalization(ctx, versionID, locale)
	if err != nil {
		resp.Diagnostics.AddError("Unable to check existing localization", err.Error())
		return
	}
	if existing != nil {
		resp.Diagnostics.AddAttributeError(path.Root("locale"), "App Store version localization already exists", fmt.Sprintf("Import the existing localization with terraform import <address> %s/%s.", versionID, locale))
		return
	}

	configured := plan.changes(versionLocalizationModel{})
	attributes := map[string]string{"locale": locale}
	for key, value := range configured {
		if value != nil {
			attributes[key] = *value
		}
	}
	var createErr error
	created, err := createWithRetry(ctx, func() (*versionLocalization, error) {
		item, postErr := r.client.createVersionLocalization(ctx, versionID, attributes)
		createErr = postErr
		return item, postErr
	}, func() (*versionLocalization, error) {
		return r.client.findVersionLocalization(ctx, versionID, locale)
	})
	if err != nil {
		resp.Diagnostics.AddError("Unable to create App Store version localization", err.Error())
		return
	}
	if createErr != nil {
		if !createOutcomeUnknown(createErr) {
			resp.Diagnostics.AddError("App Store version localization already exists", "The create request was rejected and a localization now exists. Review it before importing.")
			return
		}
		for key, expected := range configured {
			if actual := created.Attributes[key]; (expected == nil && actual != "") || (expected != nil && actual != *expected) {
				resp.Diagnostics.AddError("Conflicting App Store version localization", fmt.Sprintf("After a failed create, localization %s has a different %s. Review it before importing.", created.ID, key))
				return
			}
		}
	}
	plan.apply(created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *appStoreVersionLocalizationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state versionLocalizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	item, err := r.client.getVersionLocalization(ctx, state.ID.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to read App Store version localization", err.Error())
		return
	}
	state.apply(item)
	if state.AppStoreVersionID.IsNull() {
		resp.Diagnostics.AddError("Missing App Store version", "App Store Connect did not return the version relationship. Import by version ID and locale.")
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appStoreVersionLocalizationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state versionLocalizationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if changes := plan.changes(state); len(changes) > 0 {
		item, err := r.client.updateVersionLocalization(ctx, state.ID.ValueString(), changes)
		if err != nil {
			resp.Diagnostics.AddError("Unable to update App Store version localization", err.Error())
			return
		}
		plan.apply(item)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appStoreVersionLocalizationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state versionLocalizationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.deleteVersionLocalization(ctx, state.ID.ValueString()); err != nil && !isNotFound(err) {
		resp.Diagnostics.AddError("Unable to delete App Store version localization", err.Error())
	}
}

func (r *appStoreVersionLocalizationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	first, locale, byLocale := strings.Cut(req.ID, "/")
	if first == "" || (byLocale && (locale == "" || strings.Contains(locale, "/"))) {
		resp.Diagnostics.AddError("Invalid import ID", "Use the localization ID or <app_store_version_id>/<locale>.")
		return
	}
	if !byLocale {
		resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
		return
	}
	item, err := r.client.findVersionLocalization(ctx, first, locale)
	if err != nil {
		resp.Diagnostics.AddError("Unable to look up App Store version localization", err.Error())
		return
	}
	if item == nil {
		resp.Diagnostics.AddError("App Store version localization not found", fmt.Sprintf("Version %s has no localization for locale %q.", first, locale))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), item.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_store_version_id"), first)...)
}

// Omitted localization fields are not part of the PATCH. Keep their values,
// including null, visible in the plan when editing only release notes.
type keepUnmanagedText struct{}

func (keepUnmanagedText) Description(context.Context) string {
	return "Keep unconfigured text on updates."
}
func (m keepUnmanagedText) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }
func (keepUnmanagedText) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.State.Raw.IsNull() && req.ConfigValue.IsNull() && req.PlanValue.IsUnknown() {
		resp.PlanValue = req.StateValue
	}
}
