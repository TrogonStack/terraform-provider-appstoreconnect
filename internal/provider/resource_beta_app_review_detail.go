package provider

import (
	"context"
	"fmt"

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
	_ resource.Resource                = &betaAppReviewDetailResourceImpl{}
	_ resource.ResourceWithImportState = &betaAppReviewDetailResourceImpl{}
)

func newBetaAppReviewDetail() resource.Resource { return &betaAppReviewDetailResourceImpl{} }

type betaAppReviewDetailResourceImpl struct {
	client *apiClient
}

type betaAppReviewDetailResourceModel struct {
	Id                  types.String `tfsdk:"id"`
	AppId               types.String `tfsdk:"app_id"`
	ContactFirstName    types.String `tfsdk:"contact_first_name"`
	ContactLastName     types.String `tfsdk:"contact_last_name"`
	ContactPhone        types.String `tfsdk:"contact_phone"`
	ContactEmail        types.String `tfsdk:"contact_email"`
	DemoAccountName     types.String `tfsdk:"demo_account_name"`
	DemoAccountPassword types.String `tfsdk:"demo_account_password"`
	DemoAccountRequired types.Bool   `tfsdk:"demo_account_required"`
	Notes               types.String `tfsdk:"notes"`
}

func (r *betaAppReviewDetailResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_beta_app_review_detail"
}

func (r *betaAppReviewDetailResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the Beta App Review contact and sign-in details of an app: who App Review contacts, the demo account it signs in with, and the review notes.

Every app has exactly one such detail, and App Store Connect has no operation to create or delete it. Creating this resource reads the app's existing detail and updates it to the configuration. Destroying it only removes it from Terraform state: the values stay in App Store Connect as they were, and nothing is reset. Changing ` + "`app_id`" + ` removes the old state entry, leaving the previous app's detail untouched, and configures the new app's detail.

Optional string attributes are authoritative: an attribute left out of the configuration is cleared in App Store Connect, and a value changed outside Terraform shows up as a diff. An empty string is rejected at plan time, so leave an attribute out to have it empty.

` + "`demo_account_password`" + ` is sensitive. The App Store Connect API lists the password among the attributes it can return, but does not say whether it does. When a read returns it, the provider tracks it and reports drift; when a read omits it, the provider keeps the value already in state, so the configured password never shows as a perpetual diff, at the cost of not detecting an out-of-band change to it. The password is stored in Terraform state, as with any sensitive attribute.`,
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "The ID of the Beta App Review detail, as assigned by App Store Connect. The API does not state that it equals the app ID, so it is read from the app rather than assumed.",
			},
			"app_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				MarkdownDescription: "The App Store Connect ID of the app the detail belongs to.",
			},
			"contact_first_name": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The first name of the person App Review contacts.",
			},
			"contact_last_name": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The last name of the person App Review contacts.",
			},
			"contact_phone": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The phone number of the person App Review contacts.",
			},
			"contact_email": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The email address of the person App Review contacts.",
			},
			"demo_account_name": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "The user name of the demo account App Review signs in with.",
			},
			"demo_account_password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				Validators:          nonEmpty,
				MarkdownDescription: "The password of the demo account App Review signs in with.",
			},
			"demo_account_required": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether App Review needs the demo account to sign in. Defaults to `false`.",
			},
			"notes": schema.StringAttribute{
				Optional:            true,
				Validators:          nonEmpty,
				MarkdownDescription: "Notes for App Review.",
			},
		},
	}
}

func (r *betaAppReviewDetailResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// betaAppReviewDetailChanges lists the attributes of plan that differ from
// current, keyed by their API names.
func betaAppReviewDetailChanges(plan, current betaAppReviewDetailResourceModel) betaAppReviewDetailUpdateAttributes {
	changes := betaAppReviewDetailUpdateAttributes{}
	changedAny(changes, "contactFirstName", plan.ContactFirstName, current.ContactFirstName)
	changedAny(changes, "contactLastName", plan.ContactLastName, current.ContactLastName)
	changedAny(changes, "contactPhone", plan.ContactPhone, current.ContactPhone)
	changedAny(changes, "contactEmail", plan.ContactEmail, current.ContactEmail)
	changedAny(changes, "demoAccountName", plan.DemoAccountName, current.DemoAccountName)
	changedAny(changes, "demoAccountPassword", plan.DemoAccountPassword, current.DemoAccountPassword)
	changedAny(changes, "notes", plan.Notes, current.Notes)
	if !plan.DemoAccountRequired.Equal(current.DemoAccountRequired) {
		changes["demoAccountRequired"] = plan.DemoAccountRequired.ValueBool()
	}
	return changes
}

func (r *betaAppReviewDetailResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan betaAppReviewDetailResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	existing, err := r.client.getBetaAppReviewDetailForApp(ctx, plan.AppId.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("app_id"), "Beta App Review Detail Not Found",
				fmt.Sprintf("App Store Connect has no Beta App Review detail for app %q. Check the app ID. The detail cannot be created, only updated: %s", plan.AppId.ValueString(), err))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the beta app review detail of app %s: %s", plan.AppId.ValueString(), err))
		return
	}

	plan.Id = types.StringValue(existing.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var current betaAppReviewDetailResourceModel
	applyBetaAppReviewDetail(&current, existing)
	detail := existing
	if changes := betaAppReviewDetailChanges(plan, current); len(changes) > 0 {
		detail, err = r.client.updateBetaAppReviewDetail(ctx, existing.ID, changes)
		if err != nil {
			appendBetaAppReviewDetailError(&resp.Diagnostics, "Unable to update beta app review detail", err)
			return
		}
	}

	applyBetaAppReviewDetail(&plan, detail)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *betaAppReviewDetailResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state betaAppReviewDetailResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	detail, err := r.client.getBetaAppReviewDetail(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read beta app review detail: %s", err))
		return
	}

	applyBetaAppReviewDetail(&state, detail)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *betaAppReviewDetailResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state betaAppReviewDetailResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if changes := betaAppReviewDetailChanges(plan, state); len(changes) > 0 {
		detail, err := r.client.updateBetaAppReviewDetail(ctx, plan.Id.ValueString(), changes)
		if err != nil {
			appendBetaAppReviewDetailError(&resp.Diagnostics, "Unable to update beta app review detail", err)
			return
		}
		applyBetaAppReviewDetail(&plan, detail)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete only forgets the detail: App Store Connect has no delete operation.
func (r *betaAppReviewDetailResourceImpl) Delete(_ context.Context, _ resource.DeleteRequest, _ *resource.DeleteResponse) {
}

// ImportState takes the ID of the app, the natural key, and also accepts the
// ID of the detail itself: an ID that is no app is tried as a detail.
func (r *betaAppReviewDetailResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected the ID of the app or of its beta app review detail")
		return
	}
	detail, err := r.client.getBetaAppReviewDetailForApp(ctx, req.ID)
	if err != nil && isNotFound(err) {
		var byID *betaAppReviewDetailResource
		if byID, err = r.client.getBetaAppReviewDetail(ctx, req.ID); err == nil {
			detail = byID
		}
	}
	if err != nil {
		if isNotFound(err) {
			resp.Diagnostics.AddError("Beta App Review Detail Not Found", fmt.Sprintf("App Store Connect has neither an app nor a Beta App Review detail with the ID %q: %s", req.ID, err))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the beta app review detail %s: %s", req.ID, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), detail.ID)...)
	if app := detail.Relationships.App.Data; app != nil {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("app_id"), app.ID)...)
	}
}

var betaAppReviewDetailAttributePointers = map[string]string{
	"/data/attributes/contactFirstName":    "contact_first_name",
	"/data/attributes/contactLastName":     "contact_last_name",
	"/data/attributes/contactPhone":        "contact_phone",
	"/data/attributes/contactEmail":        "contact_email",
	"/data/attributes/demoAccountName":     "demo_account_name",
	"/data/attributes/demoAccountPassword": "demo_account_password",
	"/data/attributes/demoAccountRequired": "demo_account_required",
	"/data/attributes/notes":               "notes",
}

func appendBetaAppReviewDetailError(diags *diag.Diagnostics, summary string, err error) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := betaAppReviewDetailAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "Beta App Review Detail Rejected", detail)
				continue
			}
		}
		diags.AddError("Beta App Review Detail Rejected", detail)
	}
}

// applyBetaAppReviewDetail copies a response into the model. The password is
// only taken when the API returns one, otherwise the model keeps its value.
func applyBetaAppReviewDetail(model *betaAppReviewDetailResourceModel, detail *betaAppReviewDetailResource) {
	a := detail.Attributes
	model.Id = types.StringValue(detail.ID)
	if app := detail.Relationships.App.Data; app != nil {
		model.AppId = types.StringValue(app.ID)
	}
	model.ContactFirstName = stringOrNull(a.ContactFirstName)
	model.ContactLastName = stringOrNull(a.ContactLastName)
	model.ContactPhone = stringOrNull(a.ContactPhone)
	model.ContactEmail = stringOrNull(a.ContactEmail)
	model.DemoAccountName = stringOrNull(a.DemoAccountName)
	if a.DemoAccountPassword != "" {
		model.DemoAccountPassword = types.StringValue(a.DemoAccountPassword)
	}
	model.DemoAccountRequired = types.BoolValue(a.DemoAccountRequired)
	model.Notes = stringOrNull(a.Notes)
}
