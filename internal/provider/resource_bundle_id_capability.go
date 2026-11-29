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
	_ resource.Resource                = &bundleIDCapabilityResourceImpl{}
	_ resource.ResourceWithImportState = &bundleIDCapabilityResourceImpl{}
)

func newBundleIDCapability() resource.Resource { return &bundleIDCapabilityResourceImpl{} }

type bundleIDCapabilityResourceImpl struct {
	client *apiClient
}

type capabilityOptionModel struct {
	Key     types.String `tfsdk:"key"`
	Enabled types.Bool   `tfsdk:"enabled"`
}

type capabilitySettingModel struct {
	Key     types.String            `tfsdk:"key"`
	Options []capabilityOptionModel `tfsdk:"options"`
}

type bundleIDCapabilityResourceModel struct {
	Id             types.String             `tfsdk:"id"`
	BundleIdId     types.String             `tfsdk:"bundle_id_id"`
	CapabilityType types.String             `tfsdk:"capability_type"`
	Settings       []capabilitySettingModel `tfsdk:"settings"`
}

// Enumerations copied from the CapabilityType, CapabilitySetting and
// CapabilityOption schemas of the App Store Connect OpenAPI specification.
var (
	capabilityTypes = []string{
		"ICLOUD", "IN_APP_PURCHASE", "GAME_CENTER", "PUSH_NOTIFICATIONS", "WALLET", "INTER_APP_AUDIO", "MAPS",
		"ASSOCIATED_DOMAINS", "PERSONAL_VPN", "APP_GROUPS", "HEALTHKIT", "HOMEKIT", "WIRELESS_ACCESSORY_CONFIGURATION",
		"APPLE_PAY", "DATA_PROTECTION", "SIRIKIT", "NETWORK_EXTENSIONS", "MULTIPATH", "HOT_SPOT", "NFC_TAG_READING",
		"CLASSKIT", "AUTOFILL_CREDENTIAL_PROVIDER", "ACCESS_WIFI_INFORMATION", "NETWORK_CUSTOM_PROTOCOL",
		"COREMEDIA_HLS_LOW_LATENCY", "SYSTEM_EXTENSION_INSTALL", "USER_MANAGEMENT", "APPLE_ID_AUTH",
	}
	capabilitySettingKeys = []string{"ICLOUD_VERSION", "DATA_PROTECTION_PERMISSION_LEVEL", "APPLE_ID_AUTH_APP_CONSENT"}
	capabilityOptionKeys  = []string{"XCODE_5", "XCODE_6", "COMPLETE_PROTECTION", "PROTECTED_UNLESS_OPEN", "PROTECTED_UNTIL_FIRST_USER_AUTH", "PRIMARY_APP_CONSENT"}
)

func (r *bundleIDCapabilityResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_bundle_id_capability"
}

func (r *bundleIDCapabilityResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Enables a capability on a bundle ID.

Changing ` + "`bundle_id_id`" + ` or ` + "`capability_type`" + ` replaces the capability. Only ` + "`settings`" + ` can be updated in place. Destroying the resource disables the capability on the bundle ID.

The API can only enable the capability types listed for ` + "`capability_type`" + `. Capabilities that need more configuration than a type and its settings are enabled, but not configured, by this resource:

- ` + "`APP_GROUPS`" + ` turns the capability on. The API has no operation to associate specific App Groups with the bundle ID, so that association has to be made in the Apple Developer portal.
- Capabilities that are not in the ` + "`capability_type`" + ` list, such as Communication Notifications, cannot be enabled through the API at all.

The API has no operation to read a single capability, so the provider reads it by listing the capabilities of the bundle ID.

Only the ` + "`settings`" + ` and options named in the configuration are tracked. Settings the API reports for the capability that the configuration does not mention are ignored, and removing ` + "`settings`" + ` from the configuration stops Terraform from managing them without changing them in App Store Connect. The OpenAPI specification does not say which capability types accept which settings, so App Store Connect is the judge of that.

Enabling a capability is never retried, because App Store Connect can fail after it has already enabled the capability. When it fails with a server or network error, the provider looks for the capability on the bundle ID and adopts it if it exists.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"bundle_id_id": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				MarkdownDescription: "The App Store Connect ID of the bundle ID (`appstoreconnect_bundle_id.id`) to enable the capability on. Changing it replaces the capability.",
			},
			"capability_type": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(capabilityTypes...)},
				MarkdownDescription: "The capability to enable, one of: `" + strings.Join(capabilityTypes, "`, `") + "`. Changing it replaces the capability.",
			},
			"settings": schema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Settings of the capability. Leave unset to keep the defaults App Store Connect assigns.",
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"key": schema.StringAttribute{
							Required:            true,
							Validators:          []validator.String{stringvalidator.OneOf(capabilitySettingKeys...)},
							MarkdownDescription: "The setting, one of: `" + strings.Join(capabilitySettingKeys, "`, `") + "`.",
						},
						"options": schema.ListNestedAttribute{
							Optional:            true,
							MarkdownDescription: "The options of the setting to configure.",
							NestedObject: schema.NestedAttributeObject{
								Attributes: map[string]schema.Attribute{
									"key": schema.StringAttribute{
										Required:            true,
										Validators:          []validator.String{stringvalidator.OneOf(capabilityOptionKeys...)},
										MarkdownDescription: "The option, one of: `" + strings.Join(capabilityOptionKeys, "`, `") + "`.",
									},
									"enabled": schema.BoolAttribute{
										Required:            true,
										MarkdownDescription: "Whether the option is enabled.",
									},
								},
							},
						},
					},
				},
			},
		},
	}
}

func (r *bundleIDCapabilityResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *bundleIDCapabilityResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan bundleIDCapabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	bundleIDID := plan.BundleIdId.ValueString()
	capabilityType := plan.CapabilityType.ValueString()
	created, err := r.client.createBundleIDCapability(ctx, bundleIDID, bundleIDCapabilityCreateAttributes{
		CapabilityType: capabilityType,
		Settings:       settingsRequest(plan.Settings),
	})
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findBundleIDCapabilityByType(ctx, bundleIDID, capabilityType); lookupErr == nil && adopted != nil {
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendBundleIDCapabilityError(&resp.Diagnostics, "Unable to enable capability", err, plan)
		return
	}

	applyBundleIDCapability(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *bundleIDCapabilityResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state bundleIDCapabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	capabilities, err := r.client.listBundleIDCapabilities(ctx, state.BundleIdId.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read capability: %s", err))
		return
	}
	for i := range capabilities {
		if capabilities[i].ID == state.Id.ValueString() {
			applyBundleIDCapability(&state, &capabilities[i])
			resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
			return
		}
	}
	resp.State.RemoveResource(ctx)
}

func (r *bundleIDCapabilityResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan bundleIDCapabilityResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	settings := settingsRequest(plan.Settings)
	if len(settings) == 0 {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}
	updated, err := r.client.updateBundleIDCapability(ctx, plan.Id.ValueString(), bundleIDCapabilityUpdateAttributes{Settings: settings})
	if err != nil {
		appendBundleIDCapabilityError(&resp.Diagnostics, "Unable to update capability", err, plan)
		return
	}

	applyBundleIDCapability(&plan, updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *bundleIDCapabilityResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state bundleIDCapabilityResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteBundleIDCapability(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to disable capability: %s", err))
	}
}

type bundleIDCapabilityImportID struct {
	bundleIDID     string
	capabilityType string
}

func parseBundleIDCapabilityImportID(raw string) (bundleIDCapabilityImportID, error) {
	bundleIDID, capabilityType, ok := strings.Cut(raw, "/")
	if !ok || bundleIDID == "" || capabilityType == "" {
		return bundleIDCapabilityImportID{}, fmt.Errorf("expected <bundle_id_id>/<capability_type>, got %q", raw)
	}
	for _, known := range capabilityTypes {
		if known == capabilityType {
			return bundleIDCapabilityImportID{bundleIDID: bundleIDID, capabilityType: capabilityType}, nil
		}
	}
	return bundleIDCapabilityImportID{}, fmt.Errorf("%q is not a capability type, expected <bundle_id_id>/<capability_type> with one of %s", capabilityType, strings.Join(capabilityTypes, ", "))
}

func (r *bundleIDCapabilityResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID, err := parseBundleIDCapabilityImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	capability, err := r.client.findBundleIDCapabilityByType(ctx, importID.bundleIDID, importID.capabilityType)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up capability %s of bundle ID %s: %s", importID.capabilityType, importID.bundleIDID, err))
		return
	}
	if capability == nil {
		resp.Diagnostics.AddError("Capability Not Found", fmt.Sprintf("Bundle ID %s has no %s capability enabled.", importID.bundleIDID, importID.capabilityType))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), capability.ID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("bundle_id_id"), importID.bundleIDID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("capability_type"), importID.capabilityType)...)
}

var bundleIDCapabilityAttributePointers = map[string]string{
	"/data/attributes/capabilityType": "capability_type",
	"/data/attributes/settings":       "settings",
	"/data/relationships/bundleId":    "bundle_id_id",
}

func appendBundleIDCapabilityError(diags *diag.Diagnostics, summary string, err error, plan bundleIDCapabilityResourceModel) {
	rejected := entityErrors(err)
	if len(rejected) == 0 {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	for _, d := range rejected {
		if d.hasCode("ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE") {
			diags.AddAttributeError(path.Root("capability_type"), "Capability Already Enabled",
				fmt.Sprintf("%s: bundle ID %s already has the %s capability (%s). To manage it with Terraform, import it instead: terraform import <address> %s/%s",
					summary, plan.BundleIdId.ValueString(), plan.CapabilityType.ValueString(), d.Code, plan.BundleIdId.ValueString(), plan.CapabilityType.ValueString()))
			continue
		}
		detail := fmt.Sprintf("%s: App Store Connect rejected the value (%s): %s", summary, d.Code, d.Detail)
		if d.Source != nil {
			if attribute, ok := bundleIDCapabilityAttributePointers[d.Source.Pointer]; ok {
				diags.AddAttributeError(path.Root(attribute), "Capability Rejected", detail)
				continue
			}
		}
		diags.AddError("Capability Rejected", detail)
	}
}

// settingsRequest converts the configured settings to the request shape, which
// only carries the keys and the enabled flags the configuration controls.
func settingsRequest(settings []capabilitySettingModel) []capabilitySetting {
	if len(settings) == 0 {
		return nil
	}
	out := make([]capabilitySetting, 0, len(settings))
	for _, setting := range settings {
		item := capabilitySetting{Key: setting.Key.ValueString()}
		for _, option := range setting.Options {
			enabled := option.Enabled.ValueBool()
			item.Options = append(item.Options, capabilityOption{Key: option.Key.ValueString(), Enabled: &enabled})
		}
		out = append(out, item)
	}
	return out
}

func applyBundleIDCapability(model *bundleIDCapabilityResourceModel, capability *bundleIDCapabilityResource) {
	model.Id = types.StringValue(capability.ID)
	model.CapabilityType = types.StringValue(capability.Attributes.CapabilityType)
	model.Settings = reconcileSettings(model.Settings, capability.Attributes.Settings)
}

// reconcileSettings refreshes the tracked settings from what the API reports.
// It keeps the shape of the tracked settings, because the API reports every
// setting and option of a capability, including ones the configuration never
// mentions. A tracked setting or option the API no longer reports is dropped,
// so that Terraform plans to restore it.
func reconcileSettings(tracked []capabilitySettingModel, reported []capabilitySetting) []capabilitySettingModel {
	if tracked == nil {
		return nil
	}
	out := make([]capabilitySettingModel, 0, len(tracked))
	for _, setting := range tracked {
		var found *capabilitySetting
		for i := range reported {
			if reported[i].Key == setting.Key.ValueString() {
				found = &reported[i]
				break
			}
		}
		if found == nil {
			continue
		}
		next := capabilitySettingModel{Key: setting.Key}
		if setting.Options != nil {
			next.Options = []capabilityOptionModel{}
		}
		for _, option := range setting.Options {
			for _, candidate := range found.Options {
				if candidate.Key == option.Key.ValueString() && candidate.Enabled != nil {
					next.Options = append(next.Options, capabilityOptionModel{Key: option.Key, Enabled: types.BoolValue(*candidate.Enabled)})
					break
				}
			}
		}
		out = append(out, next)
	}
	return out
}
