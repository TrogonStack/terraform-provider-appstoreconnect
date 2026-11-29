package provider

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &userResourceImpl{}
	_ resource.ResourceWithImportState = &userResourceImpl{}
)

func newUser() resource.Resource { return &userResourceImpl{} }

type userResourceImpl struct {
	client *apiClient
}

type userResourceModel struct {
	Id                      types.String `tfsdk:"id"`
	Email                   types.String `tfsdk:"email"`
	Username                types.String `tfsdk:"username"`
	FirstName               types.String `tfsdk:"first_name"`
	LastName                types.String `tfsdk:"last_name"`
	Roles                   types.Set    `tfsdk:"roles"`
	AllAppsVisible          types.Bool   `tfsdk:"all_apps_visible"`
	ProvisioningAllowed     types.Bool   `tfsdk:"provisioning_allowed"`
	VisibleAppIds           types.Set    `tfsdk:"visible_app_ids"`
	RemoveFromTeamOnDestroy types.Bool   `tfsdk:"remove_from_team_on_destroy"`
}

func (r *userResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_user"
}

func (r *userResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	keepBool := []planmodifier.Bool{boolplanmodifier.UseStateForUnknown()}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages the roles and app access of an existing App Store Connect team user.

App Store Connect has no operation to create a user: people join the team by accepting an invitation, which ` + "`appstoreconnect_user_invitation`" + ` sends. Creating this resource therefore adopts the user whose username equals ` + "`email`" + `, compared without regard to case, and then brings its roles and app access to the configuration. When the team has no such user, the create fails. That includes a person who has been invited but has not accepted yet: wait for the invitation to be accepted, then apply again.

Only the attributes you set are managed. ` + "`roles`, `all_apps_visible`, `provisioning_allowed` and `visible_app_ids`" + ` left out of the configuration keep whatever App Store Connect has, and reflect it on every read.

~> **Destroying this resource does not remove the user from the team by default.** Removing a person from the team is destructive and cannot be undone by Terraform: the person loses access, and has to be invited again. By default, destroying only removes the user from Terraform state and leaves the user, roles and app access exactly as they are. Set ` + "`remove_from_team_on_destroy`" + ` to ` + "`true`" + ` to delete the user from the team on destroy. The setting is read from state, so apply it before a destroy.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"email": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{emailRequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(emailPattern, "must be an email address"),
				},
				MarkdownDescription: "The email address of the user, which is the user's `username` in App Store Connect. The match is case-insensitive, and changing only its letter case updates the state in place and sends no request. Importing accepts the same value, so `terraform import <address> <email>` adopts the user.",
			},
			"username": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       keepString,
				MarkdownDescription: "The user's username as App Store Connect reports it, which is the Apple ID email address.",
			},
			"first_name": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       keepString,
				MarkdownDescription: "The user's first name. App Store Connect has no operation to change it.",
			},
			"last_name": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       keepString,
				MarkdownDescription: "The user's last name. App Store Connect has no operation to change it.",
			},
			"roles": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Set{
					setvalidator.SizeAtLeast(1),
					setvalidator.ValueStringsAre(stringvalidator.OneOf(userRoles...)),
				},
				MarkdownDescription: "The user's roles, the complete list. Each one of: `" + strings.Join(userRoles, "`, `") + "`. Left unset, roles are not managed and reflect whatever App Store Connect has.",
			},
			"all_apps_visible": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool,
				MarkdownDescription: "Whether the user can see every app of the team. Left unset, it is not managed and reflects whatever App Store Connect has.",
			},
			"provisioning_allowed": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       keepBool,
				MarkdownDescription: "Whether the user can create and manage provisioning profiles and certificates. Left unset, it is not managed and reflects whatever App Store Connect has.",
			},
			"visible_app_ids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
				MarkdownDescription: "The IDs of the apps the user can see. When set, it is the complete list, replaced through the user's visible apps relationship. The OpenAPI specification does not say how this interacts with `all_apps_visible`, so set one or the other. Left unset, it is not managed and reflects whatever App Store Connect has.",
			},
			"remove_from_team_on_destroy": schema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether destroying this resource deletes the user from the App Store Connect team. Defaults to `false`, which only removes the user from Terraform state. Deleting a user cannot be undone by Terraform: the person has to be invited again.",
			},
		},
	}
}

func (r *userResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

// reconcile brings the user from the current model to the planned one. A
// planned attribute that is null or unknown is not managed and is left alone.
// It returns the user as the last PATCH reported it, or nil when nothing was sent.
func (r *userResourceImpl) reconcile(ctx context.Context, id string, plan, current userResourceModel) (*userResource, error) {
	var attributes userUpdateAttributes
	roles, rolesManaged, diags := stringsFromSet(ctx, plan.Roles)
	if diags.HasError() {
		return nil, fmt.Errorf("reading the planned roles: %v", diags)
	}
	if rolesManaged {
		currentRoles, _, _ := stringsFromSet(ctx, current.Roles)
		if !sameStrings(roles, currentRoles) {
			attributes.Roles = &roles
		}
	}
	attributes.AllAppsVisible = changedBool(plan.AllAppsVisible, current.AllAppsVisible)
	attributes.ProvisioningAllowed = changedBool(plan.ProvisioningAllowed, current.ProvisioningAllowed)
	apps, appsManaged, diags := stringsFromSet(ctx, plan.VisibleAppIds)
	if diags.HasError() {
		return nil, fmt.Errorf("reading the planned visible apps: %v", diags)
	}

	var updated *userResource
	if !attributes.empty() {
		user, err := r.client.updateUser(ctx, id, attributes)
		if err != nil {
			return nil, fmt.Errorf("updating the user: %w", err)
		}
		updated = user
	}
	if appsManaged {
		currentApps, _, _ := stringsFromSet(ctx, current.VisibleAppIds)
		if !sameStrings(apps, currentApps) {
			if err := r.client.replaceUserVisibleApps(ctx, id, apps); err != nil {
				return nil, fmt.Errorf("replacing the user's visible apps: %w", err)
			}
		}
	}
	return updated, nil
}

func (r *userResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	email := plan.Email.ValueString()
	user, err := r.client.findUserByUsername(ctx, email)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up the user %q: %s", email, err))
		return
	}
	if user == nil {
		resp.Diagnostics.AddError("User Not Found", fmt.Sprintf("The team has no user with the username %q. App Store Connect cannot create users: invite the person with appstoreconnect_user_invitation, and manage the user with this resource once the invitation is accepted.", email))
		return
	}
	apps, err := r.client.listUserVisibleAppIDs(ctx, user.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the visible apps of user %q: %s", email, err))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(user.ID))...)
	if resp.Diagnostics.HasError() {
		return
	}

	current := userResourceModel{Email: plan.Email}
	applyUser(&current, user)
	current.VisibleAppIds = stringSetOf(apps)

	updated, err := r.reconcile(ctx, user.ID, plan, current)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to bring user %q to the configuration: %s", email, err))
		return
	}
	if updated != nil {
		user = updated
	}
	visibleApps := apps
	if desired, managed, _ := stringsFromSet(ctx, plan.VisibleAppIds); managed {
		visibleApps = desired
	}
	applyUser(&plan, user)
	plan.VisibleAppIds = stringSetOf(visibleApps)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	user, err := r.client.getUser(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read user: %s", err))
		return
	}
	apps, err := r.client.listUserVisibleAppIDs(ctx, user.ID)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the visible apps of the user: %s", err))
		return
	}

	applyUser(&state, user)
	state.VisibleAppIds = stringSetOf(apps)
	if state.RemoveFromTeamOnDestroy.IsNull() {
		state.RemoveFromTeamOnDestroy = types.BoolValue(false)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *userResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state userResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if _, err := r.reconcile(ctx, plan.Id.ValueString(), plan, state); err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to update user %q: %s", plan.Email.ValueString(), err))
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *userResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state userResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !state.RemoveFromTeamOnDestroy.ValueBool() {
		return
	}

	if err := r.client.deleteUser(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to remove user from the team: %s", err))
	}
}

func (r *userResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected a user ID or an email address, got an empty string")
		return
	}
	id := req.ID
	if strings.Contains(req.ID, "@") {
		user, err := r.client.findUserByUsername(ctx, req.ID)
		if err != nil {
			resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up the user %q: %s", req.ID, err))
			return
		}
		if user == nil {
			resp.Diagnostics.AddError("User Not Found", fmt.Sprintf("The team has no user with the username %q.", req.ID))
			return
		}
		id = user.ID
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("remove_from_team_on_destroy"), types.BoolValue(false))...)
}

func applyUser(model *userResourceModel, user *userResource) {
	a := user.Attributes
	model.Id = types.StringValue(user.ID)
	// The username is the email. Keep the configured spelling when it only differs in case.
	if model.Email.IsNull() || model.Email.IsUnknown() || !strings.EqualFold(model.Email.ValueString(), a.Username) {
		model.Email = types.StringValue(a.Username)
	}
	model.Username = types.StringValue(a.Username)
	model.FirstName = stringOrNull(a.FirstName)
	model.LastName = stringOrNull(a.LastName)
	model.Roles = stringSetOf(a.Roles)
	model.AllAppsVisible = types.BoolValue(a.AllAppsVisible)
	model.ProvisioningAllowed = types.BoolValue(a.ProvisioningAllowed)
}
