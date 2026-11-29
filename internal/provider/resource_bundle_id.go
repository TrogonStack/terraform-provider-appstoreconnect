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
	_ resource.Resource                = &bundleIDResourceImpl{}
	_ resource.ResourceWithImportState = &bundleIDResourceImpl{}
)

func newBundleID() resource.Resource { return &bundleIDResourceImpl{} }

type bundleIDResourceImpl struct {
	client *apiClient
}

type bundleIDResourceModel struct {
	Id         types.String `tfsdk:"id"`
	Identifier types.String `tfsdk:"identifier"`
	Name       types.String `tfsdk:"name"`
	Platform   types.String `tfsdk:"platform"`
	SeedId     types.String `tfsdk:"seed_id"`
}

var bundleIDPlatforms = []string{"IOS", "MAC_OS", "UNIVERSAL"}

func (r *bundleIDResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bundle_id"
}

func (r *bundleIDResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages a bundle ID (an App ID) in the Apple Developer account.

Only ` + "`name`" + ` can be updated. App Store Connect only accepts ` + "`identifier`" + `, ` + "`platform`" + ` and ` + "`seed_id`" + ` when the bundle ID is created, so changing any of them replaces the bundle ID.

Deleting a bundle ID removes it from the developer account, together with its capabilities and any provisioning profiles that reference it. Consider ` + "`lifecycle { prevent_destroy = true }`" + ` on bundle IDs that ship apps.

Creating a bundle ID is never retried, because App Store Connect can fail after it has already created the bundle ID. When a create fails with a server or network error, the provider looks for a bundle ID with exactly the configured identifier, name and platform and adopts it if one exists.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"identifier": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{bundleIdentifierValidator{}},
				MarkdownDescription: "The bundle identifier, e.g. `com.example.app`. Changing it replaces the bundle ID.",
			},
			"name": schema.StringAttribute{
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The name of the bundle ID, shown in the developer account.",
			},
			"platform": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(bundleIDPlatforms...)},
				MarkdownDescription: "The platform of the bundle ID: `IOS`, `MAC_OS` or `UNIVERSAL`. Changing it replaces the bundle ID.",
			},
			"seed_id": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()},
				MarkdownDescription: "The seed ID (App ID prefix) of the bundle ID. When unset, App Store Connect assigns it. Changing it replaces the bundle ID.",
			},
		},
	}
}

func (r *bundleIDResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *bundleIDResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bundleIDResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	attributes := bundleIDCreateAttributes{
		Name:       plan.Name.ValueString(),
		Platform:   plan.Platform.ValueString(),
		Identifier: plan.Identifier.ValueString(),
	}
	if !plan.SeedId.IsNull() && !plan.SeedId.IsUnknown() {
		seedID := plan.SeedId.ValueString()
		attributes.SeedID = &seedID
	}
	created, err := r.client.createBundleID(ctx, attributes)
	if err != nil && createOutcomeUnknown(err) {
		if adopted := r.adoptBundleID(ctx, attributes); adopted != nil {
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendBundleIDError(&resp.Diagnostics, "Unable to create bundle ID", err, plan)
		return
	}

	applyBundleID(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// adoptBundleID returns the bundle ID a failed create may have persisted, or
// nil when no bundle ID matches the requested attributes exactly.
func (r *bundleIDResourceImpl) adoptBundleID(ctx context.Context, want bundleIDCreateAttributes) *bundleIDResource {
	matches, err := r.client.findBundleIDsByIdentifier(ctx, want.Identifier)
	if err != nil || len(matches) != 1 {
		return nil
	}
	found := matches[0]
	if found.Attributes.Name != want.Name || found.Attributes.Platform != want.Platform {
		return nil
	}
	if want.SeedID != nil && found.Attributes.SeedID != *want.SeedID {
		return nil
	}
	return &found
}

func (r *bundleIDResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bundleIDResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bundleID, err := r.client.getBundleID(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read bundle ID: %s", err))
		return
	}

	applyBundleID(&state, bundleID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *bundleIDResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan bundleIDResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	bundleID, err := r.client.updateBundleID(ctx, plan.Id.ValueString(), bundleIDUpdateAttributes{Name: &name})
	if err != nil {
		appendBundleIDError(&resp.Diagnostics, "Unable to update bundle ID", err, plan)
		return
	}

	applyBundleID(&plan, bundleID)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *bundleIDResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bundleIDResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteBundleID(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete bundle ID: %s", err))
	}
}

func (r *bundleIDResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

var bundleIDAttributePointers = map[string]string{
	"/data/attributes/identifier": "identifier",
	"/data/attributes/name":       "name",
	"/data/attributes/platform":   "platform",
	"/data/attributes/seedId":     "seed_id",
}

func appendBundleIDError(diags *diag.Diagnostics, summary string, err error, plan bundleIDResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			diags.AddAttributeError(path.Root("identifier"), "Bundle Identifier Already Taken",
				fmt.Sprintf("%s: a bundle ID with identifier %q already exists (%s). To manage it with Terraform, import it by its App Store Connect ID instead: terraform import <address> <id>",
					summary, plan.Identifier.ValueString(), d.Code))
			continue
		}
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := bundleIDAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "Bundle ID Rejected", detail)
				continue
			}
		}
		diags.AddError("Bundle ID Rejected", detail)
	}
}

func applyBundleID(model *bundleIDResourceModel, bundleID *bundleIDResource) {
	a := bundleID.Attributes
	model.Id = types.StringValue(bundleID.ID)
	model.Identifier = types.StringValue(a.Identifier)
	model.Name = types.StringValue(a.Name)
	model.Platform = types.StringValue(a.Platform)
	model.SeedId = stringOrNull(a.SeedID)
}
