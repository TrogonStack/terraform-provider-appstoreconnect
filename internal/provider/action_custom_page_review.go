package provider

import (
	"context"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"net/url"
)

type pageReview struct{ uploadIPA }
type pageReviewInput struct {
	App     types.String `tfsdk:"app_id"`
	Page    types.String `tfsdk:"page_id"`
	Version types.String `tfsdk:"version_id"`

	Submission types.String `tfsdk:"submission_id"`
}

func (*pageReview) Metadata(_ context.Context, q action.MetadataRequest, s *action.MetadataResponse) {
	s.TypeName = q.ProviderTypeName + "_submit_custom_page_review"
}
func (*pageReview) Schema(_ context.Context, _ action.SchemaRequest, s *action.SchemaResponse) {
	s.Schema = schema.Schema{Description: "Submit one custom product page version for iOS review in an isolated submission.", Attributes: map[string]schema.Attribute{}}
	for _, k := range []string{"app_id", "page_id", "version_id"} {
		s.Schema.Attributes[k] = schema.StringAttribute{Required: true}
	}
	s.Schema.Attributes["submission_id"] = schema.StringAttribute{Optional: true, Description: "Resume a verified, incomplete submission."}
}
func (a *pageReview) Invoke(ctx context.Context, q action.InvokeRequest, s *action.InvokeResponse) {
	var m pageReviewInput
	s.Diagnostics.Append(q.Config.Get(ctx, &m)...)
	if s.Diagnostics.HasError() {
		return
	}
	if err := a.submit(ctx, m); err != nil {
		s.Diagnostics.AddError("Custom page review failed", err.Error())
	}
}

type pageReviewRow struct {
	ID            string
	Attributes    struct{ State, Platform string }
	Relationships map[string]struct{ Data struct{ ID string } }
}
type pageReviewOne struct{ Data pageReviewRow }
type pageReviewList struct {
	Data  []pageReviewRow
	Links struct{ Next string }
}

func pageReviewLink(kind, id string) map[string]any {
	return map[string]any{"data": map[string]string{"type": kind, "id": id}}
}
func (a *pageReview) submit(ctx context.Context, m pageReviewInput) error {
	c := a.cfg.client
	app, page, version := m.App.ValueString(), m.Page.ValueString(), m.Version.ValueString()
	if app == "" || page == "" || version == "" {
		return fmt.Errorf("missing app, page or version")
	}
	pages, err := listAll[pageRecord](ctx, c, "/v1/apps/"+url.PathEscape(app)+"/appCustomProductPages", nil)
	if err != nil {
		return err
	}
	found := false
	for _, row := range pages {
		if row.ID == page {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("page does not belong to the requested app")
	}
	versions, err := listAll[pageReviewRow](ctx, c, pagesPath+"/"+url.PathEscape(page)+"/appCustomProductPageVersions", nil)
	if err != nil {
		return err
	}
	found = false
	for _, row := range versions {
		if row.ID == version && (row.Attributes.State == "PREPARE_FOR_SUBMISSION" || row.Attributes.State == "READY_FOR_REVIEW") {
			found = true
		}
	}
	if !found {
		return fmt.Errorf("cannot verify editable page version")
	}
	id := m.Submission.ValueString()
	if id == "" {
		var resp pageReviewOne
		body := map[string]any{"data": map[string]any{"type": "reviewSubmissions", "attributes": map[string]string{"platform": "IOS"}, "relationships": map[string]any{"app": pageReviewLink("apps", app)}}}
		if err := c.post(ctx, "/v1/reviewSubmissions", body, &resp); err != nil {
			return fmt.Errorf("check existing submissions before retry: %w", err)
		}
		id = resp.Data.ID
		if id == "" {
			return fmt.Errorf("missing submission ID, check Apple before retry")
		}
	} else {
		var rows pageReviewList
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
	if err := a.finish(ctx, id, version); err != nil {
		return fmt.Errorf("inspect submission %s before retry: %w", id, err)
	}
	return nil
}
func (a *pageReview) finish(ctx context.Context, id, version string) error {
	path := "/v1/reviewSubmissions/" + url.PathEscape(id)
	c := a.cfg.client
	for pass := 0; pass < 2; pass++ {
		var rows pageReviewList
		if err := c.get(ctx, path+"/items", url.Values{"include": {"appCustomProductPageVersion"}}, &rows); err != nil {
			return err
		}
		if rows.Links.Next != "" {
			return fmt.Errorf("unexpected additional items")
		}
		want := map[string]string{"appCustomProductPageVersion": version}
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
			return fmt.Errorf("page review item must be ready")
		}
		for _, k := range []string{"appCustomProductPageVersion"} {
			if v, ok := want[k]; ok {
				body := map[string]any{"data": map[string]any{"type": "reviewSubmissionItems", "relationships": map[string]any{"reviewSubmission": pageReviewLink("reviewSubmissions", id), k: pageReviewLink(k+"s", v)}}}
				if err := c.post(ctx, "/v1/reviewSubmissionItems", body, nil); err != nil {
					return err
				}
			}
		}
	}
	return fmt.Errorf("unverified submission")
}
