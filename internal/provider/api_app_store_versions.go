package provider

import (
	"context"
	"net/url"
	"slices"
	"time"
)

// appStoreVersionPlatforms are the values of the specification's Platform
// enum, which filter[platform] accepts.
var appStoreVersionPlatforms = []string{"IOS", "MAC_OS", "TV_OS", "VISION_OS"}

// editableAppStoreVersionStates are the version states in which App Store
// Connect accepts changes to every text of the version's localizations,
// description and keywords included. The specification lists the states but
// does not say which ones are editable. App Store Connect Help ("App and
// submission statuses") marks a status as editable when app metadata can be
// edited in it; of those, this set leaves out the ones in which a submission is
// with App Review or has passed it (WAITING_FOR_REVIEW, where Help only allows
// "certain app information" to be edited, ACCEPTED and
// WAITING_FOR_EXPORT_COMPLIANCE). The names are the same in the
// AppVersionState and the older AppStoreVersionState enums.
var editableAppStoreVersionStates = []string{
	"PREPARE_FOR_SUBMISSION",
	"READY_FOR_REVIEW",
	"DEVELOPER_REJECTED",
	"REJECTED",
	"METADATA_REJECTED",
	"INVALID_BINARY",
}

// ---- appStoreVersions ----

type appStoreVersionAttributes struct {
	Platform        string `json:"platform"`
	VersionString   string `json:"versionString"`
	AppStoreState   string `json:"appStoreState,omitempty"`
	AppVersionState string `json:"appVersionState,omitempty"`
	CreatedDate     string `json:"createdDate,omitempty"`
	Copyright       string `json:"copyright,omitempty"`
	ReleaseType     string `json:"releaseType,omitempty"`
}

// state is the version's appVersionState, or its deprecated appStoreState
// when App Store Connect does not report the former.
func (a appStoreVersionAttributes) state() string {
	if a.AppVersionState != "" {
		return a.AppVersionState
	}
	return a.AppStoreState
}

func (a appStoreVersionAttributes) editable() bool {
	return slices.Contains(editableAppStoreVersionStates, a.state())
}

// releasedAppStoreVersionStates are the states of a version that has reached
// the App Store, from the AppVersionState and the older AppStoreVersionState
// enums. Its number is final: the next number belongs to a new version.
var releasedAppStoreVersionStates = []string{
	"PROCESSING_FOR_DISTRIBUTION",
	"PROCESSING_FOR_APP_STORE",
	"READY_FOR_DISTRIBUTION",
	"READY_FOR_SALE",
	"REPLACED_WITH_NEW_VERSION",
	"REMOVED_FROM_SALE",
	"DEVELOPER_REMOVED_FROM_SALE",
}

// created is the version's createdDate; a date that is missing or does not
// parse is the zero time, which sorts as the oldest.
func (a appStoreVersionAttributes) created() time.Time {
	t, err := time.Parse(time.RFC3339, a.CreatedDate)
	if err != nil {
		return time.Time{}
	}
	return t
}

type appStoreVersionRelationships struct {
	App   toOneRelationship `json:"app"`
	Build toOneRelationship `json:"build"`
}

type appStoreVersionResource struct {
	Type          resourceType                 `json:"type"`
	ID            string                       `json:"id"`
	Attributes    appStoreVersionAttributes    `json:"attributes"`
	Relationships appStoreVersionRelationships `json:"relationships"`
}

type appStoreVersionCreateAttributes struct {
	Platform      string  `json:"platform"`
	VersionString string  `json:"versionString"`
	Copyright     *string `json:"copyright,omitempty"`
	ReleaseType   *string `json:"releaseType,omitempty"`
}

type appStoreVersionCreateRelationships struct {
	App   toOneRelationship  `json:"app"`
	Build *toOneRelationship `json:"build,omitempty"`
}

type appStoreVersionCreate struct {
	Type          resourceType                       `json:"type"`
	Attributes    appStoreVersionCreateAttributes    `json:"attributes"`
	Relationships appStoreVersionCreateRelationships `json:"relationships"`
}

// appStoreVersionUpdateAttributes maps an API attribute name to its new value.
// A nil value is sent as JSON null, which clears the attribute.
type appStoreVersionUpdateAttributes map[string]*string

type appStoreVersionUpdate struct {
	Type       resourceType                    `json:"type"`
	ID         string                          `json:"id"`
	Attributes appStoreVersionUpdateAttributes `json:"attributes"`
}

func buildLink(buildID string) toOneRelationship {
	return toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeBuilds, ID: buildID}}
}

// listAppStoreVersions returns the app's versions for one platform, newest
// first by createdDate. The endpoint has no sort parameter, so the order is
// established here; versions with the same date keep the order of the
// response.
func (c *apiClient) listAppStoreVersions(ctx context.Context, appID, platform string) ([]appStoreVersionResource, error) {
	items, err := listAll[appStoreVersionResource](ctx, c, "/v1/apps/"+url.PathEscape(appID)+"/appStoreVersions", url.Values{
		"filter[platform]": {platform},
		"limit":            {"200"},
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, func(a, b appStoreVersionResource) int {
		return b.Attributes.created().Compare(a.Attributes.created())
	})
	return items, nil
}

func (c *apiClient) getAppStoreVersion(ctx context.Context, id string) (*appStoreVersionResource, error) {
	out := &document[appStoreVersionResource]{}
	if err := c.get(ctx, "/v1/appStoreVersions/"+url.PathEscape(id), url.Values{"include": {"app,build"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// findAppStoreVersion returns the app's version with this number on the
// platform, or nil when there is none.
func (c *apiClient) findAppStoreVersion(ctx context.Context, appID, platform, versionString string) (*appStoreVersionResource, error) {
	versions, err := c.listAppStoreVersions(ctx, appID, platform)
	if err != nil {
		return nil, err
	}
	for i := range versions {
		if versions[i].Attributes.VersionString == versionString {
			return &versions[i], nil
		}
	}
	return nil, nil
}

func (c *apiClient) createAppStoreVersion(ctx context.Context, appID, buildID string, attributes appStoreVersionCreateAttributes) (*appStoreVersionResource, error) {
	relationships := appStoreVersionCreateRelationships{App: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeApps, ID: appID}}}
	if buildID != "" {
		build := buildLink(buildID)
		relationships.Build = &build
	}
	out := &document[appStoreVersionResource]{}
	in := document[appStoreVersionCreate]{Data: appStoreVersionCreate{Type: resourceTypeAppStoreVersions, Attributes: attributes, Relationships: relationships}}
	if err := c.post(ctx, "/v1/appStoreVersions", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateAppStoreVersion(ctx context.Context, id string, attributes appStoreVersionUpdateAttributes) error {
	in := document[appStoreVersionUpdate]{Data: appStoreVersionUpdate{Type: resourceTypeAppStoreVersions, ID: id, Attributes: attributes}}
	return c.patch(ctx, "/v1/appStoreVersions/"+url.PathEscape(id), in, nil)
}

func (c *apiClient) attachAppStoreVersionBuild(ctx context.Context, id, buildID string) error {
	return c.patch(ctx, "/v1/appStoreVersions/"+url.PathEscape(id)+"/relationships/build", buildLink(buildID), nil)
}

func (c *apiClient) deleteAppStoreVersion(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/appStoreVersions/"+url.PathEscape(id), nil)
}

func appStoreVersionLink(versionID string) toOneRelationship {
	return toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeAppStoreVersions, ID: versionID}}
}
