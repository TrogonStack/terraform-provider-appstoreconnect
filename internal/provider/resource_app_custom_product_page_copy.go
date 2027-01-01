package provider

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const customLocalesPath = "/v1/appCustomProductPageLocalizations/"

type pageCopy struct{ client *apiClient }
type copySettings struct {
	ID           types.String `tfsdk:"id"`
	Localization types.String `tfsdk:"localization_id"`
	Promo        types.String `tfsdk:"promotional_text"`
	Keywords     types.Set    `tfsdk:"keywords"`
}

func newPageCopy() resource.Resource { return &pageCopy{} }
func (*pageCopy) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_app_custom_product_page_copy"
}
func (*pageCopy) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	s.Schema = schema.Schema{MarkdownDescription: "Manages promotional text and all search keyword assignments on an existing custom page localization. Use only one resource per localization. Destroy stops managing the settings and leaves the page unchanged.", Attributes: map[string]schema.Attribute{
		"id":               rsId(),
		"localization_id":  schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Validators: []validator.String{stringvalidator.RegexMatches(localizationIDPattern, "Use one localization ID.")}, MarkdownDescription: "ID of the existing custom product page localization."},
		"promotional_text": schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.RegexMatches(regexp.MustCompile(`(?s)^.{1,170}$`), "Enter 1 to 170 characters.")}, MarkdownDescription: "Localized promotional text."},
		"keywords":         schema.SetAttribute{Required: true, ElementType: types.StringType, MarkdownDescription: "Exact AppKeyword IDs available for this locale. An empty set clears assignments."},
	}}
}
func (r *pageCopy) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func (m copySettings) endpoint() string {
	return customLocalesPath + url.PathEscape(m.Localization.ValueString())
}
func (r *pageCopy) load(ctx context.Context, m *copySettings) error {
	var doc struct {
		Data struct {
			ID         string
			Attributes struct{ PromotionalText string }
		}
	}
	if err := r.client.get(ctx, m.endpoint(), nil, &doc); err != nil {
		return err
	}
	if doc.Data.ID != m.Localization.ValueString() {
		return fmt.Errorf("unexpected localization ID %q", doc.Data.ID)
	}
	keys, err := listAll[resourceIdentifier](ctx, r.client, m.endpoint()+"/searchKeywords", url.Values{"limit": {"200"}})
	if err != nil {
		return fmt.Errorf("reading search keywords: %w", err)
	}
	words := []string{}
	for _, k := range keys {
		words = append(words, k.ID)
	}
	m.ID = m.Localization
	m.Promo = types.StringValue(doc.Data.Attributes.PromotionalText)
	set, d := types.SetValueFrom(ctx, types.StringType, words)
	if d.HasError() {
		return fmt.Errorf("invalid keyword set: %v", d)
	}
	m.Keywords = set
	return nil
}
func keywordDelta(a, b []string) []resourceIdentifier {
	seen := map[string]bool{}
	for _, s := range b {
		seen[s] = true
	}
	var out []resourceIdentifier
	for _, s := range a {
		if !seen[s] {
			out = append(out, resourceIdentifier{Type: "appKeywords", ID: s})
			seen[s] = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (r *pageCopy) apply(ctx context.Context, p tfsdk.Plan, s *tfsdk.State, d *diag.Diagnostics) {
	var m copySettings
	d.Append(p.Get(ctx, &m)...)
	if d.HasError() {
		return
	}
	current := m
	if err := r.load(ctx, &current); err != nil {
		d.AddError("Reading page localization", err.Error())
		return
	}
	if !current.Promo.Equal(m.Promo) {
		data := map[string]any{"type": "appCustomProductPageLocalizations", "id": m.Localization.ValueString(), "attributes": map[string]string{"promotionalText": m.Promo.ValueString()}}
		if err := r.client.patch(ctx, m.endpoint(), map[string]any{"data": data}, nil); err != nil {
			d.AddError("Updating promotional text", err.Error())
			return
		}
	}
	var want, have []string
	d.Append(m.Keywords.ElementsAs(ctx, &want, false)...)
	d.Append(current.Keywords.ElementsAs(ctx, &have, false)...)
	if d.HasError() {
		return
	}
	endpoint := m.endpoint() + "/relationships/searchKeywords"
	if add := keywordDelta(want, have); len(add) > 0 {
		if err := r.client.post(ctx, endpoint, toManyRelationship{Data: add}, nil); err != nil {
			d.AddError("Assigning search keywords", err.Error())
			return
		}
	}
	if drop := keywordDelta(have, want); len(drop) > 0 {
		if err := r.client.delete(ctx, endpoint, toManyRelationship{Data: drop}); err != nil {
			d.AddError("Removing search keywords", err.Error())
			return
		}
	}
	m.ID = m.Localization
	d.Append(s.Set(ctx, &m)...)
}
func (r *pageCopy) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	r.apply(ctx, q.Plan, &s.State, &s.Diagnostics)
}
func (r *pageCopy) Update(ctx context.Context, q resource.UpdateRequest, s *resource.UpdateResponse) {
	r.apply(ctx, q.Plan, &s.State, &s.Diagnostics)
}
func (r *pageCopy) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var m copySettings
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.load(ctx, &m); err != nil {
		if isNotFound(err) {
			s.State.RemoveResource(ctx)
			return
		}
		s.Diagnostics.AddError("Reading page localization", err.Error())
		return
	}
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (*pageCopy) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}
