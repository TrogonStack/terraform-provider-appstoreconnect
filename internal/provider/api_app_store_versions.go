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

// created is the version's createdDate; a date that is missing or does not
// parse is the zero time, which sorts as the oldest.
func (a appStoreVersionAttributes) created() time.Time {
	t, err := time.Parse(time.RFC3339, a.CreatedDate)
	if err != nil {
		return time.Time{}
	}
	return t
}

type appStoreVersionResource struct {
	Type       resourceType              `json:"type"`
	ID         string                    `json:"id"`
	Attributes appStoreVersionAttributes `json:"attributes"`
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
	if err := c.get(ctx, "/v1/appStoreVersions/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}
