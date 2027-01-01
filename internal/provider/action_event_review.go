package provider

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"net/url"
)

type eventReview struct{ uploadIPA }
type reviewInput struct {
	App        types.String `tfsdk:"app_id"`
	Event      types.String `tfsdk:"event_id"`
	Version    types.String `tfsdk:"version_id"`
	Build      types.String `tfsdk:"build_id"`
	Submission types.String `tfsdk:"submission_id"`
}

func (*eventReview) Metadata(_ context.Context, q action.MetadataRequest, s *action.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_submit_event_review"
}
func (*eventReview) Schema(_ context.Context, _ action.SchemaRequest, s *action.SchemaResponse) {
	s.Schema = schema.Schema{Description: "Submit one iOS app version and one in-app event for review together.", Attributes: map[string]schema.Attribute{}}
	for _, k := range []string{"app_id", "event_id", "version_id", "build_id"} {
		s.Schema.Attributes[k] = schema.StringAttribute{Required: true}
	}
	s.Schema.Attributes["submission_id"] = schema.StringAttribute{Optional: true, Description: "Resume a verified, incomplete submission."}
}
func (a *eventReview) Invoke(ctx context.Context, q action.InvokeRequest, s *action.InvokeResponse) {
	var m reviewInput
	s.Diagnostics.Append(q.Config.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := a.submit(ctx, m); err != nil {
		s.Diagnostics.AddError("Joint review failed", err.Error())
	}
}

type reviewRow struct {
	ID            string
	Attributes    struct{ State, EventState, Platform, AppVersionState, ProcessingState string }
	Relationships map[string]struct{ Data struct{ ID string } }
}
type reviewOne struct{ Data reviewRow }
type reviewList struct {
	Data  []reviewRow
	Links struct{ Next string }
}

func reviewLink(kind, id string) map[string]any {
	return map[string]any{"data": map[string]string{"type": kind, "id": id}}
}
func (a *eventReview) submit(ctx context.Context, m reviewInput) error {
	c := a.cfg.client
	app, event, version, build := m.App.ValueString(), m.Event.ValueString(), m.Version.ValueString(), m.Build.ValueString()
	if app == "" || event == "" || version == "" || build == "" {
		return fmt.Errorf("missing app, event, version or build")
	}
	for _, check := range []struct {
		path, id string
		valid    func(reviewRow) bool
	}{
		{"appEvents", event, func(v reviewRow) bool {
			return v.Attributes.EventState == "DRAFT" || v.Attributes.EventState == "READY_FOR_REVIEW"
		}},
		{"appStoreVersions", version, func(v reviewRow) bool {
			return v.Attributes.Platform == "IOS" && (v.Attributes.AppVersionState == "PREPARE_FOR_SUBMISSION" || v.Attributes.AppVersionState == "READY_FOR_REVIEW")
		}},
	} {
		var rows reviewList
		if err := c.get(ctx, "/v1/apps/"+url.PathEscape(app)+"/"+check.path, url.Values{"limit": {"200"}}, &rows); err != nil {
			return err
		}
		ok := false
		for _, v := range rows.Data {
			if v.ID == check.id && check.valid(v) {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("cannot verify %s %s is ready for this app", check.path, check.id)
		}
	}
	var b reviewOne
	if err := c.get(ctx, "/v1/appStoreVersions/"+url.PathEscape(version)+"/build", nil, &b); err != nil {
		return err
	}
	if b.Data.ID != build || b.Data.Attributes.ProcessingState != "VALID" {
		return fmt.Errorf("attached build mismatch or not VALID")
	}
	id := m.Submission.ValueString()
	if id == "" {
		var resp reviewOne
		body := map[string]any{"data": map[string]any{"type": "reviewSubmissions", "attributes": map[string]string{"platform": "IOS"}, "relationships": map[string]any{"app": reviewLink("apps", app)}}}
		if err := c.post(ctx, "/v1/reviewSubmissions", body, &resp); err != nil {
			return fmt.Errorf("check existing submissions before retry: %w", err)
		}
		id = resp.Data.ID
		if id == "" {
			return fmt.Errorf("missing submission ID, check Apple before retry")
		}
	} else {
		var rows reviewList
		if err := c.get(ctx, "/v1/apps/"+url.PathEscape(app)+"/reviewSubmissions", nil, &rows); err != nil {
			return err
		}
		ok := false
		for _, v := range rows.Data {
			if v.ID == id && v.Attributes.Platform == "IOS" && v.Attributes.State == "READY_FOR_REVIEW" {
				ok = true
			}
		}
		if !ok {
			return fmt.Errorf("cannot verify existing draft for this app")
		}
	}
	if err := a.finish(ctx, id, version, event); err != nil {
		return fmt.Errorf("inspect submission %s before retry: %w", id, err)
	}
	return nil
}
func (a *eventReview) finish(ctx context.Context, id, version, event string) error {
	path := "/v1/reviewSubmissions/" + url.PathEscape(id)
	c := a.cfg.client
	for pass := 0; pass < 2; pass++ {
		var rows reviewList
		if err := c.get(ctx, path+"/items", url.Values{"include": {"appStoreVersion,appEvent"}}, &rows); err != nil {
			return err
		}
		if rows.Links.Next != "" {
			return fmt.Errorf("unexpected additional items")
		}
		want := map[string]string{"appStoreVersion": version, "appEvent": event}
		for _, row := range rows.Data {
			matched := false
			for k, v := range want {
				if row.Relationships[k].Data.ID == v && row.Attributes.State == "READY_FOR_REVIEW" {
					matched = true
					delete(want, k)
					break
				}
			}
			if !matched {
				return fmt.Errorf("unexpected review item %s", row.ID)
			}
		}
		if len(want) == 0 {
			body := map[string]any{"data": map[string]any{"type": "reviewSubmissions", "id": id, "attributes": map[string]bool{"submitted": true}}}
			return c.patch(ctx, path, body, nil)
		}
		if pass == 1 {
			return fmt.Errorf("both review items must be ready")
		}
		for _, k := range []string{"appStoreVersion", "appEvent"} {
			if v, ok := want[k]; ok {
				body := map[string]any{"data": map[string]any{"type": "reviewSubmissionItems", "relationships": map[string]any{"reviewSubmission": reviewLink("reviewSubmissions", id), k: reviewLink(k+"s", v)}}}
				if err := c.post(ctx, "/v1/reviewSubmissionItems", body, nil); err != nil {
					return err
				}
			}
		}
	}
	return fmt.Errorf("unverified submission")
}
