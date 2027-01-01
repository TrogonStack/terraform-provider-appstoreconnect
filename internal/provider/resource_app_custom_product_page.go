package provider

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/mapplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

type productPage struct{ client *apiClient }
type pageModel struct {
	Texts    types.Map    `tfsdk:"initial_promotional_texts"`
	ID       types.String `tfsdk:"id"`
	App      types.String `tfsdk:"app_id"`
	Template types.String `tfsdk:"template_version_id"`
	Name     types.String `tfsdk:"name"`
	URL      types.String `tfsdk:"url"`
	Visible  types.Bool   `tfsdk:"visible"`
}
type pageRecord struct {
	ID         string
	Attributes struct {
		Name, URL string
		Visible   bool
	}
}

const pagesPath = "/v1/appCustomProductPages"

func newCustomProductPage() resource.Resource { return &productPage{} }
func (*productPage) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_app_custom_product_page"
}
func (*productPage) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	id := schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}, MarkdownDescription: "Parent app ID."}
	template := id
	template.MarkdownDescription = "App Store version ID to copy at creation. Subsequent changes to that version are not synced. Changing this ID replaces the page."
	s.Schema = schema.Schema{MarkdownDescription: "Manages a custom product page cloned from an App Store version. Does not submit the page for review. Destroy deletes the page and its URL. Consider prevent_destroy.", Attributes: map[string]schema.Attribute{
		"initial_promotional_texts": schema.MapAttribute{Required: true, ElementType: types.StringType, Validators: []validator.Map{mapvalidator.SizeAtLeast(1), mapvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`(?s)^.{1,170}$`), "Enter 1 to 170 Unicode characters."))}, PlanModifiers: []planmodifier.Map{mapplanmodifier.RequiresReplace()}, MarkdownDescription: "Locale to promotional text for the initial version. Creation only. Changes replace the page. Subsequent edits in Apple are not tracked."},
		"id":                        rsId(), "app_id": id, "template_version_id": template,
		"name":    schema.StringAttribute{Required: true, Validators: []validator.String{stringvalidator.LengthAtLeast(1)}, MarkdownDescription: "Internal page name."},
		"url":     schema.StringAttribute{Computed: true, MarkdownDescription: "Share URL assigned by Apple."},
		"visible": schema.BoolAttribute{Computed: true, MarkdownDescription: "Visibility reported by Apple."},
	}}
}
func (r *productPage) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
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
func pageRef(kind, id string) map[string]any {
	return map[string]any{"data": map[string]string{"type": kind, "id": id}}
}
func pagePayload(m pageModel, create bool) map[string]any {
	d := map[string]any{"type": "appCustomProductPages", "attributes": map[string]string{"name": m.Name.ValueString()}}
	if create {
		const versions = "appCustomProductPageVersions"
		const locales = "appCustomProductPageLocalizations"
		version := map[string]string{"type": versions, "id": "${version}"}
		refs := []map[string]string{}
		included := []any{}
		keys := []string{}
		for k := range m.Texts.Elements() {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for i, k := range keys {
			ref := map[string]string{"type": locales, "id": fmt.Sprintf("${loc%d}", i)}
			refs = append(refs, ref)
			included = append(included, map[string]any{"type": locales, "id": ref["id"], "attributes": map[string]string{"locale": k, "promotionalText": m.Texts.Elements()[k].(types.String).ValueString()}})
		}
		included = append(included, map[string]any{"type": versions, "id": version["id"], "relationships": map[string]any{locales: map[string]any{"data": refs}}})

		d["relationships"] = map[string]any{versions: map[string]any{"data": []map[string]string{version}}, "app": pageRef("apps", m.App.ValueString()), "appStoreVersionTemplate": pageRef("appStoreVersions", m.Template.ValueString())}
		return map[string]any{"data": d, "included": included}
	} else {
		d["id"] = m.ID.ValueString()
	}
	return map[string]any{"data": d}
}
func (m *pageModel) set(p pageRecord) {
	m.ID = types.StringValue(p.ID)
	m.Name = types.StringValue(p.Attributes.Name)
	m.Visible = types.BoolValue(p.Attributes.Visible)
	m.URL = types.StringValue(p.Attributes.URL)
}
func (r *productPage) find(ctx context.Context, m pageModel) (*pageRecord, error) {
	rows, err := listAll[pageRecord](ctx, r.client, "/v1/apps/"+url.PathEscape(m.App.ValueString())+"/appCustomProductPages", nil)
	if err != nil {
		return nil, err
	}
	var match *pageRecord
	for _, p := range rows {
		if p.Attributes.Name == m.Name.ValueString() {
			if match != nil {
				return nil, fmt.Errorf("multiple pages named %q", p.Attributes.Name)
			}
			match = &p
		}
	}
	return match, nil
}
func (r *productPage) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	var m pageModel
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if p, err := r.find(ctx, m); err != nil {
		s.Diagnostics.AddError("Listing custom pages", err.Error())
		return
	} else if p != nil {
		s.Diagnostics.AddError("Page already exists", p.ID)
		return
	}
	var out struct{ Data pageRecord }
	err := r.client.post(ctx, pagesPath, pagePayload(m, true), &out)
	if err != nil && createRetryable(err) {
		if p, e := r.find(ctx, m); e == nil && p != nil {
			out.Data = *p
			err = nil
		}
	}
	if err != nil {
		s.Diagnostics.AddError("Creating custom product page", err.Error())
		return
	}
	if out.Data.ID == "" {
		s.Diagnostics.AddError("Invalid custom product page", "Missing page ID")
		return
	}
	m.set(out.Data)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (r *productPage) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var m pageModel
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	var out struct{ Data pageRecord }
	err := r.client.get(ctx, pagesPath+"/"+url.PathEscape(m.ID.ValueString()), nil, &out)
	if isNotFound(err) {
		s.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		s.Diagnostics.AddError("Reading custom product page", err.Error())
		return
	}
	m.set(out.Data)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (r *productPage) Update(ctx context.Context, q resource.UpdateRequest, s *resource.UpdateResponse) {
	var m pageModel
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	var out struct{ Data pageRecord }
	if err := r.client.patch(ctx, pagesPath+"/"+url.PathEscape(m.ID.ValueString()), pagePayload(m, false), &out); err != nil {
		s.Diagnostics.AddError("Renaming custom product page", err.Error())
		return
	}
	m.set(out.Data)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (r *productPage) Delete(ctx context.Context, q resource.DeleteRequest, s *resource.DeleteResponse) {
	var m pageModel
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.client.delete(ctx, pagesPath+"/"+url.PathEscape(m.ID.ValueString()), nil); err != nil && !isNotFound(err) {
		s.Diagnostics.AddError("Deleting custom product page", err.Error())
	}
}
