package provider

import (
	"context"
	"fmt"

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
	_ resource.Resource                = &appInfoResourceImpl{}
	_ resource.ResourceWithImportState = &appInfoResourceImpl{}
)

func newAppInfo() resource.Resource { return &appInfoResourceImpl{} }

type appInfoResourceImpl struct {
	client *apiClient
}

type appInfoResourceModel struct {
	Id                      types.String `tfsdk:"id"`
	AppId                   types.String `tfsdk:"app_id"`
	State                   types.String `tfsdk:"state"`
	PrimaryCategory         types.String `tfsdk:"primary_category"`
	PrimarySubcategoryOne   types.String `tfsdk:"primary_subcategory_one"`
	PrimarySubcategoryTwo   types.String `tfsdk:"primary_subcategory_two"`
	SecondaryCategory       types.String `tfsdk:"secondary_category"`
	SecondarySubcategoryOne types.String `tfsdk:"secondary_subcategory_one"`
	SecondarySubcategoryTwo types.String `tfsdk:"secondary_subcategory_two"`
}

// categories returns the model's category attributes keyed by the API's
// relationship names.
func (m *appInfoResourceModel) categories() map[string]*types.String {
	return map[string]*types.String{
		"primaryCategory":         &m.PrimaryCategory,
		"primarySubcategoryOne":   &m.PrimarySubcategoryOne,
		"primarySubcategoryTwo":   &m.PrimarySubcategoryTwo,
		"secondaryCategory":       &m.SecondaryCategory,
		"secondarySubcategoryOne": &m.SecondarySubcategoryOne,
		"secondarySubcategoryTwo": &m.SecondarySubcategoryTwo,
	}
}

func (r *appInfoResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_app_info"
}

const editableAppInfoRule = `An app can have more than one app info: the live one and one being edited for the next version. App Store Connect has no field that marks one as the editable one; the provider judges by each app info's ` + "`state`" + ` attribute and treats the one whose state is ` + "`PREPARE_FOR_SUBMISSION`, `DEVELOPER_REJECTED`, `REJECTED` or `READY_FOR_REVIEW`" + ` as editable. When none or more than one is in such a state, the provider fails instead of guessing.`

func (r *appInfoResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	category := func(description string) schema.StringAttribute {
		return schema.StringAttribute{
			Optional:            true,
			Validators:          nonEmpty,
			MarkdownDescription: description,
		}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the categories of an app's editable app info: the primary and secondary category and their subcategories, as App Store Connect shows them on the app's App Information page.

` + editableAppInfoRule + `

The resource stores the ID of the app info it resolved when it was created or imported and keeps managing that one. Once App Store Connect replaces it, for instance when its version is released and a new one is being prepared, edits are rejected by App Store Connect. Replace the resource (` + "`terraform apply -replace`" + `) to manage the new editable app info; this is safe, since destroying the resource changes nothing.

Categories are given by their App Store Connect category ID, such as ` + "`GAMES`" + ` or ` + "`UTILITIES`" + `. The API does not list the accepted values on these relationships and rejects one it does not know. Category attributes are authoritative: one left out of the configuration is cleared in App Store Connect, and a value changed outside Terraform shows up as a diff. An empty string is rejected at plan time, so leave an attribute out to have it empty.

App Store Connect has no operation to create or delete an app info, and this resource manages nothing else of it: the age rating and the localized texts have their own resources. Destroying the resource only removes it from Terraform state, and the categories stay as they were.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the app info, as assigned by App Store Connect.",
			},
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				MarkdownDescription: "The App Store Connect ID of the app. Its editable app info is the one managed.",
			},
			"state": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The state of the app info as App Store Connect reports it, such as `PREPARE_FOR_SUBMISSION`. Read only.",
			},
			"primary_category":          category("The ID of the app's primary category, such as `GAMES` or `UTILITIES`."),
			"primary_subcategory_one":   category("The ID of the first subcategory of the primary category, such as `GAMES_ACTION`."),
			"primary_subcategory_two":   category("The ID of the second subcategory of the primary category."),
			"secondary_category":        category("The ID of the app's secondary category."),
			"secondary_subcategory_one": category("The ID of the first subcategory of the secondary category."),
			"secondary_subcategory_two": category("The ID of the second subcategory of the secondary category."),
		},
	}
}

func (r *appInfoResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// appInfoCategoryChanges lists the categories of plan that differ from
// current, keyed by their API relationship names. An empty value clears one.
func appInfoCategoryChanges(plan, current *appInfoResourceModel) appInfoChanges {
	changes := appInfoChanges{}
	currentCategories := current.categories()
	for name, planned := range plan.categories() {
		if planned.Equal(*currentCategories[name]) {
			continue
		}
		changes[name] = planned.ValueString()
	}
	return changes
}

func applyAppInfo(model *appInfoResourceModel, info *appInfoResource) {
	model.Id = types.StringValue(info.ID)
	if app := info.Relationships.App.Data; app != nil {
		model.AppId = types.StringValue(app.ID)
	}
	model.State = stringOrNull(info.Attributes.State)
	for name, target := range model.categories() {
		*target = stringOrNull(info.Relationships.category(name))
	}
}

func appendAppInfoSelectionError(diags *diag.Diagnostics, appID string, err error) {
	diags.AddAttributeError(path.Root("app_id"), "No Editable App Info", fmt.Sprintf("Unable to choose the app info of app %s to manage: %s", appID, err))
}

func (r *appInfoResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan appInfoResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	existing, err := r.client.findEditableAppInfo(ctx, plan.AppId.ValueString())
	if err != nil {
		if isAppInfoSelectionError(err) {
			appendAppInfoSelectionError(&resp.Diagnostics, plan.AppId.ValueString(), err)
			return
		}
		if isNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("app_id"), "App Not Found", fmt.Sprintf("App Store Connect has no app %q: %s", plan.AppId.ValueString(), err))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the app infos of app %s: %s", plan.AppId.ValueString(), err))
		return
	}

	plan.Id = types.StringValue(existing.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var current appInfoResourceModel
	applyAppInfo(&current, existing)
	if changes := appInfoCategoryChanges(&plan, &current); len(changes) > 0 {
		if err := r.client.updateAppInfo(ctx, existing.ID, changes); err != nil {
			appendAppInfoError(&resp.Diagnostics, "Unable to update app info", err)
			return
		}
		id := existing.ID
		existing, err = r.client.getAppInfo(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app info %s after updating it: %s", id, err))
			return
		}
		existing.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: plan.AppId.ValueString()}
	}

	applyAppInfo(&plan, existing)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *appInfoResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state appInfoResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	info, err := r.client.getAppInfo(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app info: %s", err))
		return
	}

	applyAppInfo(&state, info)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *appInfoResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state appInfoResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if changes := appInfoCategoryChanges(&plan, &state); len(changes) > 0 {
		id := plan.Id.ValueString()
		if err := r.client.updateAppInfo(ctx, id, changes); err != nil {
			appendAppInfoError(&resp.Diagnostics, "Unable to update app info", err)
			return
		}
		info, err := r.client.getAppInfo(ctx, id)
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read app info %s after updating it: %s", id, err))
			return
		}
		applyAppInfo(&plan, info)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the app info: App Store Connect has no delete operation.
func (r *appInfoResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the app, which resolves to its editable app
// info, and also accepts the ID of an app info itself: an ID that is no app
// is tried as an app info.
func (r *appInfoResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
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
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), info.ID)...)
	if app := info.Relationships.App.Data; app != nil {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), app.ID)...)
	}
}

var appInfoRelationshipPointers = map[string]string{
	"/data/relationships/primaryCategory":         "primary_category",
	"/data/relationships/primarySubcategoryOne":   "primary_subcategory_one",
	"/data/relationships/primarySubcategoryTwo":   "primary_subcategory_two",
	"/data/relationships/secondaryCategory":       "secondary_category",
	"/data/relationships/secondarySubcategoryOne": "secondary_subcategory_one",
	"/data/relationships/secondarySubcategoryTwo": "secondary_subcategory_two",
}

func appendAppInfoError(diags *diag.Diagnostics, summary string, err error) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := appInfoRelationshipPointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "App Info Rejected", detail)
				continue
			}
		}
		diags.AddError("App Info Rejected", detail)
	}
}
