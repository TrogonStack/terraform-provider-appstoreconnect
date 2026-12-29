package provider

import (
	"context"
	"fmt"
	"net/url"
)

const (
	resourceTypeAppStoreVersions             resourceType = "appStoreVersions"
	resourceTypeAppStoreVersionLocalizations resourceType = "appStoreVersionLocalizations"
	versionLocalizationsPath                              = "/v1/appStoreVersionLocalizations"
)

type versionLocalizationRelationships struct {
	AppStoreVersion toOneRelationship `json:"appStoreVersion"`
}

type versionLocalization struct {
	Type          resourceType                      `json:"type"`
	ID            string                            `json:"id,omitempty"`
	Attributes    map[string]string                 `json:"attributes"`
	Relationships *versionLocalizationRelationships `json:"relationships,omitempty"`
}

func (c *apiClient) findVersionLocalization(ctx context.Context, versionID, locale string) (*versionLocalization, error) {
	items, err := listAll[versionLocalization](ctx, c, "/v1/appStoreVersions/"+url.PathEscape(versionID)+"/appStoreVersionLocalizations", url.Values{"filter[locale]": {locale}})
	if err != nil {
		return nil, err
	}
	var found *versionLocalization
	for i := range items {
		if items[i].Attributes["locale"] == locale {
			if found != nil {
				return nil, fmt.Errorf("multiple localizations for version %s and locale %s", versionID, locale)
			}
			found = &items[i]
		}
	}
	return found, nil
}

func (c *apiClient) createVersionLocalization(ctx context.Context, versionID string, attributes map[string]string) (*versionLocalization, error) {
	body := document[versionLocalization]{Data: versionLocalization{
		Type:       resourceTypeAppStoreVersionLocalizations,
		Attributes: attributes,
		Relationships: &versionLocalizationRelationships{
			AppStoreVersion: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeAppStoreVersions, ID: versionID}},
		},
	}}
	var out document[versionLocalization]
	if err := c.post(ctx, versionLocalizationsPath, body, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getVersionLocalization(ctx context.Context, id string) (*versionLocalization, error) {
	var out document[versionLocalization]
	if err := c.get(ctx, versionLocalizationsPath+"/"+url.PathEscape(id), url.Values{"include": {"appStoreVersion"}}, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// appStoreVersionLocalizationUpdateAttributes maps an API attribute name to its
// new value. A nil value is sent as JSON null, which clears the attribute.
type appStoreVersionLocalizationUpdateAttributes map[string]*string

type appStoreVersionLocalizationUpdate struct {
	Type       resourceType                                `json:"type"`
	ID         string                                      `json:"id"`
	Attributes appStoreVersionLocalizationUpdateAttributes `json:"attributes"`
}

func (c *apiClient) updateVersionLocalization(ctx context.Context, id string, changes appStoreVersionLocalizationUpdateAttributes) (*versionLocalization, error) {
	body := document[appStoreVersionLocalizationUpdate]{Data: appStoreVersionLocalizationUpdate{
		Type:       resourceTypeAppStoreVersionLocalizations,
		ID:         id,
		Attributes: changes,
	}}
	var out document[versionLocalization]
	if err := c.patch(ctx, versionLocalizationsPath+"/"+url.PathEscape(id), body, &out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteVersionLocalization(ctx context.Context, id string) error {
	return c.delete(ctx, versionLocalizationsPath+"/"+url.PathEscape(id), nil)
}
