package provider

import (
	"context"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

var (
	_ resource.Resource                = &betaTesterResourceImpl{}
	_ resource.ResourceWithImportState = &betaTesterResourceImpl{}
)

func newBetaTester() resource.Resource { return &betaTesterResourceImpl{} }

type betaTesterResourceImpl struct {
	client *apiClient
}

type betaTesterResourceModel struct {
	Id          types.String `tfsdk:"id"`
	Email       types.String `tfsdk:"email"`
	FirstName   types.String `tfsdk:"first_name"`
	LastName    types.String `tfsdk:"last_name"`
	BetaGroupId types.Set    `tfsdk:"beta_group_ids"`
	InviteType  types.String `tfsdk:"invite_type"`
	State       types.String `tfsdk:"state"`
}

var emailPattern = regexp.MustCompile(`^[^@\s]+@[^@\s]+$`)

func (r *betaTesterResourceImpl) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_beta_tester"
}

func (r *betaTesterResourceImpl) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	keepString := []planmodifier.String{stringplanmodifier.UseStateForUnknown()}
	replaceString := []planmodifier.String{stringplanmodifier.UseStateForUnknown(), stringplanmodifier.RequiresReplace()}
	resp.Schema = schema.Schema{
		MarkdownDescription: `Manages a TestFlight beta tester and the beta groups the tester belongs to.

A tester is identified by email address. Team users become testers in a team's **internal** beta groups, and anyone can be invited to **external** groups.

App Store Connect has no operation to update a tester. Changing ` + "`email`, `first_name` or `last_name`" + ` replaces the tester. Only ` + "`beta_group_ids`" + ` can change in place, through the tester's beta group relationship.

Creating a tester that already exists on the team fails, because App Store Connect rejects a second tester with the same email. That is the usual case for team users who already belong to an internal group. Adopt the existing tester instead with ` + "`terraform import <address> <email>`" + `, then declare it.

Internal beta groups only accept team users. When ` + "`beta_group_ids`" + ` names an internal group and the email is not a team user, App Store Connect rejects the request and the provider reports its message.

~> **Destroying a tester is destructive.** Apple documents the delete operation as removing the tester's ability to test all apps, so the tester leaves every beta group of the team, including groups this configuration does not manage. For a team user, prefer removing the tester from groups through ` + "`beta_group_ids`" + ` over destroying it.

Creating a tester is never retried, because App Store Connect can fail after it has already created the tester. When a create fails with a server or network error, the provider looks for a tester with exactly the configured email and adopts it if one exists.`,
		Attributes: map[string]schema.Attribute{
			"id": rsId(),
			"email": schema.StringAttribute{
				Required:      true,
				PlanModifiers: []planmodifier.String{emailRequiresReplace()},
				Validators: []validator.String{
					stringvalidator.RegexMatches(emailPattern, "must be an email address"),
				},
				MarkdownDescription: "The email address of the tester. Changing only its letter case updates the state in place and sends no request. Importing accepts the same value, so `terraform import <address> <email>` adopts a tester that already exists.",
			},
			"first_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       replaceString,
				MarkdownDescription: "The tester's first name. App Store Connect cannot change it after creation, so a change replaces the tester. Left unset, it keeps whatever App Store Connect has, which is the name of the person for a team user.",
			},
			"last_name": schema.StringAttribute{
				Optional:            true,
				Computed:            true,
				PlanModifiers:       replaceString,
				MarkdownDescription: "The tester's last name. App Store Connect cannot change it after creation, so a change replaces the tester. Left unset, it keeps whatever App Store Connect has, which is the name of the person for a team user.",
			},
			"beta_group_ids": schema.SetAttribute{
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				PlanModifiers: []planmodifier.Set{
					setplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
				},
				MarkdownDescription: "The IDs of the beta groups the tester belongs to. When set, it is the complete list: the provider adds the tester to missing groups and removes it from groups not listed, including groups created outside Terraform. Left unset, membership is not managed and reflects whatever App Store Connect has. Setting it to an empty set removes the tester from every group.",
			},
			"invite_type": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       keepString,
				MarkdownDescription: "How the tester was invited: `EMAIL` or `PUBLIC_LINK`.",
			},
			"state": schema.StringAttribute{
				Computed:            true,
				PlanModifiers:       keepString,
				MarkdownDescription: "The tester's TestFlight state: `NOT_INVITED`, `INVITED`, `ACCEPTED`, `INSTALLED` or `REVOKED`. Read only, and refreshed on every read.",
			},
		},
	}
}

func (r *betaTesterResourceImpl) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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

func knownGroupIDs(ctx context.Context, set types.Set) ([]string, bool, diag.Diagnostics) {
	if set.IsNull() || set.IsUnknown() {
		return nil, false, nil
	}
	var ids []string
	diags := set.ElementsAs(ctx, &ids, false)
	return ids, true, diags
}

func optionalTesterName(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

func groupIDSet(ids []string) types.Set {
	values := make([]attr.Value, 0, len(ids))
	for _, id := range ids {
		values = append(values, types.StringValue(id))
	}
	return types.SetValueMust(types.StringType, values)
}

// syncBetaTesterGroups moves the tester's membership from current to desired.
func (r *betaTesterResourceImpl) syncBetaTesterGroups(ctx context.Context, testerID string, current, desired []string) error {
	var add, remove []string
	for _, id := range desired {
		if !slices.Contains(current, id) && !slices.Contains(add, id) {
			add = append(add, id)
		}
	}
	for _, id := range current {
		if !slices.Contains(desired, id) {
			remove = append(remove, id)
		}
	}
	if len(add) > 0 {
		if err := r.client.addBetaTesterToGroups(ctx, testerID, add); err != nil {
			return fmt.Errorf("adding the tester to beta groups %s: %w", strings.Join(add, ", "), err)
		}
	}
	if len(remove) > 0 {
		if err := r.client.removeBetaTesterFromGroups(ctx, testerID, remove); err != nil {
			return fmt.Errorf("removing the tester from beta groups %s: %w", strings.Join(remove, ", "), err)
		}
	}
	return nil
}

func (r *betaTesterResourceImpl) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan betaTesterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	desired, managed, diags := knownGroupIDs(ctx, plan.BetaGroupId)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	email := plan.Email.ValueString()
	created, err := r.client.createBetaTester(ctx, betaTesterCreateAttributes{
		Email:     email,
		FirstName: optionalTesterName(plan.FirstName),
		LastName:  optionalTesterName(plan.LastName),
	}, desired)
	if err != nil && createOutcomeUnknown(err) {
		if adopted, lookupErr := r.client.findBetaTesterByEmail(ctx, email); lookupErr == nil && adopted != nil {
			created, err = adopted, nil
		}
	}
	if err != nil {
		appendBetaTesterError(&resp.Diagnostics, "Unable to create beta tester", err, plan.Email.ValueString(), true)
		return
	}
	plan.Id = types.StringValue(created.ID)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), plan.Id)...)
	if resp.Diagnostics.HasError() {
		return
	}

	current, err := r.client.listBetaTesterGroupIDs(ctx, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the beta groups of the created tester: %s", err))
		return
	}
	if managed {
		if err := r.syncBetaTesterGroups(ctx, created.ID, current, desired); err != nil {
			appendBetaTesterError(&resp.Diagnostics, "Unable to set beta tester groups after create", err, plan.Email.ValueString(), false)
			return
		}
		current = desired
	}

	applyBetaTester(&plan, created)
	plan.BetaGroupId = groupIDSet(current)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *betaTesterResourceImpl) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state betaTesterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tester, err := r.client.getBetaTester(ctx, state.Id.ValueString())
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read beta tester: %s", err))
		return
	}
	groups, err := r.client.listBetaTesterGroupIDs(ctx, tester.ID)
	if err != nil {
		if isNotFound(err) {
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to read the beta groups of the beta tester: %s", err))
		return
	}

	applyBetaTester(&state, tester)
	state.BetaGroupId = groupIDSet(groups)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *betaTesterResourceImpl) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state betaTesterResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	desired, managed, diags := knownGroupIDs(ctx, plan.BetaGroupId)
	resp.Diagnostics.Append(diags...)
	current, _, diags := knownGroupIDs(ctx, state.BetaGroupId)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	if managed {
		if err := r.syncBetaTesterGroups(ctx, plan.Id.ValueString(), current, desired); err != nil {
			appendBetaTesterError(&resp.Diagnostics, "Unable to update beta tester groups", err, plan.Email.ValueString(), false)
			return
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *betaTesterResourceImpl) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state betaTesterResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.deleteBetaTester(ctx, state.Id.ValueString()); err != nil {
		if isNotFound(err) {
			return
		}
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to delete beta tester: %s", err))
	}
}

func (r *betaTesterResourceImpl) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID == "" {
		resp.Diagnostics.AddError("Invalid Import ID", "expected a beta tester ID or an email address, got an empty string")
		return
	}
	if !strings.Contains(req.ID, "@") {
		resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), req.ID)...)
		return
	}

	tester, err := r.client.findBetaTesterByEmail(ctx, req.ID)
	if err != nil {
		resp.Diagnostics.AddError("API Error", fmt.Sprintf("Unable to look up the beta tester with email %q: %s", req.ID, err))
		return
	}
	if tester == nil {
		resp.Diagnostics.AddError("Beta Tester Not Found", fmt.Sprintf("The team has no beta tester with the email %q.", req.ID))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), tester.ID)...)
}

func appendBetaTesterError(diags *diag.Diagnostics, summary string, err error, email string, creating bool) {
	var hint string
	switch {
	case creating && hasStatus(err, http.StatusConflict):
		hint = fmt.Sprintf("A beta tester with the email %q may already exist on the team. To manage it with Terraform, import it instead: terraform import <address> %s\n\nIf the tester does not exist yet, the conflict may come from an internal beta group in `beta_group_ids`: internal groups only accept members of the team as testers.", email, email)
	case hasStatus(err, http.StatusConflict) || hasStatus(err, http.StatusUnprocessableEntity):
		hint = "Internal beta groups only accept members of the team as testers. Check that the email belongs to a team user for every internal group in `beta_group_ids`."
	}
	if hint == "" {
		diags.AddError("API Error", fmt.Sprintf("%s: %s", summary, err))
		return
	}
	diags.AddError("Beta Tester Rejected", fmt.Sprintf("%s: %s\n\n%s", summary, err, hint))
}

func applyBetaTester(model *betaTesterResourceModel, tester *betaTesterResource) {
	a := tester.Attributes
	model.Id = types.StringValue(tester.ID)
	// App Store Connect may normalize the case of an email. Email replaces the
	// tester on change, so keep the configured spelling when it only differs in case.
	if model.Email.IsNull() || model.Email.IsUnknown() || !strings.EqualFold(model.Email.ValueString(), a.Email) {
		model.Email = types.StringValue(a.Email)
	}
	model.FirstName = stringOrNull(a.FirstName)
	model.LastName = stringOrNull(a.LastName)
	model.InviteType = stringOrNull(a.InviteType)
	model.State = stringOrNull(a.State)
}
