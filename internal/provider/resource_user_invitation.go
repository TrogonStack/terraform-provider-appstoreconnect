package provider

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &userInvitationResourceImpl{}
	_ resource.ResourceWithImportState = &userInvitationResourceImpl{}
)

func newUserInvitation() resource.Resource { return &userInvitationResourceImpl{} }

type userInvitationResourceImpl struct {
	client *apiClient
}

type userInvitationResourceModel struct {
	Id                  types.String `tfsdk:"id"`
	Email               types.String `tfsdk:"email"`
	FirstName           types.String `tfsdk:"first_name"`
	LastName            types.String `tfsdk:"last_name"`
	Roles               types.Set    `tfsdk:"roles"`
	AllAppsVisible      types.Bool   `tfsdk:"all_apps_visible"`
	ProvisioningAllowed types.Bool   `tfsdk:"provisioning_allowed"`
	VisibleAppIds       types.Set    `tfsdk:"visible_app_ids"`
	ExpirationDate      types.String `tfsdk:"expiration_date"`
}

func (r *userInvitationResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user_invitation"
}

func (r *userInvitationResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	replaceString := []planmodifier.String{stringplanmodifier.RequiresReplace()}
	replaceBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown(), boolplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages an invitation to join the App Store Connect team as a user.

App Store Connect has no operation to update an invitation, so every attribute is fixed once the invitation is sent: changing any of them cancels the invitation and sends a new one. The invitation email is sent when the resource is created.

~> **Accepting the invitation removes it from Terraform state.** When the person accepts, App Store Connect deletes the invitation and creates a user. The next refresh finds no invitation and drops this resource from state, and the next plan shows it as a resource to create again. Once the invitation is accepted, manage the user with ` + "`appstoreconnect_user`" + ` and remove this resource from the configuration, for example with a ` + "`removed`" + ` block that has ` + "`destroy = false`" + `. An invitation that expires without being accepted behaves the same way.

Destroying an invitation cancels it. It has no effect on a user who has already accepted.

Creating an invitation is never retried, because App Store Connect can fail after it has already stored the invitation. When a create fails with a server or network error, the provider looks for an invitation with exactly the configured email and adopts it if one exists with the same name and roles. App Store Connect rejects an invitation for an email that already has a pending invitation or belongs to a user.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"email": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{emailRequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(emailPattern, "must be an email address"),
				},
				MarkdownDescription: "The email address to invite. Changing only its letter case updates the state in place and sends no request. Importing accepts the same value, so `terraform import <address> <email>` adopts a pending invitation.",
			},
			"first_name": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replaceString,
				Validators:          nonEmpty,
				MarkdownDescription: "The invited person's first name. A change cancels the invitation and sends a new one.",
			},
			"last_name": schema.StringAttribute{
				Required:            true,
				PlanModifiers:       replaceString,
				Validators:          nonEmpty,
				MarkdownDescription: "The invited person's last name. A change cancels the invitation and sends a new one.",
			},
			"roles": schema.SetAttribute{
				ElementType: types.StringType,
				Required:    true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.RequiresReplace(),
				},
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(userRoles...)),
				},
				MarkdownDescription: "The roles the user receives once the invitation is accepted. Each one of: `" + strings.Join(userRoles, "`, `") + "`. A change cancels the invitation and sends a new one.",
			},
			"all_apps_visible": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       replaceBool,
				MarkdownDescription: "Whether the user can see every app of the team. Left unset, it keeps whatever App Store Connect applies. A change cancels the invitation and sends a new one.",
			},
			"provisioning_allowed": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       replaceBool,
				MarkdownDescription: "Whether the user can create and manage provisioning profiles and certificates. Left unset, it keeps whatever App Store Connect applies. A change cancels the invitation and sends a new one.",
			},
			"visible_app_ids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
					setplanmodifier.RequiresReplace(),
				},
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
				MarkdownDescription: "The IDs of the apps the user can see. The OpenAPI specification does not say how this interacts with `all_apps_visible`, so set one or the other. Left unset, it reflects whatever App Store Connect has. A change cancels the invitation and sends a new one.",
			},
			"expiration_date": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
				MarkdownDescription: "When the invitation expires, as the timestamp App Store Connect returns, unchanged.",
			},
		},
	}
}

func (r *userInvitationResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func (r *userInvitationResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userInvitationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	roles, _, diags := stringsFromSet(ctx, plan.Roles)
	resp.Diagnostics.Append(diags...)
	visibleApps, visibleAppsManaged, diags := stringsFromSet(ctx, plan.VisibleAppIds)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	email := plan.Email.ValueString()
	attributes := userInvitationCreateAttributes{
		Email:               email,
		FirstName:           plan.FirstName.ValueString(),
		LastName:            plan.LastName.ValueString(),
		Roles:               roles,
		AllAppsVisible:      optionalBool(plan.AllAppsVisible),
		ProvisioningAllowed: optionalBool(plan.ProvisioningAllowed),
	}
	created, err := r.client.createUserInvitation(ctx, attributes, visibleApps)
	// adoptedApps holds the visible apps of an invitation adopted after a
	// failed create, as the API reports them.
	var adoptedApps *[]string
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findUserInvitationByEmail(ctx, email); lookupErr == nil && adopted != nil {
			if !invitationMatches(adopted, attributes) {
				resp.Diagnostics.AddError("Conflicting User Invitation", fmt.Sprintf("Creating the user invitation failed with %q, and an invitation for %s (ID %s) exists with a different name or roles, so it was not adopted. Cancel it or import it, then apply again.", err, email, adopted.ID))
				return
			}
			var apps []string
			apps, lookupErr = r.client.listUserInvitationVisibleAppIDs(ctx, adopted.ID)
			if lookupErr != nil {
				resp.Diagnostics.AddError("API Error", fmt.Sprintf("Creating the user invitation failed with %q, and the visible apps of the invitation for %s (ID %s) could not be read to check it: %s", err, email, adopted.ID, lookupErr))
				return
			}
			if visibleAppsManaged && !sameStrings(apps, visibleApps) {
				resp.Diagnostics.AddError("Conflicting User Invitation", fmt.Sprintf("Creating the user invitation failed with %q, and an invitation for %s (ID %s) exists with different visible apps, so it was not adopted. Import it with `terraform import <address> %s`, review the differences and apply again.", err, email, adopted.ID, email))
				return
			}
			created, err, adoptedApps = adopted, nil, &apps
		}
	}
	if err != nil {
		appendUserInvitationError(&resp.Diagnostics, "Unable to create user invitation", err, email)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(created.ID))...)
	if resp.Diagnostics.HasError() {
		return
	}

	var current []string
	if adoptedApps != nil {
		current = *adoptedApps
	} else {
		current, err = r.client.listUserInvitationVisibleAppIDs(ctx, created.ID)
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the visible apps of the created user invitation: %s", err))
			return
		}
		if visibleAppsManaged {
			current = visibleApps
		}
	}
	applyUserInvitation(&plan, created)
	plan.VisibleAppIds = stringSetOf(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func invitationMatches(invitation *userInvitationResource, want userInvitationCreateAttributes) bool {
	a := invitation.Attributes
	return a.FirstName == want.FirstName && a.LastName == want.LastName && sameStrings(a.Roles, want.Roles)
}

func (r *userInvitationResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userInvitationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	invitation, err := r.client.getUserInvitation(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			// The invitation was accepted, expired or cancelled.
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read user invitation: %s", err))
		return
	}
	visibleApps, err := r.client.listUserInvitationVisibleAppIDs(ctx, invitation.ID)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the visible apps of the user invitation: %s", err))
		return
	}

	applyUserInvitation(&state, invitation)
	state.VisibleAppIds = stringSetOf(visibleApps)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// Update is never reached: every configurable attribute replaces the resource,
// and the computed ones follow the state.
func (r *userInvitationResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan userInvitationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userInvitationResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userInvitationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteUserInvitation(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to cancel user invitation: %s", err))
	}
}

func (r *userInvitationResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected a user invitation ID or an email address, got an empty string")
		return
	}
	if !strings.Contains(req.ID, "@") {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
		return
	}

	invitation, err := r.client.findUserInvitationByEmail(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up the user invitation for %q: %s", req.ID, err))
		return
	}
	if invitation == nil {
		resp.Diagnostics.AddError("User Invitation Not Found", fmt.Sprintf("The team has no pending user invitation for %q. If the person already accepted, they are a user: manage them with appstoreconnect_user.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), invitation.ID)...)
}

func appendUserInvitationError(diags *diag.Diagnostics, summary string, err error, email string) {
	if hasStatus(err, http.StatusConflict) {
		diags.AddError("User Invitation Rejected", fmt.Sprintf("%s: %s\n\nApp Store Connect rejects an invitation for an email that already has a pending invitation or already belongs to a user. To manage a pending invitation, import it: terraform import <address> %s\n\nTo manage an existing user, use appstoreconnect_user instead.", summary, err, email))
		return
	}
	diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
}

func applyUserInvitation(model *userInvitationResourceModel, invitation *userInvitationResource) {
	a := invitation.Attributes
	model.Id = types.StringValue(invitation.ID)
	// App Store Connect may normalize the case of an email. Email replaces the
	// invitation on change, so keep the configured spelling when it only differs in case.
	if model.Email.IsNull() || model.Email.IsUnknown() || !strings.EqualFold(model.Email.ValueString(), a.Email) {
		model.Email = types.StringValue(a.Email)
	}
	model.FirstName = types.StringValue(a.FirstName)
	model.LastName = types.StringValue(a.LastName)
	model.Roles = stringSetOf(a.Roles)
	model.AllAppsVisible = types.BoolValue(a.AllAppsVisible)
	model.ProvisioningAllowed = types.BoolValue(a.ProvisioningAllowed)
	model.ExpirationDate = stringOrNull(a.ExpirationDate)
}
