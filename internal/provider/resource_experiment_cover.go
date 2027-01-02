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

type experimentCover struct{ experimentResource }
type coverSettings struct {
	Replaces types.String `tfsdk:"replace_image_id"`
	ID       types.String `tfsdk:"id"`
	App      types.String `tfsdk:"app_id"`
	Loc      types.String `tfsdk:"localization_id"`
	Group    types.String `tfsdk:"placement_group"`
	File     types.String `tfsdk:"file"`
	Checksum types.String `tfsdk:"checksum"`
}

func newExperimentCover() resource.Resource { return &experimentCover{} }
func (*experimentCover) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_experiment_cover"
}
func (*experimentCover) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	attrs := map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true, MarkdownDescription: "Placement ID."}}
	for k, v := range map[string]string{"app_id": "App ID.", "localization_id": "Treatment localization ID.", "placement_group": "Phone or tablet placement group.", "file": "Local screenshot path.", "checksum": "Lowercase filemd5 of the screenshot."} {
		attrs[k] = schema.StringAttribute{Required: true, MarkdownDescription: v, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	}
	attrs["replace_image_id"] = schema.StringAttribute{Optional: true, MarkdownDescription: "Library image ID of the inherited first screenshot to displace. Only its placement immediately after the new cover in this treatment is detached. Removing this setting does not restore a placement."}
	s.Schema = schema.Schema{MarkdownDescription: "Prepend a screenshot to an experiment treatment group, preserving the remaining screenshots. Uses an existing matching placement when available. Destroy releases management without removing artwork. Remove obsolete covers separately. Configure only one cover per group.", Attributes: attrs}
}
func (r *experimentCover) list(ctx context.Context, m coverSettings) ([]screenshotPlacement, error) {
	return r.client.listScreenshotPlacementsAt(ctx, "/v1/appStoreVersionExperimentTreatmentLocalizations/"+url.PathEscape(m.Loc.ValueString())+"/placements", "APP_SCREENSHOT", m.Group.ValueString())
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
func (r *experimentCover) place(ctx context.Context, m coverSettings) (string, error) {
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
	loc := experimentRef("appStoreVersionExperimentTreatmentLocalizations", m.Loc.ValueString())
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
		err = r.client.post(ctx, "/v1/appAssetLibraryPlacements", map[string]any{"data": map[string]any{"type": "appAssetLibraryPlacements", "attributes": map[string]string{"placementType": "APP_SCREENSHOT", "placementGroup": group}, "relationships": map[string]any{"appStoreVersionExperimentTreatmentLocalization": loc, "image": experimentRef("appAssetLibraryImages", img)}}}, &out)
		if err != nil {
			return "", err
		}
		id = out.Data.ID
		if id == "" {
			return "", fmt.Errorf("empty placement ID")
		}
	}
	if len(old) > 0 && old[0].ID != id {
		err = r.client.post(ctx, "/v1/appAssetLibraryPlacementOrderingRequests", map[string]any{"data": map[string]any{"type": "appAssetLibraryPlacementOrderingRequests", "attributes": map[string]string{"placementGroup": group}, "relationships": map[string]any{"appStoreVersionExperimentTreatmentLocalization": loc, "orderedPlacements": coverOrder(id, old)}}}, nil)
	}
	if err == nil && !m.Replaces.IsNull() {
		err = r.displace(ctx, m, id)
	}
	return id, err
}

func displacedPlacement(rows []screenshotPlacement, coverID, imageID string) (string, error) {
	if len(rows) == 0 || rows[0].ID != coverID || imageID == "" || rows[0].Image.ID == imageID {
		return "", fmt.Errorf("expected a distinct replacement cover at position one")
	}
	for i, p := range rows {
		if p.Image.ID == imageID {
			if i != 1 {
				return "", fmt.Errorf("expected inherited image immediately after the cover")
			}
			return p.ID, nil
		}
	}
	return "", nil
}

func (r *experimentCover) displace(ctx context.Context, m coverSettings, id string) error {
	rows, err := r.list(ctx, m)
	if err != nil {
		return err
	}
	if len(rows) == 0 || rows[0].checksum() != m.Checksum.ValueString() {
		return fmt.Errorf("could not verify the new cover checksum")
	}
	target, err := displacedPlacement(rows, id, m.Replaces.ValueString())
	if err != nil || target == "" {
		return err
	}
	return r.client.deleteAppAssetLibraryPlacement(ctx, target)
}
func (r *experimentCover) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	var m coverSettings
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	id, err := r.place(ctx, m)
	if err != nil {
		s.Diagnostics.AddError("Placing experiment treatment cover", err.Error())
		return
	}
	m.ID = types.StringValue(id)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (r *experimentCover) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var m coverSettings
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	rows, err := r.list(ctx, m)
	if isNotFound(err) {
		s.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		s.Diagnostics.AddError("Reading experiment treatment cover", err.Error())
		return
	}
	if len(rows) == 0 || rows[0].ID != m.ID.ValueString() || rows[0].checksum() != m.Checksum.ValueString() {
		s.State.RemoveResource(ctx)
	}
}
func (r *experimentCover) Update(ctx context.Context, q resource.UpdateRequest, s *resource.UpdateResponse) {
	var m, old coverSettings
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	s.Diagnostics.Append(q.State.Get(ctx, &old)...)
	if s.Diagnostics.HasError() {
		return
	}
	m.ID = old.ID
	if !m.Replaces.IsNull() {
		if err := r.displace(ctx, m, m.ID.ValueString()); err != nil {
			s.Diagnostics.AddError("Replacing inherited first image", err.Error())
			return
		}
	}
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
}
func (*experimentCover) Delete(context.Context, resource.DeleteRequest, *resource.DeleteResponse) {}
