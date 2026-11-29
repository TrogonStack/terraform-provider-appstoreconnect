package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &ageRatingDeclarationResourceImpl{}
	_ resource.ResourceWithImportState = &ageRatingDeclarationResourceImpl{}
)

func newAgeRatingDeclaration() resource.Resource { return &ageRatingDeclarationResourceImpl{} }

type ageRatingDeclarationResourceImpl struct {
	client *apiClient
}

type ageRatingKind int

const (
	// ageRatingBool is a boolean the API accepts as null but cannot clear on
	// an existing declaration: it is optional and computed.
	ageRatingBool ageRatingKind = iota
	// ageRatingEnum is a string with a fixed set of values, optional and computed.
	ageRatingEnum
	// ageRatingText is a nullable free-form string: optional, and clearable by
	// leaving it out.
	ageRatingText
)

var ageRatingFrequencies = []string{"NONE", "INFREQUENT_OR_MILD", "FREQUENT_OR_INTENSE", "INFREQUENT", "FREQUENT"}

// ageRatingField describes one attribute of AgeRatingDeclarationUpdateRequest.
type ageRatingField struct {
	attribute   string
	api         string
	kind        ageRatingKind
	values      []string
	description string
}

// ageRatingFields lists every attribute of the specification's
// AgeRatingDeclarationUpdateRequest except the deprecated ageRatingOverride,
// which ageRatingOverrideV2 replaces.
var ageRatingFields = []ageRatingField{
	{"advertising", "advertising", ageRatingBool, nil, "Whether the app contains or can show advertising."},
	{"age_assurance", "ageAssurance", ageRatingBool, nil, "Whether the app uses age assurance."},
	{"alcohol_tobacco_or_drug_use_or_references", "alcoholTobaccoOrDrugUseOrReferences", ageRatingEnum, ageRatingFrequencies, "How often the app contains alcohol, tobacco or drug use or references."},
	{"contests", "contests", ageRatingEnum, ageRatingFrequencies, "How often the app contains contests."},
	{"dating_and_relationships", "datingAndRelationships", ageRatingBool, nil, "Whether the app contains dating or relationship features."},
	{"gambling", "gambling", ageRatingBool, nil, "Whether the app contains real gambling."},
	{"gambling_simulated", "gamblingSimulated", ageRatingEnum, ageRatingFrequencies, "How often the app contains simulated gambling."},
	{"guns_or_other_weapons", "gunsOrOtherWeapons", ageRatingEnum, ageRatingFrequencies, "How often the app contains guns or other weapons."},
	{"health_or_wellness_topics", "healthOrWellnessTopics", ageRatingBool, nil, "Whether the app contains health or wellness topics."},
	{"horror_or_fear_themes", "horrorOrFearThemes", ageRatingEnum, ageRatingFrequencies, "How often the app contains horror or fear themes."},
	{"kids_age_band", "kidsAgeBand", ageRatingEnum, []string{"FIVE_AND_UNDER", "SIX_TO_EIGHT", "NINE_TO_ELEVEN"}, "The Kids category age band of the app."},
	{"loot_box", "lootBox", ageRatingBool, nil, "Whether the app contains loot boxes."},
	{"mature_or_suggestive_themes", "matureOrSuggestiveThemes", ageRatingEnum, ageRatingFrequencies, "How often the app contains mature or suggestive themes."},
	{"medical_or_treatment_information", "medicalOrTreatmentInformation", ageRatingEnum, ageRatingFrequencies, "How often the app contains medical or treatment information."},
	{"messaging_and_chat", "messagingAndChat", ageRatingBool, nil, "Whether the app contains messaging or chat."},
	{"parental_controls", "parentalControls", ageRatingBool, nil, "Whether the app has parental controls."},
	{"profanity_or_crude_humor", "profanityOrCrudeHumor", ageRatingEnum, ageRatingFrequencies, "How often the app contains profanity or crude humor."},
	{"sexual_content_graphic_and_nudity", "sexualContentGraphicAndNudity", ageRatingEnum, ageRatingFrequencies, "How often the app contains graphic sexual content and nudity."},
	{"sexual_content_or_nudity", "sexualContentOrNudity", ageRatingEnum, ageRatingFrequencies, "How often the app contains sexual content or nudity."},
	{"shared_location", "sharedLocation", ageRatingBool, nil, "Whether the app shares the user's location."},
	{"social_media", "socialMedia", ageRatingBool, nil, "Whether the app is a social media app."},
	{"social_media_age_restricted", "socialMediaAgeRestricted", ageRatingBool, nil, "Whether the app restricts social media features by age."},
	{"unrestricted_web_access", "unrestrictedWebAccess", ageRatingBool, nil, "Whether the app gives unrestricted web access."},
	{"user_generated_content", "userGeneratedContent", ageRatingBool, nil, "Whether the app contains user-generated content."},
	{"violence_cartoon_or_fantasy", "violenceCartoonOrFantasy", ageRatingEnum, ageRatingFrequencies, "How often the app contains cartoon or fantasy violence."},
	{"violence_realistic", "violenceRealistic", ageRatingEnum, ageRatingFrequencies, "How often the app contains realistic violence."},
	{"violence_realistic_prolonged_graphic_or_sadistic", "violenceRealisticProlongedGraphicOrSadistic", ageRatingEnum, ageRatingFrequencies, "How often the app contains prolonged graphic or sadistic realistic violence."},
	{"age_rating_override_v2", "ageRatingOverrideV2", ageRatingEnum, []string{"NONE", "NINE_PLUS", "THIRTEEN_PLUS", "SIXTEEN_PLUS", "EIGHTEEN_PLUS", "UNRATED"}, "Raises the age rating the answers produce to this one."},
	{"korea_age_rating_override", "koreaAgeRatingOverride", ageRatingEnum, []string{"NONE", "ALL", "TWELVE_PLUS", "FIFTEEN_PLUS", "NINETEEN_PLUS"}, "Overrides the age rating shown in South Korea."},
	{"grac_rating_classification_number", "gracRatingClassificationNumber", ageRatingText, nil, "The classification number of the Korean Game Rating and Administration Committee (GRAC) rating."},
	{"developer_age_rating_info_url", "developerAgeRatingInfoUrl", ageRatingText, nil, "The URL of the developer's age rating information."},
}

type ageRatingDeclarationModel struct {
	id        types.String
	appID     types.String
	appInfoID types.String
	values    map[string]attr.Value
}

type attributeReader interface {
	GetAttribute(ctx context.Context, p path.Path, target any) diag.Diagnostics
}

func loadAgeRatingModel(ctx context.Context, src attributeReader) (ageRatingDeclarationModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	m := ageRatingDeclarationModel{values: map[string]attr.Value{}}
	diags.Append(src.GetAttribute(ctx, path.Root("id"), &m.id)...)
	diags.Append(src.GetAttribute(ctx, path.Root("app_id"), &m.appID)...)
	diags.Append(src.GetAttribute(ctx, path.Root("app_info_id"), &m.appInfoID)...)
	for _, f := range ageRatingFields {
		if f.kind == ageRatingBool {
			var v types.Bool
			diags.Append(src.GetAttribute(ctx, path.Root(f.attribute), &v)...)
			m.values[f.attribute] = v
			continue
		}
		var v types.String
		diags.Append(src.GetAttribute(ctx, path.Root(f.attribute), &v)...)
		m.values[f.attribute] = v
	}
	return m, diags
}

func (m ageRatingDeclarationModel) store(ctx context.Context, state *tfsdk.State) diag.Diagnostics {
	var diags diag.Diagnostics
	diags.Append(state.SetAttribute(ctx, path.Root("id"), m.id)...)
	diags.Append(state.SetAttribute(ctx, path.Root("app_id"), m.appID)...)
	diags.Append(state.SetAttribute(ctx, path.Root("app_info_id"), m.appInfoID)...)
	for _, f := range ageRatingFields {
		diags.Append(state.SetAttribute(ctx, path.Root(f.attribute), m.values[f.attribute])...)
	}
	return diags
}

// applyAgeRatingDeclaration copies a response into the model.
func applyAgeRatingDeclaration(m *ageRatingDeclarationModel, declaration *ageRatingDeclarationResource) {
	m.id = types.StringValue(declaration.ID)
	for _, f := range ageRatingFields {
		raw := declaration.Attributes[f.api]
		switch v := raw.(type) {
		case bool:
			m.values[f.attribute] = types.BoolValue(v)
		case string:
			m.values[f.attribute] = stringOrNull(v)
		default:
			if f.kind == ageRatingBool {
				m.values[f.attribute] = types.BoolNull()
			} else {
				m.values[f.attribute] = types.StringNull()
			}
		}
	}
}

// ageRatingChanges lists the attributes of plan that differ from current,
// keyed by their API names. An attribute the plan leaves unknown or null is
// not managed, except a text attribute, which is cleared when it is null.
func ageRatingChanges(plan, current ageRatingDeclarationModel) map[string]any {
	changes := map[string]any{}
	for _, f := range ageRatingFields {
		planned, now := plan.values[f.attribute], current.values[f.attribute]
		if planned.IsUnknown() || planned.Equal(now) {
			continue
		}
		switch v := planned.(type) {
		case types.Bool:
			if !v.IsNull() {
				changes[f.api] = v.ValueBool()
			}
		case types.String:
			switch {
			case !v.IsNull():
				changes[f.api] = v.ValueString()
			case f.kind == ageRatingText:
				changes[f.api] = nil
			}
		}
	}
	return changes
}

func (r *ageRatingDeclarationResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_age_rating_declaration"
}

func (r *ageRatingDeclarationResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	attributes := map[string]schema.Attribute{
		"id": schema.StringAttribute{
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			MarkdownDescription: "The ID of the age rating declaration, as assigned by App Store Connect.",
		},
		"app_id": schema.StringAttribute{
			Required:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
			MarkdownDescription: "The App Store Connect ID of the app. The declaration of its editable app info is the one managed.",
		},
		"app_info_id": schema.StringAttribute{
			Computed:            true,
			PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			MarkdownDescription: "The ID of the app info the declaration belongs to. Read only.",
		},
	}
	for _, f := range ageRatingFields {
		switch f.kind {
		case ageRatingBool:
			attributes[f.attribute] = schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
				MarkdownDescription: f.description + " Left out, it keeps the value App Store Connect has.",
			}
		case ageRatingEnum:
			attributes[f.attribute] = schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:          []validator.String{stringvalidator.OneOf(f.values...)},
				MarkdownDescription: f.description + " One of `" + strings.Join(f.values, "`, `") + "`. Left out, it keeps the value App Store Connect has.",
			}
		case ageRatingText:
			attributes[f.attribute] = schema.StringAttribute{
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: f.description + " Authoritative: left out, it is cleared in App Store Connect.",
			}
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the age rating questionnaire answers of an app: the content descriptions and feature flags App Store Connect turns into the app's age rating.

The declaration belongs to the app's editable app info. ` + editableAppInfoRule + `

Every app info has exactly one declaration, and App Store Connect has no operation to create or delete it, or to read it by its own ID. The provider reads it through its app info, and creating this resource updates the existing declaration to the configuration. Destroying the resource only removes it from Terraform state: the answers stay in App Store Connect as they were, and nothing is reset.

Most attributes are optional and computed. App Store Connect always holds an answer for them and cannot clear one, so an attribute left out of the configuration keeps the value App Store Connect has, and only an attribute you set is managed and shown as drift. ` + "`grac_rating_classification_number`" + ` and ` + "`developer_age_rating_info_url`" + ` are nullable in the API and authoritative: left out, they are cleared. The deprecated ` + "`ageRatingOverride`" + ` attribute is not exposed; use ` + "`age_rating_override_v2`" + `.

The resource stores the ID of the app info it resolved when it was created or imported and keeps managing that one. Once App Store Connect replaces it, replace the resource (` + "`terraform apply -replace`" + `) to manage the new editable app info; this is safe, since destroying the resource changes nothing.`,
		Attributes: attributes,
	}
}

func (r *ageRatingDeclarationResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *ageRatingDeclarationResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan, diags := loadAgeRatingModel(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	appID := plan.appID.ValueString()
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
	declaration, err := r.client.getAgeRatingDeclarationForAppInfo(ctx, info.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the age rating declaration of app info %s: %s", info.ID, err))
		return
	}

	plan.id = types.StringValue(declaration.ID)
	plan.appInfoID = types.StringValue(info.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), plan.appID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_info_id"), plan.appInfoID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current := ageRatingDeclarationModel{values: map[string]attr.Value{}}
	applyAgeRatingDeclaration(&current, declaration)
	if changes := ageRatingChanges(plan, current); len(changes) > 0 {
		if err := r.client.updateAgeRatingDeclaration(ctx, declaration.ID, changes); err != nil {
			appendAgeRatingDeclarationError(&resp.Diagnostics, "Unable to update age rating declaration", err)
			return
		}
		declaration, err = r.client.getAgeRatingDeclarationForAppInfo(ctx, info.ID)
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the age rating declaration of app info %s after updating it: %s", info.ID, err))
			return
		}
	}

	applyAgeRatingDeclaration(&plan, declaration)
	resp.Diagnostics.Append(plan.store(ctx, &resp.State)...)
}

func (r *ageRatingDeclarationResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state, diags := loadAgeRatingModel(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	declaration, err := r.client.getAgeRatingDeclarationForAppInfo(ctx, state.appInfoID.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read age rating declaration: %s", err))
		return
	}

	applyAgeRatingDeclaration(&state, declaration)
	resp.Diagnostics.Append(state.store(ctx, &resp.State)...)
}

func (r *ageRatingDeclarationResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan, diags := loadAgeRatingModel(ctx, req.Plan)
	resp.Diagnostics.Append(diags...)
	state, diags := loadAgeRatingModel(ctx, req.State)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if changes := ageRatingChanges(plan, state); len(changes) > 0 {
		if err := r.client.updateAgeRatingDeclaration(ctx, plan.id.ValueString(), changes); err != nil {
			appendAgeRatingDeclarationError(&resp.Diagnostics, "Unable to update age rating declaration", err)
			return
		}
		declaration, err := r.client.getAgeRatingDeclarationForAppInfo(ctx, plan.appInfoID.ValueString())
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the age rating declaration after updating it: %s", err))
			return
		}
		applyAgeRatingDeclaration(&plan, declaration)
	}
	resp.Diagnostics.Append(plan.store(ctx, &resp.State)...)
}

// Delete only forgets the declaration: App Store Connect has no delete operation.
func (r *ageRatingDeclarationResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the app, which resolves to the declaration of
// its editable app info, and also accepts the ID of an app info: an ID that
// is no app is tried as an app info. The ID of a declaration itself cannot be
// used, since the API cannot read a declaration by its ID.
func (r *ageRatingDeclarationResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the app or of its app info")
		return
	}
	info, err := r.client.findEditableAppInfo(ctx, req.ID)
	if err != nil && isNotFound(err) {
		var byID *appInfoResource
		if byID, err = r.client.getAppInfo(ctx, req.ID); err == nil {
			info = byID
		}
	}
	if err != nil {
		switch {
		case isAppInfoSelectionError(err):
			appendAppInfoSelectionError(&resp.Diagnostics, req.ID, err)
		case isNotFound(err):
			resp.Diagnostics.AddError("App Info Not Found", fmt.Sprintf("App Store Connect has neither an app nor an app info with the ID %q: %s", req.ID, err))
		default:
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the app info %s: %s", req.ID, err))
		}
		return
	}
	declaration, err := r.client.getAgeRatingDeclarationForAppInfo(ctx, info.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the age rating declaration of app info %s: %s", info.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), declaration.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_info_id"), info.ID)...)
	if app := info.Relationships.App.Data; app != nil {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), app.ID)...)
	}
}

func ageRatingAttributePointers() map[string]string {
	pointers := map[string]string{}
	for _, f := range ageRatingFields {
		pointers["/data/attributes/"+f.api] = f.attribute
	}
	return pointers
}

func appendAgeRatingDeclarationError(diags *diag.Diagnostics, summary string, err error) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	pointers := ageRatingAttributePointers()
	for _, d := range rejected {
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := pointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "Age Rating Declaration Rejected", detail)
				continue
			}
		}
		diags.AddError("Age Rating Declaration Rejected", detail)
	}
}
