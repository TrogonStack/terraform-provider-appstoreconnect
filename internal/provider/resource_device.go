package provider

import (
	"context"
	"fmt"
	"net/http"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &deviceResourceImpl{}
	_ resource.ResourceWithImportState = &deviceResourceImpl{}
)

func newDevice() resource.Resource { return &deviceResourceImpl{} }

type deviceResourceImpl struct {
	client *apiClient
}

type deviceResourceModel struct {
	Id          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Platform    types.String `tfsdk:"platform"`
	UDID        types.String `tfsdk:"udid"`
	Status      types.String `tfsdk:"status"`
	DeviceClass types.String `tfsdk:"device_class"`
	Model       types.String `tfsdk:"model"`
	AddedDate   types.String `tfsdk:"added_date"`
}

var (
	devicePlatforms = []string{"IOS", "MAC_OS", "UNIVERSAL"}
	deviceStatuses  = []string{"ENABLED", "DISABLED"}
)

const deviceStatusDisabled = "DISABLED"

func (r *deviceResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_device"
}

func (r *deviceResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Registers a device, identified by its UDID, with the Apple Developer account.

` + "`name`" + ` and ` + "`status`" + ` can be updated. App Store Connect only accepts ` + "`platform`" + ` and ` + "`udid`" + ` when the device is registered, so changing either registers a new device. The old device is only disabled, never removed, so a change that keeps the same ` + "`udid`" + `, such as a new ` + "`platform`" + `, fails with a conflict: import the existing device and change its ` + "`name`" + ` or ` + "`status`" + ` instead.

**The API has no operation to delete a device, so destroying this resource does not remove it.** Destroy sets the device status to ` + "`DISABLED`" + ` instead and then forgets the device. The device stays registered in the developer account, disabled. Registering the same UDID again, from Terraform or elsewhere, is rejected while the device exists: import it with ` + "`terraform import`" + ` instead.

Registering a device is never retried, because App Store Connect can fail after it has already registered the device. When a register request fails with a server or network error, the provider looks for a device with exactly the configured UDID, name and platform and adopts it if one exists.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"name": schema.StringAttribute{
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The name of the device, shown in the developer account.",
			},
			"platform": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(devicePlatforms...)},
				MarkdownDescription: "The platform of the device: `IOS`, `MAC_OS` or `UNIVERSAL`. Changing it replaces the device.",
			},
			"udid": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The unique device identifier (UDID) of the device. Changing it replaces the device.",
			},
			"status": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				Validators:          []validator.String{stringvalidator.OneOf(deviceStatuses...)},
				MarkdownDescription: "Whether the device is `ENABLED` or `DISABLED`. When unset, the status reported by App Store Connect is kept. Destroying the resource sets it to `DISABLED`.",
			},
			"device_class": computedString("The class of the device, for example `IPHONE`, `IPAD` or `MAC`."),
			"model":        computedString("The model of the device."),
			"added_date":   computedString("The date and time the device was registered, as the timestamp App Store Connect returns, unchanged."),
		},
	}
}

func (r *deviceResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *deviceResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan deviceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	attributes := deviceCreateAttributes{
		Name:     plan.Name.ValueString(),
		Platform: plan.Platform.ValueString(),
		UDID:     plan.UDID.ValueString(),
	}
	created, err := r.client.createDevice(ctx, attributes)
	if err != nil && createOutcomeUnknown(err) {
		if adopted := r.adoptDevice(ctx, attributes); adopted != nil {
			created, err = adopted, nil
		}
	}
	if err != nil {
		if hasStatus(err, http.StatusConflict) {
			resp.Diagnostics.AddError("Device Rejected",
				fmt.Sprintf("Unable to register device: %s\n\nA device with the UDID %q may already be registered. To manage it with Terraform, import it instead: terraform import <address> %s", err, attributes.UDID, attributes.UDID))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to register device: %s", err))
		return
	}

	want := optionalString(plan.Status)
	applyDevice(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	// The register request has no status attribute, so a configured status that
	// differs from the registered device is applied with an update. The state is
	// already saved, so a failure here leaves the device tracked.
	if want != nil && *want != created.Attributes.Status {
		updated, err := r.client.updateDevice(ctx, created.ID, deviceUpdateAttributes{Status: want})
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("The device %s was registered but its status could not be set: %s\n\nTerraform now marks the resource as tainted, and the next apply would replace it and fail to register the same UDID again. To recover, run `terraform untaint <address>` and apply again: the update then sets the status.", created.ID, err))
			return
		}
		applyDevice(&plan, updated)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

// adoptDevice returns the device a failed register request may have persisted,
// or nil when no device matches the requested attributes exactly.
func (r *deviceResourceImpl) adoptDevice(ctx context.Context, want deviceCreateAttributes) *deviceResource {
	found, err := r.client.findDeviceByUDID(ctx, want.UDID)
	if err != nil || found == nil {
		return nil
	}
	if found.Attributes.Name != want.Name || found.Attributes.Platform != want.Platform {
		return nil
	}
	return found
}

func (r *deviceResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state deviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	device, err := r.client.getDevice(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read device: %s", err))
		return
	}

	applyDevice(&state, device)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *deviceResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state deviceResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var attributes deviceUpdateAttributes
	if !plan.Name.Equal(state.Name) {
		attributes.Name = optionalString(plan.Name)
	}
	if !plan.Status.Equal(state.Status) {
		attributes.Status = optionalString(plan.Status)
	}
	device, err := r.client.updateDevice(ctx, plan.Id.ValueString(), attributes)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update device: %s", err))
		return
	}

	applyDevice(&plan, device)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

// Delete disables the device, because the API cannot delete one.
func (r *deviceResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state deviceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	disabled := deviceStatusDisabled
	if _, err := r.client.updateDevice(ctx, state.Id.ValueString(), deviceUpdateAttributes{Status: &disabled}); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to disable device: %s", err))
	}
}

// ImportState accepts the App Store Connect ID of the device or its UDID.
func (r *deviceResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected a device ID or a UDID, got an empty string")
		return
	}
	if _, err := r.client.getDevice(ctx, req.ID); err == nil {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
		return
	} else if !isNotFound(err) {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the device with ID %q: %s", req.ID, err))
		return
	}

	device, err := r.client.findDeviceByUDID(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up the device with UDID %q: %s", req.ID, err))
		return
	}
	if device == nil {
		resp.Diagnostics.AddError("Device Not Found", fmt.Sprintf("The team has no device with the ID or UDID %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), device.ID)...)
}

func applyDevice(model *deviceResourceModel, device *deviceResource) {
	a := device.Attributes
	model.Id = types.StringValue(device.ID)
	model.Name = types.StringValue(a.Name)
	model.Platform = types.StringValue(a.Platform)
	model.UDID = types.StringValue(a.UDID)
	model.Status = stringOrNull(a.Status)
	model.DeviceClass = stringOrNull(a.DeviceClass)
	model.Model = stringOrNull(a.Model)
	model.AddedDate = stringOrNull(a.AddedDate)
}
