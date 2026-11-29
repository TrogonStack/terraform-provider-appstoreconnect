package provider

import (
	"context"
	"net/url"
)

type betaAppLocalizationAttributes struct {
	Locale            string `json:"locale"`
	Description       string `json:"description"`
	FeedbackEmail     string `json:"feedbackEmail"`
	MarketingURL      string `json:"marketingUrl"`
	PrivacyPolicyURL  string `json:"privacyPolicyUrl"`
	TvOsPrivacyPolicy string `json:"tvOsPrivacyPolicy"`
}

type betaAppLocalizationRelationships struct {
	App toOneRelationship `json:"app"`
}

type betaAppLocalizationResource struct {
	Type          resourceType                     `json:"type"`
	ID            string                           `json:"id"`
	Attributes    betaAppLocalizationAttributes    `json:"attributes"`
	Relationships betaAppLocalizationRelationships `json:"relationships"`
}

type betaAppLocalizationCreateAttributes struct {
	Locale            string  `json:"locale"`
	Description       *string `json:"description,omitempty"`
	FeedbackEmail     *string `json:"feedbackEmail,omitempty"`
	MarketingURL      *string `json:"marketingUrl,omitempty"`
	PrivacyPolicyURL  *string `json:"privacyPolicyUrl,omitempty"`
	TvOsPrivacyPolicy *string `json:"tvOsPrivacyPolicy,omitempty"`
}

type betaAppLocalizationCreate struct {
	Type          resourceType                        `json:"type"`
	Attributes    betaAppLocalizationCreateAttributes `json:"attributes"`
	Relationships betaAppLocalizationRelationships    `json:"relationships"`
}

// betaAppLocalizationUpdateAttributes maps an API attribute name to its new
// value. A nil value is sent as JSON null, which clears the attribute.
type betaAppLocalizationUpdateAttributes map[string]*string

type betaAppLocalizationUpdate struct {
	Type       resourceType                        `json:"type"`
	ID         string                              `json:"id"`
	Attributes betaAppLocalizationUpdateAttributes `json:"attributes"`
}

func (c *apiClient) createBetaAppLocalization(ctx context.Context, appID string, attributes betaAppLocalizationCreateAttributes) (*betaAppLocalizationResource, error) {
	out := &document[betaAppLocalizationResource]{}
	in := document[betaAppLocalizationCreate]{Data: betaAppLocalizationCreate{
		Type:       resourceTypeBetaAppLocalizations,
		Attributes: attributes,
		Relationships: betaAppLocalizationRelationships{
			App: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeApps, ID: appID}},
		},
	}}
	if err := c.post(ctx, "/v1/betaAppLocalizations", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getBetaAppLocalization(ctx context.Context, id string) (*betaAppLocalizationResource, error) {
	out := &document[betaAppLocalizationResource]{}
	if err := c.get(ctx, "/v1/betaAppLocalizations/"+url.PathEscape(id), url.Values{"include": {"app"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateBetaAppLocalization(ctx context.Context, id string, attributes betaAppLocalizationUpdateAttributes) (*betaAppLocalizationResource, error) {
	out := &document[betaAppLocalizationResource]{}
	in := document[betaAppLocalizationUpdate]{Data: betaAppLocalizationUpdate{Type: resourceTypeBetaAppLocalizations, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/betaAppLocalizations/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteBetaAppLocalization(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/betaAppLocalizations/"+url.PathEscape(id), nil)
}

// findBetaAppLocalizationByLocale lists every localization of the app and
// matches the locale exactly, so it never depends on how the server applies
// the filter[locale] query.
func (c *apiClient) findBetaAppLocalizationByLocale(ctx context.Context, appID, locale string) (*betaAppLocalizationResource, error) {
	items, err := listAll[betaAppLocalizationResource](ctx, c, "/v1/apps/"+url.PathEscape(appID)+"/betaAppLocalizations", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Attributes.Locale == locale {
			item := items[i]
			item.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: appID}
			return &item, nil
		}
	}
	return nil, nil
}

type betaAppReviewDetailAttributes struct {
	ContactFirstName    string `json:"contactFirstName"`
	ContactLastName     string `json:"contactLastName"`
	ContactPhone        string `json:"contactPhone"`
	ContactEmail        string `json:"contactEmail"`
	DemoAccountName     string `json:"demoAccountName"`
	DemoAccountPassword string `json:"demoAccountPassword"`
	DemoAccountRequired bool   `json:"demoAccountRequired"`
	Notes               string `json:"notes"`
}

type betaAppReviewDetailRelationships struct {
	App toOneRelationship `json:"app"`
}

type betaAppReviewDetailResource struct {
	Type          resourceType                     `json:"type"`
	ID            string                           `json:"id"`
	Attributes    betaAppReviewDetailAttributes    `json:"attributes"`
	Relationships betaAppReviewDetailRelationships `json:"relationships"`
}

// betaAppReviewDetailUpdateAttributes maps an API attribute name to its new
// value: a string, a bool, or nil, which is sent as JSON null to clear it.
type betaAppReviewDetailUpdateAttributes map[string]any

type betaAppReviewDetailUpdate struct {
	Type       resourceType                        `json:"type"`
	ID         string                              `json:"id"`
	Attributes betaAppReviewDetailUpdateAttributes `json:"attributes"`
}

func (c *apiClient) getBetaAppReviewDetailForApp(ctx context.Context, appID string) (*betaAppReviewDetailResource, error) {
	out := &document[betaAppReviewDetailResource]{}
	if err := c.get(ctx, "/v1/apps/"+url.PathEscape(appID)+"/betaAppReviewDetail", nil, out); err != nil {
		return nil, err
	}
	out.Data.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: appID}
	return &out.Data, nil
}

func (c *apiClient) getBetaAppReviewDetail(ctx context.Context, id string) (*betaAppReviewDetailResource, error) {
	out := &document[betaAppReviewDetailResource]{}
	if err := c.get(ctx, "/v1/betaAppReviewDetails/"+url.PathEscape(id), url.Values{"include": {"app"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateBetaAppReviewDetail(ctx context.Context, id string, attributes betaAppReviewDetailUpdateAttributes) (*betaAppReviewDetailResource, error) {
	out := &document[betaAppReviewDetailResource]{}
	in := document[betaAppReviewDetailUpdate]{Data: betaAppReviewDetailUpdate{Type: resourceTypeBetaAppReviewDetails, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/betaAppReviewDetails/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}
