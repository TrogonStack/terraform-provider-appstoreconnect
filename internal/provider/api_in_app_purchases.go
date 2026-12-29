package provider

import (
	"context"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"time"
)

const (
	resourceTypeInAppPurchases              resourceType = "inAppPurchases"
	resourceTypeInAppPurchaseLocalizations  resourceType = "inAppPurchaseLocalizations"
	resourceTypeInAppPurchasePriceSchedules resourceType = "inAppPurchasePriceSchedules"
	resourceTypeInAppPurchasePrices         resourceType = "inAppPurchasePrices"
	resourceTypeInAppPurchasePricePoints    resourceType = "inAppPurchasePricePoints"
	resourceTypeInAppPurchaseAvailabilities resourceType = "inAppPurchaseAvailabilities"
)

// inAppPurchaseTypes are the values of the inAppPurchaseType attribute the
// specification accepts when an in-app purchase is created.
var inAppPurchaseTypes = []string{"CONSUMABLE", "NON_CONSUMABLE", "NON_RENEWING_SUBSCRIPTION"}

// ---- inAppPurchases (v2) ----

type inAppPurchaseAttributes struct {
	Name              string `json:"name"`
	ProductID         string `json:"productId"`
	InAppPurchaseType string `json:"inAppPurchaseType"`
	State             string `json:"state"`
	ReviewNote        string `json:"reviewNote"`
	FamilySharable    bool   `json:"familySharable"`
}

type inAppPurchaseResource struct {
	Type       resourceType            `json:"type"`
	ID         string                  `json:"id"`
	Attributes inAppPurchaseAttributes `json:"attributes"`
}

type inAppPurchaseCreateAttributes struct {
	Name              string  `json:"name"`
	ProductID         string  `json:"productId"`
	InAppPurchaseType string  `json:"inAppPurchaseType"`
	ReviewNote        *string `json:"reviewNote,omitempty"`
	FamilySharable    *bool   `json:"familySharable,omitempty"`
}

type inAppPurchaseCreateRelationships struct {
	App toOneRelationship `json:"app"`
}

type inAppPurchaseCreate struct {
	Type          resourceType                     `json:"type"`
	Attributes    inAppPurchaseCreateAttributes    `json:"attributes"`
	Relationships inAppPurchaseCreateRelationships `json:"relationships"`
}

// inAppPurchaseUpdateAttributes maps an API attribute name to its new value: a
// string, a boolean, or nil, which is sent as JSON null and clears it.
type inAppPurchaseUpdateAttributes map[string]any

type inAppPurchaseUpdate struct {
	Type       resourceType                  `json:"type"`
	ID         string                        `json:"id"`
	Attributes inAppPurchaseUpdateAttributes `json:"attributes"`
}

func (c *apiClient) createInAppPurchase(ctx context.Context, appID string, attributes inAppPurchaseCreateAttributes) (*inAppPurchaseResource, error) {
	out := &document[inAppPurchaseResource]{}
	in := document[inAppPurchaseCreate]{Data: inAppPurchaseCreate{
		Type:       resourceTypeInAppPurchases,
		Attributes: attributes,
		Relationships: inAppPurchaseCreateRelationships{
			App: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeApps, ID: appID}},
		},
	}}
	if err := c.post(ctx, "/v2/inAppPurchases", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getInAppPurchase(ctx context.Context, id string) (*inAppPurchaseResource, error) {
	out := &document[inAppPurchaseResource]{}
	if err := c.get(ctx, "/v2/inAppPurchases/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateInAppPurchase(ctx context.Context, id string, attributes inAppPurchaseUpdateAttributes) (*inAppPurchaseResource, error) {
	out := &document[inAppPurchaseResource]{}
	in := document[inAppPurchaseUpdate]{Data: inAppPurchaseUpdate{Type: resourceTypeInAppPurchases, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v2/inAppPurchases/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteInAppPurchase(ctx context.Context, id string) error {
	return c.delete(ctx, "/v2/inAppPurchases/"+url.PathEscape(id), nil)
}

// findInAppPurchase lists every in-app purchase of the app and returns the one
// whose ID or product ID is exactly key, or nil when there is none. Matching
// on the client keeps it independent of how the server applies filters.
func (c *apiClient) findInAppPurchase(ctx context.Context, appID, key string, allowAppleID bool) (*inAppPurchaseResource, error) {
	items, err := listAll[inAppPurchaseResource](ctx, c, "/v1/apps/"+url.PathEscape(appID)+"/inAppPurchasesV2", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	return matchInAppPurchase(items, key, allowAppleID)
}

func matchInAppPurchase(items []inAppPurchaseResource, key string, allowAppleID bool) (*inAppPurchaseResource, error) {
	var match *inAppPurchaseResource
	for i := range items {
		if items[i].Attributes.ProductID == key || (allowAppleID && items[i].ID == key) {
			if match != nil {
				return nil, fmt.Errorf("ambiguous purchase identifier %q: import by an unambiguous ID", key)
			}
			match = &items[i]
		}
	}
	return match, nil
}

// ---- inAppPurchaseLocalizations ----

type inAppPurchaseLocalizationAttributes struct {
	Locale      string `json:"locale"`
	Name        string `json:"name"`
	Description string `json:"description"`
	State       string `json:"state"`
}

type inAppPurchaseLocalizationRelationships struct {
	InAppPurchaseV2 toOneRelationship `json:"inAppPurchaseV2"`
}

type inAppPurchaseLocalizationResource struct {
	Type          resourceType                           `json:"type"`
	ID            string                                 `json:"id"`
	Attributes    inAppPurchaseLocalizationAttributes    `json:"attributes"`
	Relationships inAppPurchaseLocalizationRelationships `json:"relationships"`
}

type inAppPurchaseLocalizationCreateAttributes struct {
	Locale      string  `json:"locale"`
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type inAppPurchaseLocalizationCreate struct {
	Type          resourceType                              `json:"type"`
	Attributes    inAppPurchaseLocalizationCreateAttributes `json:"attributes"`
	Relationships inAppPurchaseLocalizationRelationships    `json:"relationships"`
}

// inAppPurchaseLocalizationUpdateAttributes maps an API attribute name to its
// new value. A nil value is sent as JSON null, which clears the attribute.
type inAppPurchaseLocalizationUpdateAttributes map[string]*string

type inAppPurchaseLocalizationUpdate struct {
	Type       resourceType                              `json:"type"`
	ID         string                                    `json:"id"`
	Attributes inAppPurchaseLocalizationUpdateAttributes `json:"attributes"`
}

func inAppPurchaseLink(id string) toOneRelationship {
	return toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeInAppPurchases, ID: id}}
}

func (c *apiClient) createInAppPurchaseLocalization(ctx context.Context, inAppPurchaseID string, attributes inAppPurchaseLocalizationCreateAttributes) (*inAppPurchaseLocalizationResource, error) {
	out := &document[inAppPurchaseLocalizationResource]{}
	in := document[inAppPurchaseLocalizationCreate]{Data: inAppPurchaseLocalizationCreate{
		Type:          resourceTypeInAppPurchaseLocalizations,
		Attributes:    attributes,
		Relationships: inAppPurchaseLocalizationRelationships{InAppPurchaseV2: inAppPurchaseLink(inAppPurchaseID)},
	}}
	if err := c.post(ctx, "/v1/inAppPurchaseLocalizations", in, out); err != nil {
		return nil, err
	}
	out.Data.Relationships.InAppPurchaseV2 = inAppPurchaseLink(inAppPurchaseID)
	return &out.Data, nil
}

func (c *apiClient) getInAppPurchaseLocalization(ctx context.Context, id string) (*inAppPurchaseLocalizationResource, error) {
	out := &document[inAppPurchaseLocalizationResource]{}
	if err := c.get(ctx, "/v1/inAppPurchaseLocalizations/"+url.PathEscape(id), url.Values{"include": {"inAppPurchaseV2"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateInAppPurchaseLocalization(ctx context.Context, id string, attributes inAppPurchaseLocalizationUpdateAttributes) (*inAppPurchaseLocalizationResource, error) {
	out := &document[inAppPurchaseLocalizationResource]{}
	in := document[inAppPurchaseLocalizationUpdate]{Data: inAppPurchaseLocalizationUpdate{Type: resourceTypeInAppPurchaseLocalizations, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/inAppPurchaseLocalizations/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteInAppPurchaseLocalization(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/inAppPurchaseLocalizations/"+url.PathEscape(id), nil)
}

// findInAppPurchaseLocalizationByLocale lists every localization of the
// in-app purchase and matches the locale exactly. It returns nil when there is
// none.
func (c *apiClient) findInAppPurchaseLocalizationByLocale(ctx context.Context, inAppPurchaseID, locale string) (*inAppPurchaseLocalizationResource, error) {
	items, err := listAll[inAppPurchaseLocalizationResource](ctx, c, "/v2/inAppPurchases/"+url.PathEscape(inAppPurchaseID)+"/inAppPurchaseLocalizations", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Attributes.Locale == locale {
			item := items[i]
			item.Relationships.InAppPurchaseV2 = inAppPurchaseLink(inAppPurchaseID)
			return &item, nil
		}
	}
	return nil, nil
}

// ---- inAppPurchasePriceSchedules ----

type inAppPurchasePriceScheduleRelationships struct {
	BaseTerritory toOneRelationship `json:"baseTerritory"`
}

type inAppPurchasePriceScheduleResource struct {
	Type          resourceType                            `json:"type"`
	ID            string                                  `json:"id"`
	Relationships inAppPurchasePriceScheduleRelationships `json:"relationships"`
}

type inAppPurchasePriceAttributes struct {
	StartDate *string `json:"startDate"`
	EndDate   *string `json:"endDate"`
	Manual    bool    `json:"manual"`
}

type inAppPurchasePriceRelationships struct {
	InAppPurchasePricePoint toOneRelationship `json:"inAppPurchasePricePoint"`
	Territory               toOneRelationship `json:"territory"`
}

type inAppPurchasePriceResource struct {
	Type          resourceType                    `json:"type"`
	ID            string                          `json:"id"`
	Attributes    inAppPurchasePriceAttributes    `json:"attributes"`
	Relationships inAppPurchasePriceRelationships `json:"relationships"`
}

type inAppPurchasePricePointAttributes struct {
	CustomerPrice string `json:"customerPrice"`
	Proceeds      string `json:"proceeds"`
}

type inAppPurchasePricePointResource struct {
	Type       resourceType                      `json:"type"`
	ID         string                            `json:"id"`
	Attributes inAppPurchasePricePointAttributes `json:"attributes"`
}

type inAppPurchasePriceScheduleCreateRelationships struct {
	InAppPurchase toOneRelationship `json:"inAppPurchase"`
	BaseTerritory toOneRelationship `json:"baseTerritory"`
	ManualPrices  struct {
		Data []resourceIdentifier `json:"data"`
	} `json:"manualPrices"`
}

type inAppPurchasePriceScheduleCreate struct {
	Type          resourceType                                  `json:"type"`
	Relationships inAppPurchasePriceScheduleCreateRelationships `json:"relationships"`
}

type inAppPurchasePriceInlineCreateAttributes struct {
	StartDate *string `json:"startDate"`
}

type inAppPurchasePriceInlineCreateRelationships struct {
	InAppPurchaseV2         toOneRelationship `json:"inAppPurchaseV2"`
	InAppPurchasePricePoint toOneRelationship `json:"inAppPurchasePricePoint"`
}

type inAppPurchasePriceInlineCreate struct {
	Type          resourceType                                `json:"type"`
	ID            string                                      `json:"id"`
	Attributes    inAppPurchasePriceInlineCreateAttributes    `json:"attributes"`
	Relationships inAppPurchasePriceInlineCreateRelationships `json:"relationships"`
}

type inAppPurchasePriceScheduleCreateDocument struct {
	Data     inAppPurchasePriceScheduleCreate `json:"data"`
	Included []inAppPurchasePriceInlineCreate `json:"included"`
}

// getInAppPurchasePriceScheduleFor returns the price schedule of the in-app
// purchase, or nil when it has none yet, which App Store Connect reports as
// not found or as null data.
func (c *apiClient) getInAppPurchasePriceScheduleFor(ctx context.Context, inAppPurchaseID string) (*inAppPurchasePriceScheduleResource, error) {
	out := &document[*inAppPurchasePriceScheduleResource]{}
	if err := c.get(ctx, "/v2/inAppPurchases/"+url.PathEscape(inAppPurchaseID)+"/iapPriceSchedule", url.Values{"include": {"baseTerritory"}}, out); err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return out.Data, nil
}

func (c *apiClient) getInAppPurchasePriceSchedule(ctx context.Context, id string) (*inAppPurchasePriceScheduleResource, error) {
	out := &document[inAppPurchasePriceScheduleResource]{}
	if err := c.get(ctx, "/v1/inAppPurchasePriceSchedules/"+url.PathEscape(id), url.Values{"include": {"baseTerritory"}}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// createInAppPurchasePriceSchedule sends a price schedule with one manual
// price, the given price point, starting at once. App Store Connect replaces
// the schedule of the in-app purchase with the one sent.
func (c *apiClient) createInAppPurchasePriceSchedule(ctx context.Context, inAppPurchaseID, baseTerritory, pricePointID string) (*inAppPurchasePriceScheduleResource, error) {
	const localID = "${price}"
	in := inAppPurchasePriceScheduleCreateDocument{Data: inAppPurchasePriceScheduleCreate{Type: resourceTypeInAppPurchasePriceSchedules}}
	in.Data.Relationships.InAppPurchase = inAppPurchaseLink(inAppPurchaseID)
	in.Data.Relationships.BaseTerritory = toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeTerritories, ID: baseTerritory}}
	in.Data.Relationships.ManualPrices.Data = []resourceIdentifier{{Type: resourceTypeInAppPurchasePrices, ID: localID}}
	in.Included = []inAppPurchasePriceInlineCreate{{
		Type: resourceTypeInAppPurchasePrices,
		ID:   localID,
		Relationships: inAppPurchasePriceInlineCreateRelationships{
			InAppPurchaseV2:         inAppPurchaseLink(inAppPurchaseID),
			InAppPurchasePricePoint: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeInAppPurchasePricePoints, ID: pricePointID}},
		},
	}}
	out := &document[inAppPurchasePriceScheduleResource]{}
	if err := c.post(ctx, "/v1/inAppPurchasePriceSchedules", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

type inAppPurchaseManualPricesPage struct {
	Data     []inAppPurchasePriceResource      `json:"data"`
	Included []inAppPurchasePricePointResource `json:"included"`
	Links    pagedLinks                        `json:"links"`
}

// manualPrice is a manual price of a price schedule with its price point.
type manualPrice struct {
	territory     string
	pricePointID  string
	customerPrice string
	startDate     string
	endDate       string
}

// listInAppPurchaseManualPrices returns the manual prices of a price schedule,
// each with the customer price of its price point.
func (c *apiClient) listInAppPurchaseManualPrices(ctx context.Context, scheduleID string) ([]manualPrice, error) {
	var prices []manualPrice
	endpoint := c.endpoint("/v1/inAppPurchasePriceSchedules/"+url.PathEscape(scheduleID)+"/manualPrices", url.Values{
		"include":                          {"inAppPurchasePricePoint,territory"},
		"fields[inAppPurchasePricePoints]": {"customerPrice,proceeds"},
		"limit":                            {"200"},
	})
	for pages := 0; endpoint != ""; pages++ {
		if pages == maxListPages {
			return nil, fmt.Errorf("listing the manual prices of price schedule %s stopped after %d pages without reaching the last page", scheduleID, maxListPages)
		}
		var current inAppPurchaseManualPricesPage
		if err := c.send(ctx, http.MethodGet, endpoint, nil, &current); err != nil {
			return nil, err
		}
		points := map[string]string{}
		for _, item := range current.Included {
			if item.Type == resourceTypeInAppPurchasePricePoints {
				points[item.ID] = item.Attributes.CustomerPrice
			}
		}
		for _, item := range current.Data {
			price := manualPrice{startDate: deref(item.Attributes.StartDate), endDate: deref(item.Attributes.EndDate)}
			if t := item.Relationships.Territory.Data; t != nil {
				price.territory = t.ID
			}
			if p := item.Relationships.InAppPurchasePricePoint.Data; p != nil {
				price.pricePointID = p.ID
				price.customerPrice = points[p.ID]
			}
			prices = append(prices, price)
		}
		next, err := c.nextPage(current.Links.Next)
		if err != nil {
			return nil, err
		}
		endpoint = next
	}
	return prices, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// currentManualPrice returns the manual price of the territory in effect on
// the given day (YYYY-MM-DD), or nil when none is.
func currentManualPrice(prices []manualPrice, territory string, today string) *manualPrice {
	for i := range prices {
		p := prices[i]
		if p.territory != territory {
			continue
		}
		if p.startDate != "" && p.startDate > today {
			continue
		}
		if p.endDate != "" && p.endDate <= today {
			continue
		}
		return &p
	}
	return nil
}

func today() string {
	return time.Now().UTC().Format(time.DateOnly)
}

// findInAppPurchasePricePoint returns the price point of the in-app purchase
// in the territory whose customer price equals price as a decimal number, or
// nil when there is none.
func (c *apiClient) findInAppPurchasePricePoint(ctx context.Context, inAppPurchaseID, territory, price string) (*inAppPurchasePricePointResource, error) {
	items, err := listAll[inAppPurchasePricePointResource](ctx, c, "/v2/inAppPurchases/"+url.PathEscape(inAppPurchaseID)+"/pricePoints", url.Values{
		"filter[territory]": {territory},
		"limit":             {"200"},
	})
	if err != nil {
		return nil, err
	}
	for i := range items {
		if samePrice(items[i].Attributes.CustomerPrice, price) {
			item := items[i]
			return &item, nil
		}
	}
	return nil, nil
}

// samePrice compares two decimal prices exactly, so "8", "8.0" and "8.00" are
// the same price.
func samePrice(a, b string) bool {
	x, ok := new(big.Rat).SetString(a)
	if !ok {
		return false
	}
	y, ok := new(big.Rat).SetString(b)
	if !ok {
		return false
	}
	return x.Cmp(y) == 0
}

// ---- inAppPurchaseAvailabilities ----

type inAppPurchaseAvailabilityAttributes struct {
	AvailableInNewTerritories bool `json:"availableInNewTerritories"`
}

type inAppPurchaseAvailabilityResource struct {
	Type       resourceType                        `json:"type"`
	ID         string                              `json:"id"`
	Attributes inAppPurchaseAvailabilityAttributes `json:"attributes"`
}

type inAppPurchaseAvailabilityCreateRelationships struct {
	InAppPurchase        toOneRelationship `json:"inAppPurchase"`
	AvailableTerritories struct {
		Data []resourceIdentifier `json:"data"`
	} `json:"availableTerritories"`
}

type inAppPurchaseAvailabilityCreate struct {
	Type          resourceType                                 `json:"type"`
	Attributes    inAppPurchaseAvailabilityAttributes          `json:"attributes"`
	Relationships inAppPurchaseAvailabilityCreateRelationships `json:"relationships"`
}

// getInAppPurchaseAvailabilityFor returns the availability of the in-app
// purchase, or nil when it has none yet, which App Store Connect reports as
// not found or as null data.
func (c *apiClient) getInAppPurchaseAvailabilityFor(ctx context.Context, inAppPurchaseID string) (*inAppPurchaseAvailabilityResource, error) {
	out := &document[*inAppPurchaseAvailabilityResource]{}
	if err := c.get(ctx, "/v2/inAppPurchases/"+url.PathEscape(inAppPurchaseID)+"/inAppPurchaseAvailability", nil, out); err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	return out.Data, nil
}

func (c *apiClient) getInAppPurchaseAvailability(ctx context.Context, id string) (*inAppPurchaseAvailabilityResource, error) {
	out := &document[inAppPurchaseAvailabilityResource]{}
	if err := c.get(ctx, "/v1/inAppPurchaseAvailabilities/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) listInAppPurchaseAvailableTerritories(ctx context.Context, availabilityID string) ([]string, error) {
	items, err := listAll[territoryResource](ctx, c, "/v1/inAppPurchaseAvailabilities/"+url.PathEscape(availabilityID)+"/availableTerritories", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		ids = append(ids, item.ID)
	}
	return ids, nil
}

// createInAppPurchaseAvailability sends the availability of the in-app
// purchase. App Store Connect replaces the availability the in-app purchase
// has with the one sent.
func (c *apiClient) createInAppPurchaseAvailability(ctx context.Context, inAppPurchaseID string, availableInNewTerritories bool, territories []string) (*inAppPurchaseAvailabilityResource, error) {
	in := document[inAppPurchaseAvailabilityCreate]{Data: inAppPurchaseAvailabilityCreate{
		Type:       resourceTypeInAppPurchaseAvailabilities,
		Attributes: inAppPurchaseAvailabilityAttributes{AvailableInNewTerritories: availableInNewTerritories},
	}}
	in.Data.Relationships.InAppPurchase = inAppPurchaseLink(inAppPurchaseID)
	in.Data.Relationships.AvailableTerritories.Data = []resourceIdentifier{}
	for _, territory := range territories {
		in.Data.Relationships.AvailableTerritories.Data = append(in.Data.Relationships.AvailableTerritories.Data, resourceIdentifier{Type: resourceTypeTerritories, ID: territory})
	}
	out := &document[inAppPurchaseAvailabilityResource]{}
	if err := c.post(ctx, "/v1/inAppPurchaseAvailabilities", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// App Store Connect replaces the entire schedule, including prices the
// Terraform model cannot express. Only one open-ended base price is safe.
func canReplaceManualPrice(prices []manualPrice, territory, pricePointID, day string) bool {
	if territory == "" || pricePointID == "" {
		return false
	}
	found := false
	for _, price := range prices {
		if price.endDate != "" && price.endDate <= day {
			continue
		}
		if found || price.territory != territory || price.pricePointID != pricePointID || price.startDate > day || price.endDate != "" {
			return false
		}
		found = true
	}
	return found
}
