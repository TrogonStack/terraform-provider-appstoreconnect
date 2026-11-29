package provider

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
)

const (
	resourceTypeAppInfos             resourceType = "appInfos"
	resourceTypeAppInfoLocalizations resourceType = "appInfoLocalizations"
	resourceTypeAppCategories        resourceType = "appCategories"
	resourceTypeAgeRatingDeclaration resourceType = "ageRatingDeclarations"
	resourceTypeAppAvailabilities    resourceType = "appAvailabilities"
	resourceTypeTerritoryAvailabilty resourceType = "territoryAvailabilities"
	resourceTypeTerritories          resourceType = "territories"
)

// nullableToOneRelationship is a to-one relationship in a request body. Its
// data is always encoded, so a nil identifier is sent as JSON null, which
// clears the relationship.
type nullableToOneRelationship struct {
	Data *resourceIdentifier `json:"data"`
}

// ---- appInfos ----

// The relationship names of an appInfo that hold a category, in the order the
// API documents them, mapped to the Terraform attribute that manages each.
var appInfoCategoryRelationships = []struct {
	api       string
	attribute string
}{
	{"primaryCategory", "primary_category"},
	{"primarySubcategoryOne", "primary_subcategory_one"},
	{"primarySubcategoryTwo", "primary_subcategory_two"},
	{"secondaryCategory", "secondary_category"},
	{"secondarySubcategoryOne", "secondary_subcategory_one"},
	{"secondarySubcategoryTwo", "secondary_subcategory_two"},
}

type appInfoAttributes struct {
	State string `json:"state"`
}

type appInfoRelationships struct {
	App                     toOneRelationship `json:"app"`
	PrimaryCategory         toOneRelationship `json:"primaryCategory"`
	PrimarySubcategoryOne   toOneRelationship `json:"primarySubcategoryOne"`
	PrimarySubcategoryTwo   toOneRelationship `json:"primarySubcategoryTwo"`
	SecondaryCategory       toOneRelationship `json:"secondaryCategory"`
	SecondarySubcategoryOne toOneRelationship `json:"secondarySubcategoryOne"`
	SecondarySubcategoryTwo toOneRelationship `json:"secondarySubcategoryTwo"`
}

// category returns the ID of the category in the relationship with the given
// API name, or "" when it has none.
func (r appInfoRelationships) category(api string) string {
	var rel toOneRelationship
	switch api {
	case "primaryCategory":
		rel = r.PrimaryCategory
	case "primarySubcategoryOne":
		rel = r.PrimarySubcategoryOne
	case "primarySubcategoryTwo":
		rel = r.PrimarySubcategoryTwo
	case "secondaryCategory":
		rel = r.SecondaryCategory
	case "secondarySubcategoryOne":
		rel = r.SecondarySubcategoryOne
	case "secondarySubcategoryTwo":
		rel = r.SecondarySubcategoryTwo
	}
	if rel.Data == nil {
		return ""
	}
	return rel.Data.ID
}

type appInfoResource struct {
	Type          resourceType         `json:"type"`
	ID            string               `json:"id"`
	Attributes    appInfoAttributes    `json:"attributes"`
	Relationships appInfoRelationships `json:"relationships"`
}

// appInfoChanges maps a category relationship name to its new category ID. An
// empty ID is sent as JSON null, which clears the relationship.
type appInfoChanges map[string]string

type appInfoUpdate struct {
	Type          resourceType                         `json:"type"`
	ID            string                               `json:"id"`
	Relationships map[string]nullableToOneRelationship `json:"relationships"`
}

// appInfoIncludes asks for the linkage of every relationship the resources
// read, since JSON:API only returns a relationship's data when it is included.
var appInfoIncludes = "app,primaryCategory,primarySubcategoryOne,primarySubcategoryTwo,secondaryCategory,secondarySubcategoryOne,secondarySubcategoryTwo"

// editableAppInfoStates are the appInfo states in which App Store Connect
// accepts edits to the app's information. The specification lists the states
// but does not say which ones are editable; this set follows what App Store
// Connect itself allows to be edited: an info being prepared, one a review
// sent back, and one ready to be submitted.
var editableAppInfoStates = []string{
	"PREPARE_FOR_SUBMISSION",
	"DEVELOPER_REJECTED",
	"REJECTED",
	"READY_FOR_REVIEW",
}

// noEditableAppInfoError reports that an app has no appInfo in an editable
// state, which is the case while its only appInfo is the live one.
type noEditableAppInfoError struct {
	appID  string
	states []string
}

func (e *noEditableAppInfoError) Error() string {
	return fmt.Sprintf("app %s has no app info in an editable state (%s); its app infos are in the states [%s]. Create a new app version in App Store Connect to get an editable one",
		e.appID, strings.Join(editableAppInfoStates, ", "), strings.Join(e.states, ", "))
}

// ambiguousAppInfoError reports that an app has several editable appInfos.
type ambiguousAppInfoError struct {
	appID string
	ids   []string
}

func (e *ambiguousAppInfoError) Error() string {
	return fmt.Sprintf("app %s has more than one app info in an editable state (%s), so the provider cannot tell which one to manage", e.appID, strings.Join(e.ids, ", "))
}

func isAppInfoSelectionError(err error) bool {
	var none *noEditableAppInfoError
	var many *ambiguousAppInfoError
	return errors.As(err, &none) || errors.As(err, &many)
}

// findEditableAppInfo returns the one appInfo of the app that is in an
// editable state, judged by its `state` attribute. It fails with
// noEditableAppInfoError or ambiguousAppInfoError rather than guessing.
func (c *apiClient) findEditableAppInfo(ctx context.Context, appID string) (*appInfoResource, error) {
	items, err := listAll[appInfoResource](ctx, c, "/v1/apps/"+url.PathEscape(appID)+"/appInfos", url.Values{
		"include": {appInfoIncludes},
		"limit":   {"200"},
	})
	if err != nil {
		return nil, err
	}
	var editable []appInfoResource
	var states []string
	for _, item := range items {
		states = append(states, item.Attributes.State)
		if slices.Contains(editableAppInfoStates, item.Attributes.State) {
			editable = append(editable, item)
		}
	}
	switch len(editable) {
	case 0:
		return nil, &noEditableAppInfoError{appID: appID, states: states}
	case 1:
		found := editable[0]
		found.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: appID}
		return &found, nil
	default:
		ids := make([]string, 0, len(editable))
		for _, item := range editable {
			ids = append(ids, item.ID)
		}
		return nil, &ambiguousAppInfoError{appID: appID, ids: ids}
	}
}

func (c *apiClient) getAppInfo(ctx context.Context, id string) (*appInfoResource, error) {
	out := &document[appInfoResource]{}
	if err := c.get(ctx, "/v1/appInfos/"+url.PathEscape(id), url.Values{"include": {appInfoIncludes}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateAppInfo(ctx context.Context, id string, changes appInfoChanges) error {
	relationships := map[string]nullableToOneRelationship{}
	for name, categoryID := range changes {
		rel := nullableToOneRelationship{}
		if categoryID != "" {
			rel.Data = &resourceIdentifier{Type: resourceTypeAppCategories, ID: categoryID}
		}
		relationships[name] = rel
	}
	in := document[appInfoUpdate]{Data: appInfoUpdate{Type: resourceTypeAppInfos, ID: id, Relationships: relationships}}
	return c.patch(ctx, "/v1/appInfos/"+url.PathEscape(id), in, &document[appInfoResource]{})
}

// ---- appInfoLocalizations ----

type appInfoLocalizationAttributes struct {
	Locale            string `json:"locale"`
	Name              string `json:"name"`
	Subtitle          string `json:"subtitle"`
	PrivacyPolicyURL  string `json:"privacyPolicyUrl"`
	PrivacyChoicesURL string `json:"privacyChoicesUrl"`
	PrivacyPolicyText string `json:"privacyPolicyText"`
}

type appInfoLocalizationRelationships struct {
	AppInfo toOneRelationship `json:"appInfo"`
}

type appInfoLocalizationResource struct {
	Type          resourceType                     `json:"type"`
	ID            string                           `json:"id"`
	Attributes    appInfoLocalizationAttributes    `json:"attributes"`
	Relationships appInfoLocalizationRelationships `json:"relationships"`
}

type appInfoLocalizationCreateAttributes struct {
	Locale            string  `json:"locale"`
	Name              string  `json:"name"`
	Subtitle          *string `json:"subtitle,omitempty"`
	PrivacyPolicyURL  *string `json:"privacyPolicyUrl,omitempty"`
	PrivacyChoicesURL *string `json:"privacyChoicesUrl,omitempty"`
	PrivacyPolicyText *string `json:"privacyPolicyText,omitempty"`
}

type appInfoLocalizationCreate struct {
	Type          resourceType                        `json:"type"`
	Attributes    appInfoLocalizationCreateAttributes `json:"attributes"`
	Relationships appInfoLocalizationRelationships    `json:"relationships"`
}

// appInfoLocalizationUpdateAttributes maps an API attribute name to its new
// value. A nil value is sent as JSON null, which clears the attribute.
type appInfoLocalizationUpdateAttributes map[string]*string

type appInfoLocalizationUpdate struct {
	Type       resourceType                        `json:"type"`
	ID         string                              `json:"id"`
	Attributes appInfoLocalizationUpdateAttributes `json:"attributes"`
}

func (c *apiClient) createAppInfoLocalization(ctx context.Context, appInfoID string, attributes appInfoLocalizationCreateAttributes) (*appInfoLocalizationResource, error) {
	out := &document[appInfoLocalizationResource]{}
	in := document[appInfoLocalizationCreate]{Data: appInfoLocalizationCreate{
		Type:       resourceTypeAppInfoLocalizations,
		Attributes: attributes,
		Relationships: appInfoLocalizationRelationships{
			AppInfo: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeAppInfos, ID: appInfoID}},
		},
	}}
	if err := c.post(ctx, "/v1/appInfoLocalizations", in, out); err != nil {
		return nil, err
	}
	out.Data.Relationships.AppInfo.Data = &resourceIdentifier{Type: resourceTypeAppInfos, ID: appInfoID}
	return &out.Data, nil
}

func (c *apiClient) getAppInfoLocalization(ctx context.Context, id string) (*appInfoLocalizationResource, error) {
	out := &document[appInfoLocalizationResource]{}
	if err := c.get(ctx, "/v1/appInfoLocalizations/"+url.PathEscape(id), url.Values{"include": {"appInfo"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateAppInfoLocalization(ctx context.Context, id string, attributes appInfoLocalizationUpdateAttributes) (*appInfoLocalizationResource, error) {
	out := &document[appInfoLocalizationResource]{}
	in := document[appInfoLocalizationUpdate]{Data: appInfoLocalizationUpdate{Type: resourceTypeAppInfoLocalizations, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/appInfoLocalizations/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteAppInfoLocalization(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/appInfoLocalizations/"+url.PathEscape(id), nil)
}

// findAppInfoLocalizationByLocale lists every localization of the appInfo and
// matches the locale exactly, so it never depends on how the server applies
// the filter[locale] query. It returns nil when there is none.
func (c *apiClient) findAppInfoLocalizationByLocale(ctx context.Context, appInfoID, locale string) (*appInfoLocalizationResource, error) {
	items, err := listAll[appInfoLocalizationResource](ctx, c, "/v1/appInfos/"+url.PathEscape(appInfoID)+"/appInfoLocalizations", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Attributes.Locale == locale {
			item := items[i]
			item.Relationships.AppInfo.Data = &resourceIdentifier{Type: resourceTypeAppInfos, ID: appInfoID}
			return &item, nil
		}
	}
	return nil, nil
}

// ---- ageRatingDeclarations ----

type ageRatingDeclarationResource struct {
	Type resourceType `json:"type"`
	ID   string       `json:"id"`
	// Attributes keeps the raw JSON values: booleans, strings or null.
	Attributes map[string]any `json:"attributes"`
}

type ageRatingDeclarationUpdate struct {
	Type       resourceType   `json:"type"`
	ID         string         `json:"id"`
	Attributes map[string]any `json:"attributes"`
}

func (c *apiClient) getAgeRatingDeclarationForAppInfo(ctx context.Context, appInfoID string) (*ageRatingDeclarationResource, error) {
	out := &document[ageRatingDeclarationResource]{}
	if err := c.get(ctx, "/v1/appInfos/"+url.PathEscape(appInfoID)+"/ageRatingDeclaration", nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateAgeRatingDeclaration(ctx context.Context, id string, attributes map[string]any) error {
	in := document[ageRatingDeclarationUpdate]{Data: ageRatingDeclarationUpdate{Type: resourceTypeAgeRatingDeclaration, ID: id, Attributes: attributes}}
	return c.patch(ctx, "/v1/ageRatingDeclarations/"+url.PathEscape(id), in, &document[ageRatingDeclarationResource]{})
}

// ---- appAvailabilities (v2) and territoryAvailabilities ----

type appAvailabilityAttributes struct {
	AvailableInNewTerritories bool `json:"availableInNewTerritories"`
}

type appAvailabilityResource struct {
	Type       resourceType              `json:"type"`
	ID         string                    `json:"id"`
	Attributes appAvailabilityAttributes `json:"attributes"`
}

type territoryAvailabilityAttributes struct {
	Available bool `json:"available"`
}

type territoryAvailabilityRelationships struct {
	Territory toOneRelationship `json:"territory"`
}

type territoryAvailabilityResource struct {
	Type          resourceType                       `json:"type"`
	ID            string                             `json:"id"`
	Attributes    territoryAvailabilityAttributes    `json:"attributes"`
	Relationships territoryAvailabilityRelationships `json:"relationships"`
}

type territoryResource struct {
	ID string `json:"id"`
}

type appAvailabilityCreateRelationships struct {
	App                     toOneRelationship `json:"app"`
	TerritoryAvailabilities struct {
		Data []resourceIdentifier `json:"data"`
	} `json:"territoryAvailabilities"`
}

type appAvailabilityCreate struct {
	Type          resourceType                       `json:"type"`
	Attributes    appAvailabilityAttributes          `json:"attributes"`
	Relationships appAvailabilityCreateRelationships `json:"relationships"`
}

type territoryAvailabilityInclude struct {
	Type          resourceType                       `json:"type"`
	ID            string                             `json:"id"`
	Attributes    territoryAvailabilityAttributes    `json:"attributes"`
	Relationships territoryAvailabilityRelationships `json:"relationships"`
}

type appAvailabilityCreateDocument struct {
	Data     appAvailabilityCreate          `json:"data"`
	Included []territoryAvailabilityInclude `json:"included"`
}

type territoryAvailabilityUpdate struct {
	Type       resourceType                    `json:"type"`
	ID         string                          `json:"id"`
	Attributes territoryAvailabilityAttributes `json:"attributes"`
}

// getAppAvailabilityForApp returns the availability of the app, or nil when
// the app has none yet, which App Store Connect reports as not found.
func (c *apiClient) getAppAvailabilityForApp(ctx context.Context, appID string) (*appAvailabilityResource, error) {
	out := &document[appAvailabilityResource]{}
	if err := c.get(ctx, "/v1/apps/"+url.PathEscape(appID)+"/appAvailabilityV2", nil, out); err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getAppAvailability(ctx context.Context, id string) (*appAvailabilityResource, error) {
	out := &document[appAvailabilityResource]{}
	if err := c.get(ctx, "/v2/appAvailabilities/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) listTerritoryIDs(ctx context.Context) ([]string, error) {
	items, err := listAll[territoryResource](ctx, c, "/v1/territories", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// createAppAvailability creates the availability of an app once, sending a
// territory availability for every territory in allTerritories, available only
// for those in available.
func (c *apiClient) createAppAvailability(ctx context.Context, appID string, availableInNewTerritories bool, allTerritories []string, available map[string]bool) (*appAvailabilityResource, error) {
	in := appAvailabilityCreateDocument{Data: appAvailabilityCreate{
		Type:       resourceTypeAppAvailabilities,
		Attributes: appAvailabilityAttributes{AvailableInNewTerritories: availableInNewTerritories},
	}}
	in.Data.Relationships.App = toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeApps, ID: appID}}
	in.Data.Relationships.TerritoryAvailabilities.Data = []resourceIdentifier{}
	in.Included = []territoryAvailabilityInclude{}
	for _, territory := range allTerritories {
		localID := "${" + territory + "}"
		in.Data.Relationships.TerritoryAvailabilities.Data = append(in.Data.Relationships.TerritoryAvailabilities.Data, resourceIdentifier{Type: resourceTypeTerritoryAvailabilty, ID: localID})
		in.Included = append(in.Included, territoryAvailabilityInclude{
			Type:       resourceTypeTerritoryAvailabilty,
			ID:         localID,
			Attributes: territoryAvailabilityAttributes{Available: available[territory]},
			Relationships: territoryAvailabilityRelationships{
				Territory: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeTerritories, ID: territory}},
			},
		})
	}
	out := &document[appAvailabilityResource]{}
	if err := c.post(ctx, "/v2/appAvailabilities", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) listTerritoryAvailabilities(ctx context.Context, availabilityID string) ([]territoryAvailabilityResource, error) {
	return listAll[territoryAvailabilityResource](ctx, c, "/v2/appAvailabilities/"+url.PathEscape(availabilityID)+"/territoryAvailabilities", url.Values{
		"include": {"territory"},
		"limit":   {"200"},
	})
}

func (c *apiClient) setTerritoryAvailable(ctx context.Context, id string, available bool) error {
	in := document[territoryAvailabilityUpdate]{Data: territoryAvailabilityUpdate{
		Type:       resourceTypeTerritoryAvailabilty,
		ID:         id,
		Attributes: territoryAvailabilityAttributes{Available: available},
	}}
	return c.patch(ctx, "/v1/territoryAvailabilities/"+url.PathEscape(id), in, &document[territoryAvailabilityResource]{})
}
