package provider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/url"
	"path/filepath"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const eventShots = "/v1/appEventScreenshots"

type eventShot struct{ client *apiClient }
type shotPlan struct {
	ID     types.String `tfsdk:"id"`
	Parent types.String `tfsdk:"app_event_localization_id"`
	Kind   types.String `tfsdk:"asset_type"`
	File   types.String `tfsdk:"file"`
	Hash   types.String `tfsdk:"sha256"`
}
type shotReply struct {
	Data struct {
		ID         string
		Attributes struct {
			UploadOperations   []uploadOperation
			AppEventAssetType  string
			AssetDeliveryState struct{ State string }
		}
	}
}

func newEventScreenshot() resource.Resource { return &eventShot{} }
func (r *eventShot) Metadata(_ context.Context, q resource.MetadataRequest, s *resource.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_app_event_screenshot"
}
func (r *eventShot) Configure(_ context.Context, q resource.ConfigureRequest, s *resource.ConfigureResponse) {
	if q.ProviderData != nil {
		var ok bool
		r.client, ok = q.ProviderData.(*apiClient)
		if !ok {
			s.Diagnostics.AddError("Invalid client", "Expected apiClient")
		}
	}
}
func (r *eventShot) Schema(_ context.Context, _ resource.SchemaRequest, s *resource.SchemaResponse) {
	fixed := schema.StringAttribute{Required: true, PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()}}
	kind := fixed
	kind.Validators = []validator.String{stringvalidator.OneOf("EVENT_CARD", "EVENT_DETAILS_PAGE")}
	s.Schema = schema.Schema{Attributes: map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true}, "app_event_localization_id": fixed, "asset_type": kind, "file": fixed, "sha256": fixed}}
}
func (m shotPlan) endpoint() string { return eventShots + "/" + url.PathEscape(m.ID.ValueString()) }
func (m shotPlan) bytes() ([]byte, error) {
	b, err := readScreenshot(m.File.ValueString())
	if err != nil {
		return nil, err
	}
	if fmt.Sprintf("%x", sha256.Sum256(b)) != m.Hash.ValueString() {
		return nil, fmt.Errorf("file differs from planned SHA-256")
	}
	return b, nil
}
func (r *eventShot) Create(ctx context.Context, q resource.CreateRequest, s *resource.CreateResponse) {
	var m shotPlan
	s.Diagnostics.Append(q.Plan.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	b, err := m.bytes()
	if err != nil {
		s.Diagnostics.AddError("Invalid event screenshot", err.Error())
		return
	}
	body := map[string]any{"data": map[string]any{"type": "appEventScreenshots", "attributes": map[string]any{"fileName": filepath.Base(m.File.ValueString()), "fileSize": len(b), "appEventAssetType": m.Kind.ValueString()}, "relationships": map[string]any{"appEventLocalization": map[string]any{"data": map[string]string{"type": "appEventLocalizations", "id": m.Parent.ValueString()}}}}}
	var res shotReply
	if err = r.client.post(ctx, eventShots, body, &res); err != nil {
		s.Diagnostics.AddError("Reserve event screenshot", err.Error())
		return
	}
	if res.Data.ID == "" {
		s.Diagnostics.AddError("Missing reservation ID", "Check the localization before retrying.")
		return
	}
	m.ID = types.StringValue(res.Data.ID)
	s.Diagnostics.Append(s.State.Set(ctx, &m)...)
	if err = uploadAsset(ctx, assetUploadClient, res.Data.Attributes.UploadOperations, b); err != nil {
		detail := err.Error()
		for _, op := range res.Data.Attributes.UploadOperations {
			if u, e := url.Parse(op.URL); e == nil {
				detail += " (host: " + u.Hostname() + ")"
				break
			}
		}
		s.Diagnostics.AddError("Upload event screenshot", detail)
		return
	}
	commit := map[string]any{"data": map[string]any{"type": "appEventScreenshots", "id": res.Data.ID, "attributes": map[string]bool{"uploaded": true}}}
	if err = r.client.patch(ctx, m.endpoint(), commit, nil); err != nil {
		s.Diagnostics.AddError("Commit event screenshot", err.Error())
		return
	}
	if err = r.wait(ctx, m); err != nil {
		s.Diagnostics.AddError("Check event screenshot", err.Error())
	}
}
func (r *eventShot) wait(ctx context.Context, m shotPlan) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	for {
		var v shotReply
		if err := r.client.get(ctx, m.endpoint(), nil, &v); err != nil {
			return err
		}
		if v.Data.Attributes.AppEventAssetType != m.Kind.ValueString() {
			return fmt.Errorf("unexpected asset type")
		}
		switch state := v.Data.Attributes.AssetDeliveryState.State; state {
		case "COMPLETE":
			return nil
		case "UPLOAD_COMPLETE", "AWAITING_UPLOAD":
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(3 * time.Second):
			}
		default:
			return fmt.Errorf("delivery state %q for %s", state, m.ID.ValueString())
		}
	}
}
func (r *eventShot) Read(ctx context.Context, q resource.ReadRequest, s *resource.ReadResponse) {
	var m shotPlan
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.wait(ctx, m); err != nil {
		if isNotFound(err) {
			s.State.RemoveResource(ctx)
			return
		}
		s.Diagnostics.AddError("Read event screenshot", err.Error())
		return
	}
	s.State = q.State
}
func (r *eventShot) Update(_ context.Context, _ resource.UpdateRequest, s *resource.UpdateResponse) {
	s.Diagnostics.AddError("Immutable event screenshot", "Replace the screenshot instead.")
}
func (r *eventShot) Delete(ctx context.Context, q resource.DeleteRequest, s *resource.DeleteResponse) {
	var m shotPlan
	s.Diagnostics.Append(q.State.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := r.client.delete(ctx, m.endpoint(), nil); err != nil && !isNotFound(err) {
		s.Diagnostics.AddError("Delete event screenshot", err.Error())
	}
}
