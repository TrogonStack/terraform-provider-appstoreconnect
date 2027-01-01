package provider

import (
	"context"
	"crypto/md5"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"net/url"
)

type pageCover struct{ pageCopy }
type coverSettings struct {
	ID       types.String `tfsdk:"id"`
	App      types.String `tfsdk:"app_id"`
	Loc      types.String `tfsdk:"localization_id"`
	Group    types.String `tfsdk:"placement_group"`
	File     types.String `tfsdk:"file"`
	Checksum types.String `tfsdk:"checksum"`
}

func newPageCover() resource.Resource { return &pageCover{} }
func (*pageCover) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_app_custom_product_page_cover"
}
func (*pageCover) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true, MarkdownDescription: "Placement ID."}}
	for k, v := range map[string]string{"app_id": "App ID.", "localization_id": "Custom page localization ID.", "placement_group": "Phone or tablet placement group.", "file": "Local screenshot path.", "checksum": "Lowercase filemd5 of the screenshot."} {
		attrs[k] = schema.StringAttribute{Required: true, MarkdownDescription: v, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	s.Schema = schema.Schema{MarkdownDescription: "Prepend a screenshot to a custom page group, preserving the remaining screenshots. Uses an existing matching placement when available. Destroy releases management without removing artwork. Remove obsolete covers separately. Configure only one cover per group.", Attributes: attrs}
}
func (r *pageCover) list(ctx context.Context, m coverSettings) ([]screenshotPlacement, error) {
	return r.client.listScreenshotPlacementsAt(ctx, customLocalesPath+url.PathEscape(m.Loc.ValueString())+"/placements", "APP_SCREENSHOT", m.Group.ValueString())
}
func coverOrder(id string, old []screenshotPlacement) toManyRelationship {
	ordered := toManyRelationship{Data: []resourceIdentifier{{Type: resourceTypeAppAssetLibraryPlacements, ID: id}}}
	for _, p := range old {
		if p.ID != id {
			ordered.Data = append(ordered.Data, resourceIdentifier{Type: resourceTypeAppAssetLibraryPlacements, ID: p.ID})
		}
	}
	return ordered
}
func (r *pageCover) place(ctx context.Context, m coverSettings) (string, error) {
	data, err := readScreenshot(m.File.ValueString())
	if err != nil {
		return "", err
	}
	if fmt.Sprintf("%x", md5.Sum(data)) != m.Checksum.ValueString() {
		return "", fmt.Errorf("cover checksum mismatch")
	}
	old, err := r.list(ctx, m)
	if err != nil {
		return "", err
	}
	id := ""
	for _, p := range old {
		if p.checksum() == m.Checksum.ValueString() {
			id = p.ID
			break
		}
	}
	loc := pageRef("appCustomProductPageLocalizations", m.Loc.ValueString())
	group := m.Group.ValueString()
	if id == "" {
		if len(old) >= maxScreenshotPlacements {
			return "", fmt.Errorf("no free screenshot slot")
		}
		lib, err := r.client.getAppAssetLibraryID(ctx, m.App.ValueString())
		if err != nil {
			return "", err
		}
		img, err := (&appScreenshotPlacementsResource{client: r.client}).libraryImage(ctx, lib, screenshotImageModel{File: m.File, Checksum: m.Checksum}, data)
		if err != nil {
			return "", err
		}
		var out struct{ Data resourceIdentifier }
		err = r.client.post(ctx, "/v1/appAssetLibraryPlacements", map[string]any{"data": map[string]any{"type": "appAssetLibraryPlacements", "attributes": map[string]string{"placementType": "APP_SCREENSHOT", "placementGroup": group}, "relationships": map[string]any{"appCustomProductPageLocalization": loc, "image": pageRef("appAssetLibraryImages", img)}}}, &out)
		if err != nil {
			return "", err
		}
		id = out.Data.ID
		if id == "" {
			return "", fmt.Errorf("empty placement ID")
		}
	}
	if len(old) > 0 && old[0].ID != id {
		err = r.client.post(ctx, "/v1/appAssetLibraryPlacementOrderingRequests", map[string]any{"data": map[string]any{"type": "appAssetLibraryPlacementOrderingRequests", "attributes": map[string]string{"placementGroup": group}, "relationships": map[string]any{"appCustomProductPageLocalization": loc, "orderedPlacements": coverOrder(id, old)}}}, nil)
	}
	return id, err
}
func (r *pageCover) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	var m coverSettings
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	id, err := r.place(ctx, m)
	if err != nil {
		s.Diagnostics.AddError("Placing custom page cover", err.Error())
		return
	}
	m.ID = types.StringValue(id)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (r *pageCover) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var m coverSettings
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	rows, err := r.list(ctx, m)
	if err != nil {
		s.Diagnostics.AddError("Reading custom page cover", err.Error())
		return
	}
	if len(rows) == 0 || rows[0].ID != m.ID.ValueString() || rows[0].checksum() != m.Checksum.ValueString() {
		s.State.RemoveResource(ctx)
	}
}
func (*pageCover) Update(_ context.Context, _ resource.UpdateRequest, s *resource.UpdateResponse) {
	s.Diagnostics.AddError("Unexpected cover update", "All cover inputs require replacement.")
}
func (*pageCover) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}
