package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &certificateResourceImpl{}
	_ resource.ResourceWithImportState = &certificateResourceImpl{}
)

func newCertificate() resource.Resource { return &certificateResourceImpl{} }

type certificateResourceImpl struct {
	client *apiClient
}

type certificateResourceModel struct {
	Id                 types.String `tfsdk:"id"`
	CertificateType    types.String `tfsdk:"certificate_type"`
	CSRContent         types.String `tfsdk:"csr_content"`
	Activated          types.Bool   `tfsdk:"activated"`
	Name               types.String `tfsdk:"name"`
	DisplayName        types.String `tfsdk:"display_name"`
	SerialNumber       types.String `tfsdk:"serial_number"`
	Platform           types.String `tfsdk:"platform"`
	ExpirationDate     types.String `tfsdk:"expiration_date"`
	CertificateContent types.String `tfsdk:"certificate_content"`
}

// certificateTypes omits the Apple Pay, merchant identity and pass type ID types,
// which the API issues against a merchant ID or pass type ID relationship that
// this resource does not set.
var certificateTypes = []string{
	"DEVELOPER_ID_KEXT",
	"DEVELOPER_ID_KEXT_G2",
	"DEVELOPER_ID_APPLICATION",
	"DEVELOPER_ID_APPLICATION_G2",
	"DEVELOPMENT",
	"DISTRIBUTION",
	"IDENTITY_ACCESS",
	"IOS_DEVELOPMENT",
	"IOS_DISTRIBUTION",
	"MAC_APP_DISTRIBUTION",
	"MAC_INSTALLER_DISTRIBUTION",
	"MAC_APP_DEVELOPMENT",
}

func computedString(description string) schema.StringAttribute {
	return schema.StringAttribute{
		Computed:            true,
		PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
		MarkdownDescription: description,
	}
}

func (r *certificateResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_certificate"
}

func (r *certificateResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages a signing certificate in the Apple Developer account, issued from a certificate signing request (CSR) you generate.

The private key never reaches App Store Connect. Generate the key and the CSR yourself, for example with the ` + "`tls_private_key`" + ` and ` + "`tls_cert_request`" + ` resources of the ` + "`hashicorp/tls`" + ` provider, and pass the PEM CSR as ` + "`csr_content`" + `. The issued certificate is returned as ` + "`certificate_content`" + `, a base64 encoded DER certificate.

Only ` + "`activated`" + ` can be updated. App Store Connect only accepts ` + "`certificate_type`" + ` and ` + "`csr_content`" + ` when the certificate is created, so changing either replaces the certificate.

**Destroying this resource deletes the certificate through the API, which revokes it.** Anything signed with it can stop validating, and the revocation cannot be undone. Consider ` + "`lifecycle { prevent_destroy = true }`" + ` on certificates that sign shipped software.

Creating a certificate is never retried, because App Store Connect can fail after it has already issued the certificate. A certificate has no attribute you choose that could identify it afterwards, so the provider does not try to adopt one. When a create fails with a server or network error, check the certificates of the developer account for one that was issued by that attempt and either revoke it or bring it under management with ` + "`terraform import`" + ` using its App Store Connect ID.

Certificate types that belong to a merchant ID or a pass type ID are not supported yet: ` + "`APPLE_PAY`" + `, ` + "`APPLE_PAY_MERCHANT_IDENTITY`" + `, ` + "`APPLE_PAY_PSP_IDENTITY`" + `, ` + "`APPLE_PAY_RSA`" + `, ` + "`PASS_TYPE_ID`" + ` and ` + "`PASS_TYPE_ID_WITH_NFC`" + `. The API describes optional ` + "`merchantId`" + ` and ` + "`passTypeId`" + ` relationships on create, which this resource does not set.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"certificate_type": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.OneOf(certificateTypes...)},
				MarkdownDescription: "The type of certificate, for example `DEVELOPMENT` or `DISTRIBUTION`. Changing it replaces the certificate.",
			},
			"csr_content": schema.StringAttribute{
				Required: true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplaceIf(
					func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
						// App Store Connect never returns the CSR, so an imported
						// certificate has none in state. Adopting the configured
						// value is not a change that needs a new certificate.
						resp.RequiresReplace = !req.StateValue.IsNull()
					},
					"Changing the certificate signing request replaces the certificate, unless the certificate was imported and has no recorded request.",
					"Changing the certificate signing request replaces the certificate, unless the certificate was imported and has no recorded request.",
				)},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
				MarkdownDescription: "The certificate signing request in PEM format. App Store Connect does not return it, so it is not set when the certificate is imported; the configured value is then recorded without replacing the certificate. Changing it replaces the certificate.",
			},
			"activated": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "Whether the certificate is activated. When unset, the value reported by App Store Connect is kept. The API does not report it for every certificate type.",
			},
			"name":                computedString("The name of the certificate."),
			"display_name":        computedString("The display name of the certificate."),
			"serial_number":       computedString("The serial number of the certificate."),
			"platform":            computedString("The platform of the certificate: `IOS`, `MAC_OS` or `UNIVERSAL`."),
			"expiration_date":     computedString("The date and time the certificate expires, as the timestamp App Store Connect returns, unchanged."),
			"certificate_content": computedString("The issued certificate as base64 encoded DER, as returned by App Store Connect."),
		},
	}
}

func (r *certificateResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *certificateResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan certificateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.createCertificate(ctx, certificateCreateAttributes{
		CSRContent:      plan.CSRContent.ValueString(),
		CertificateType: plan.CertificateType.ValueString(),
	})
	if err != nil {
		if createOutcomeUnknown(err) {
			resp.Diagnostics.AddError("Certificate May Have Been Created",
				fmt.Sprintf("Unable to create certificate: %s\n\nThe request failed after it may have reached App Store Connect, which can issue a certificate and still report a failure. The provider cannot tell, because nothing it controls identifies the certificate. Check the certificates of the developer account for a %s certificate issued just now. Revoke it, or bring it under management with: terraform import <address> <id>", err, plan.CertificateType.ValueString()))
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to create certificate: %s", err))
		return
	}

	want := optionalBool(plan.Activated)
	applyCertificate(&plan, created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)

	// The create request has no activated attribute, so a configured value that
	// differs from the issued certificate is applied with an update. The state
	// is already saved, so a failure here leaves the certificate tracked.
	if want != nil && (created.Attributes.Activated == nil || *created.Attributes.Activated != *want) {
		updated, err := r.client.updateCertificate(ctx, created.ID, certificateUpdateAttributes{Activated: want})
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("The certificate %s was created but activated could not be set: %s\n\nTerraform now marks the resource as tainted, and the next apply would revoke it and issue another certificate. To recover, run `terraform untaint <address>` and apply again: the update then sets activated.", created.ID, err))
			return
		}
		applyCertificate(&plan, updated)
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	}
}

func (r *certificateResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state certificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	certificate, err := r.client.getCertificate(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read certificate: %s", err))
		return
	}

	applyCertificate(&state, certificate)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *certificateResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state certificateResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if activated := changedBool(plan.Activated, state.Activated); activated != nil {
		updated, err := r.client.updateCertificate(ctx, plan.Id.ValueString(), certificateUpdateAttributes{Activated: activated})
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update certificate: %s", err))
			return
		}
		applyCertificate(&plan, updated)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *certificateResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state certificateResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteCertificate(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete certificate: %s", err))
	}
}

func (r *certificateResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

// applyCertificate copies what App Store Connect reports into the model. It
// leaves csr_content alone, which the API never returns.
func applyCertificate(model *certificateResourceModel, certificate *certificateResource) {
	a := certificate.Attributes
	model.Id = types.StringValue(certificate.ID)
	model.CertificateType = types.StringValue(a.CertificateType)
	model.Name = stringOrNull(a.Name)
	model.DisplayName = stringOrNull(a.DisplayName)
	model.SerialNumber = stringOrNull(a.SerialNumber)
	model.Platform = stringOrNull(a.Platform)
	model.ExpirationDate = stringOrNull(a.ExpirationDate)
	model.CertificateContent = stringOrNull(a.CertificateContent)
	if a.Activated == nil {
		model.Activated = types.BoolNull()
	} else {
		model.Activated = types.BoolValue(*a.Activated)
	}
}
