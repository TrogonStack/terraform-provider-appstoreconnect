package provider

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// fakeInAppPurchases is the in-memory state behind the inAppPurchases,
// inAppPurchaseLocalizations, inAppPurchasePriceSchedules and
// inAppPurchaseAvailabilities endpoints. Its fields are guarded by the fake's
// mutex. A price schedule and an availability share the ID of their in-app
// purchase, as they do in App Store Connect.
type fakeInAppPurchases struct {
	purchases      map[string]*fakeInAppPurchase
	localizations  map[string]*fakeInAppPurchaseLocalization
	schedules      map[string]*fakeInAppPurchasePriceSchedule // by in-app purchase ID
	availabilities map[string]*fakeInAppPurchaseAvailability  // by in-app purchase ID

	// missingAsNull makes the iapPriceSchedule and inAppPurchaseAvailability
	// relationships of a purchase that has none answer with null data rather
	// than not found.
	missingAsNull        bool
	refuseNewTerritories bool

	// refusedTerritories are left out of an availability the fake stores.
	refusedTerritories []string

	purchaseCreates      int
	lastPurchaseUpdate   inAppPurchaseUpdateAttributes
	lastLocalizationEdit inAppPurchaseLocalizationUpdateAttributes
	scheduleCreates      int
	availabilityCreates  int
}

type fakeInAppPurchase struct {
	appID      string
	attributes inAppPurchaseAttributes
}

type fakeInAppPurchaseLocalization struct {
	purchaseID string
	attributes inAppPurchaseLocalizationAttributes
}

type fakeInAppPurchasePriceSchedule struct {
	baseTerritory string
	manualPrices  []fakeManualPrice
}

type fakeManualPrice struct {
	territory    string
	pricePointID string
	startDate    string
	endDate      string
}

type fakeInAppPurchaseAvailability struct {
	availableInNewTerritories bool
	territories               []string
}

// fakePriceTiers are the customer prices of every territory's price points.
var fakePriceTiers = []string{"0.0", "0.99", "1.99", "4.99", "7.99", "8.0", "9.99"}

func fakePricePointID(purchaseID, territory string, tier int) string {
	return fmt.Sprintf("PP-%s-%s-%d", purchaseID, territory, tier)
}

// fakePricePoint returns the territory and customer price of a price point ID
// made by fakePricePointID.
func fakePricePoint(id string) (territory, price string, ok bool) {
	parts := strings.Split(id, "-")
	if len(parts) != 4 || parts[0] != "PP" {
		return "", "", false
	}
	tier, err := strconv.Atoi(parts[3])
	if err != nil || tier < 0 || tier >= len(fakePriceTiers) {
		return "", "", false
	}
	return parts[2], fakePriceTiers[tier], true
}

func (f *fakeAppStoreConnect) initInAppPurchases() {
	f.initAppMetadata()
	if f.inAppPurchases.purchases == nil {
		f.inAppPurchases.purchases = map[string]*fakeInAppPurchase{}
		f.inAppPurchases.localizations = map[string]*fakeInAppPurchaseLocalization{}
		f.inAppPurchases.schedules = map[string]*fakeInAppPurchasePriceSchedule{}
		f.inAppPurchases.availabilities = map[string]*fakeInAppPurchaseAvailability{}
	}
}

func (f *fakeAppStoreConnect) registerInAppPurchaseRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/apps/{id}/inAppPurchasesV2", f.listAppInAppPurchases)
	mux.HandleFunc("POST /v2/inAppPurchases", f.createInAppPurchase)
	mux.HandleFunc("GET /v2/inAppPurchases/{id}", f.getInAppPurchase)
	mux.HandleFunc("PATCH /v2/inAppPurchases/{id}", f.updateInAppPurchase)
	mux.HandleFunc("DELETE /v2/inAppPurchases/{id}", f.deleteInAppPurchase)

	mux.HandleFunc("GET /v2/inAppPurchases/{id}/inAppPurchaseLocalizations", f.listInAppPurchaseLocalizations)
	mux.HandleFunc("POST /v1/inAppPurchaseLocalizations", f.createInAppPurchaseLocalization)
	mux.HandleFunc("GET /v1/inAppPurchaseLocalizations/{id}", f.getInAppPurchaseLocalization)
	mux.HandleFunc("PATCH /v1/inAppPurchaseLocalizations/{id}", f.updateInAppPurchaseLocalization)
	mux.HandleFunc("DELETE /v1/inAppPurchaseLocalizations/{id}", f.deleteInAppPurchaseLocalization)

	mux.HandleFunc("GET /v2/inAppPurchases/{id}/pricePoints", f.listInAppPurchasePricePoints)
	mux.HandleFunc("GET /v2/inAppPurchases/{id}/iapPriceSchedule", f.getInAppPurchaseIapPriceSchedule)
	mux.HandleFunc("POST /v1/inAppPurchasePriceSchedules", f.createInAppPurchasePriceSchedule)
	mux.HandleFunc("GET /v1/inAppPurchasePriceSchedules/{id}", f.getInAppPurchasePriceSchedule)
	mux.HandleFunc("GET /v1/inAppPurchasePriceSchedules/{id}/manualPrices", f.listInAppPurchaseManualPrices)

	mux.HandleFunc("GET /v2/inAppPurchases/{id}/inAppPurchaseAvailability", f.getInAppPurchaseInAppPurchaseAvailability)
	mux.HandleFunc("POST /v1/inAppPurchaseAvailabilities", f.createInAppPurchaseAvailability)
	mux.HandleFunc("GET /v1/inAppPurchaseAvailabilities/{id}", f.getInAppPurchaseAvailability)
	mux.HandleFunc("GET /v1/inAppPurchaseAvailabilities/{id}/availableTerritories", f.listInAppPurchaseAvailableTerritories)
}

// ---- test setup helpers ----

func (f *fakeAppStoreConnect) addInAppPurchase(appID string, attributes inAppPurchaseAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := f.newID("IAP")
	if attributes.State == "" {
		attributes.State = "MISSING_METADATA"
	}
	f.inAppPurchases.purchases[id] = &fakeInAppPurchase{appID: appID, attributes: attributes}
	return id
}

func (f *fakeAppStoreConnect) addInAppPurchaseLocalization(purchaseID string, attributes inAppPurchaseLocalizationAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := f.newID("IAPL")
	f.inAppPurchases.localizations[id] = &fakeInAppPurchaseLocalization{purchaseID: purchaseID, attributes: attributes}
	return id
}

// setInAppPurchasePrice gives the purchase a schedule with one manual price in
// the base territory at the given tier of fakePriceTiers.
func (f *fakeAppStoreConnect) setInAppPurchasePrice(purchaseID, territory string, tier int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	f.inAppPurchases.schedules[purchaseID] = &fakeInAppPurchasePriceSchedule{
		baseTerritory: territory,
		manualPrices:  []fakeManualPrice{{territory: territory, pricePointID: fakePricePointID(purchaseID, territory, tier)}},
	}
}

func (f *fakeAppStoreConnect) setInAppPurchaseAvailability(purchaseID string, availableInNewTerritories bool, territories ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	f.inAppPurchases.availabilities[purchaseID] = &fakeInAppPurchaseAvailability{availableInNewTerritories: availableInNewTerritories, territories: slices.Sorted(slices.Values(territories))}
}

// ---- inAppPurchases ----

func (f *fakeAppStoreConnect) inAppPurchaseResource(id string) inAppPurchaseResource {
	return inAppPurchaseResource{Type: resourceTypeInAppPurchases, ID: id, Attributes: f.inAppPurchases.purchases[id].attributes}
}

func (f *fakeAppStoreConnect) productIDTaken(productID string) bool {
	for _, p := range f.inAppPurchases.purchases {
		if p.attributes.ProductID == productID {
			return true
		}
	}
	return false
}

func (f *fakeAppStoreConnect) listAppInAppPurchases(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	appID := r.PathValue("id")
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	out := []inAppPurchaseResource{}
	for _, id := range slices.Sorted(maps.Keys(f.inAppPurchases.purchases)) {
		if f.inAppPurchases.purchases[id].appID == appID {
			out = append(out, f.inAppPurchaseResource(id))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) createInAppPurchase(w http.ResponseWriter, r *http.Request) {
	var in document[inAppPurchaseCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	if in.Data.Type != resourceTypeInAppPurchases || in.Data.Relationships.App.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type inAppPurchases and an app relationship are required")
		return
	}
	appID := in.Data.Relationships.App.Data.ID
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	a := in.Data.Attributes
	if !slices.Contains(inAppPurchaseTypes, a.InAppPurchaseType) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "unknown inAppPurchaseType")
		return
	}
	if f.productIDTaken(a.ProductID) {
		writeAttributeConflict(w, "productId", "The product ID has already been used.")
		return
	}
	failure := f.createFailure
	f.createFailure = createSucceeds
	if failure == createFailsBeforePersisting {
		writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR", "injected failure")
		return
	}
	attributes := inAppPurchaseAttributes{Name: a.Name, ProductID: a.ProductID, InAppPurchaseType: a.InAppPurchaseType, State: "MISSING_METADATA"}
	setIfPresent(&attributes.ReviewNote, a.ReviewNote)
	setIfPresent(&attributes.FamilySharable, a.FamilySharable)
	id := f.newID("IAP")
	f.inAppPurchases.purchases[id] = &fakeInAppPurchase{appID: appID, attributes: attributes}
	f.inAppPurchases.purchaseCreates++
	if failure == createFailsAfterPersisting {
		writeError(w, http.StatusInternalServerError, "UNEXPECTED_ERROR", "injected failure")
		return
	}
	writeJSON(w, http.StatusCreated, document[inAppPurchaseResource]{Data: f.inAppPurchaseResource(id)})
}

func (f *fakeAppStoreConnect) getInAppPurchase(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[id]; !ok {
		writeNotFound(w, "inAppPurchases", id)
		return
	}
	if r.URL.Query().Has("include") {
		writeError(w, http.StatusBadRequest, "PARAMETER_ERROR.INVALID", "The relationship cannot be included")
		return
	}
	writeJSON(w, http.StatusOK, document[inAppPurchaseResource]{Data: f.inAppPurchaseResource(id)})
}

func (f *fakeAppStoreConnect) updateInAppPurchase(w http.ResponseWriter, r *http.Request) {
	var in document[inAppPurchaseUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	purchase, ok := f.inAppPurchases.purchases[id]
	if !ok {
		writeNotFound(w, "inAppPurchases", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeInAppPurchases {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this in-app purchase")
		return
	}
	for name, value := range in.Data.Attributes {
		switch name {
		case "name":
			s, _ := value.(string)
			purchase.attributes.Name = s
		case "reviewNote":
			s, _ := value.(string)
			purchase.attributes.ReviewNote = s
		case "familySharable":
			b, isBool := value.(bool)
			if !isBool {
				writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.TYPE", "familySharable must be a boolean")
				return
			}
			purchase.attributes.FamilySharable = b
		default:
			writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", fmt.Sprintf("attribute %s cannot be updated", name))
			return
		}
	}
	f.inAppPurchases.lastPurchaseUpdate = in.Data.Attributes
	writeJSON(w, http.StatusOK, document[inAppPurchaseResource]{Data: f.inAppPurchaseResource(id)})
}

func (f *fakeAppStoreConnect) deleteInAppPurchase(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[id]; !ok {
		writeNotFound(w, "inAppPurchases", id)
		return
	}
	delete(f.inAppPurchases.purchases, id)
	delete(f.inAppPurchases.schedules, id)
	delete(f.inAppPurchases.availabilities, id)
	for lid, l := range f.inAppPurchases.localizations {
		if l.purchaseID == id {
			delete(f.inAppPurchases.localizations, lid)
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- inAppPurchaseLocalizations ----

func (f *fakeAppStoreConnect) inAppPurchaseLocalizationResource(id string, includePurchase bool) inAppPurchaseLocalizationResource {
	l := f.inAppPurchases.localizations[id]
	out := inAppPurchaseLocalizationResource{Type: resourceTypeInAppPurchaseLocalizations, ID: id, Attributes: l.attributes}
	if includePurchase {
		out.Relationships.InAppPurchaseV2 = inAppPurchaseLink(l.purchaseID)
	}
	return out
}

func (f *fakeAppStoreConnect) listInAppPurchaseLocalizations(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	purchaseID := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	out := []inAppPurchaseLocalizationResource{}
	for _, id := range slices.Sorted(maps.Keys(f.inAppPurchases.localizations)) {
		if f.inAppPurchases.localizations[id].purchaseID == purchaseID {
			out = append(out, f.inAppPurchaseLocalizationResource(id, false))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) createInAppPurchaseLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[inAppPurchaseLocalizationCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	link := in.Data.Relationships.InAppPurchaseV2.Data
	if in.Data.Type != resourceTypeInAppPurchaseLocalizations || link == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type inAppPurchaseLocalizations and an inAppPurchaseV2 relationship are required")
		return
	}
	if _, ok := f.inAppPurchases.purchases[link.ID]; !ok {
		writeNotFound(w, "inAppPurchases", link.ID)
		return
	}
	for _, l := range f.inAppPurchases.localizations {
		if l.purchaseID == link.ID && l.attributes.Locale == in.Data.Attributes.Locale {
			writeAttributeConflict(w, "locale", "A localization for this locale already exists.")
			return
		}
	}
	attributes := inAppPurchaseLocalizationAttributes{Locale: in.Data.Attributes.Locale, Name: in.Data.Attributes.Name, State: "PREPARE_FOR_SUBMISSION"}
	setIfPresent(&attributes.Description, in.Data.Attributes.Description)
	id := f.newID("IAPL")
	f.inAppPurchases.localizations[id] = &fakeInAppPurchaseLocalization{purchaseID: link.ID, attributes: attributes}
	writeJSON(w, http.StatusCreated, document[inAppPurchaseLocalizationResource]{Data: f.inAppPurchaseLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) getInAppPurchaseLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.localizations[id]; !ok {
		writeNotFound(w, "inAppPurchaseLocalizations", id)
		return
	}
	writeJSON(w, http.StatusOK, document[inAppPurchaseLocalizationResource]{Data: f.inAppPurchaseLocalizationResource(id, includesRelationship(r, "inAppPurchaseV2"))})
}

func (f *fakeAppStoreConnect) updateInAppPurchaseLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[inAppPurchaseLocalizationUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	l, ok := f.inAppPurchases.localizations[id]
	if !ok {
		writeNotFound(w, "inAppPurchaseLocalizations", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeInAppPurchaseLocalizations {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this localization")
		return
	}
	for name, value := range in.Data.Attributes {
		v := ""
		if value != nil {
			v = *value
		}
		switch name {
		case "name":
			l.attributes.Name = v
		case "description":
			l.attributes.Description = v
		default:
			writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", fmt.Sprintf("attribute %s cannot be updated", name))
			return
		}
	}
	f.inAppPurchases.lastLocalizationEdit = in.Data.Attributes
	writeJSON(w, http.StatusOK, document[inAppPurchaseLocalizationResource]{Data: f.inAppPurchaseLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) deleteInAppPurchaseLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.localizations[id]; !ok {
		writeNotFound(w, "inAppPurchaseLocalizations", id)
		return
	}
	delete(f.inAppPurchases.localizations, id)
	w.WriteHeader(http.StatusNoContent)
}

// ---- inAppPurchasePriceSchedules ----

func (f *fakeAppStoreConnect) listInAppPurchasePricePoints(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	purchaseID := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	territory := r.URL.Query().Get("filter[territory]")
	out := []inAppPurchasePricePointResource{}
	for _, t := range f.appMetadata.territories {
		if territory != "" && t != territory {
			continue
		}
		for tier, price := range fakePriceTiers {
			out = append(out, inAppPurchasePricePointResource{
				Type:       resourceTypeInAppPurchasePricePoints,
				ID:         fakePricePointID(purchaseID, t, tier),
				Attributes: inAppPurchasePricePointAttributes{CustomerPrice: price, Proceeds: price},
			})
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) priceScheduleDocument(purchaseID string) map[string]any {
	schedule := f.inAppPurchases.schedules[purchaseID]
	return map[string]any{"data": map[string]any{
		"type": resourceTypeInAppPurchasePriceSchedules,
		"id":   purchaseID,
		"relationships": map[string]any{
			"baseTerritory": map[string]any{"data": resourceIdentifier{Type: resourceTypeTerritories, ID: schedule.baseTerritory}},
		},
	}}
}

func (f *fakeAppStoreConnect) writeMissingRelationship(w http.ResponseWriter, kind, id string) {
	if f.inAppPurchases.missingAsNull {
		writeJSON(w, http.StatusOK, map[string]any{"data": nil})
		return
	}
	writeNotFound(w, kind, id)
}

func (f *fakeAppStoreConnect) getInAppPurchaseIapPriceSchedule(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	purchaseID := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	if _, ok := f.inAppPurchases.schedules[purchaseID]; !ok {
		f.writeMissingRelationship(w, "inAppPurchasePriceSchedules", purchaseID)
		return
	}
	writeJSON(w, http.StatusOK, f.priceScheduleDocument(purchaseID))
}

func (f *fakeAppStoreConnect) getInAppPurchasePriceSchedule(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.schedules[id]; !ok {
		writeNotFound(w, "inAppPurchasePriceSchedules", id)
		return
	}
	writeJSON(w, http.StatusOK, f.priceScheduleDocument(id))
}

func (f *fakeAppStoreConnect) createInAppPurchasePriceSchedule(w http.ResponseWriter, r *http.Request) {
	var in inAppPurchasePriceScheduleCreateDocument
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	rel := in.Data.Relationships
	if in.Data.Type != resourceTypeInAppPurchasePriceSchedules || rel.InAppPurchase.Data == nil || rel.BaseTerritory.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type inAppPurchasePriceSchedules, an inAppPurchase and a baseTerritory are required")
		return
	}
	purchaseID := rel.InAppPurchase.Data.ID
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	included := map[string]inAppPurchasePriceInlineCreate{}
	for _, item := range in.Included {
		included[item.ID] = item
	}
	schedule := &fakeInAppPurchasePriceSchedule{baseTerritory: rel.BaseTerritory.Data.ID}
	for _, linked := range rel.ManualPrices.Data {
		item, ok := included[linked.ID]
		if !ok || item.Relationships.InAppPurchasePricePoint.Data == nil {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", fmt.Sprintf("manual price %s is not included", linked.ID))
			return
		}
		pointID := item.Relationships.InAppPurchasePricePoint.Data.ID
		territory, _, ok := fakePricePoint(pointID)
		if !ok {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", fmt.Sprintf("unknown price point %s", pointID))
			return
		}
		schedule.manualPrices = append(schedule.manualPrices, fakeManualPrice{territory: territory, pricePointID: pointID, startDate: deref(item.Attributes.StartDate)})
	}
	f.inAppPurchases.schedules[purchaseID] = schedule
	f.inAppPurchases.scheduleCreates++
	writeJSON(w, http.StatusCreated, f.priceScheduleDocument(purchaseID))
}

func (f *fakeAppStoreConnect) listInAppPurchaseManualPrices(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	schedule, ok := f.inAppPurchases.schedules[id]
	if !ok {
		writeNotFound(w, "inAppPurchasePriceSchedules", id)
		return
	}
	data := []map[string]any{}
	included := []map[string]any{}
	for i, p := range schedule.manualPrices {
		attributes := map[string]any{"startDate": nil, "endDate": nil, "manual": true}
		if p.startDate != "" {
			attributes["startDate"] = p.startDate
		}
		if p.endDate != "" {
			attributes["endDate"] = p.endDate
		}
		data = append(data, map[string]any{
			"type":       resourceTypeInAppPurchasePrices,
			"id":         fmt.Sprintf("PRICE-%s-%d", id, i),
			"attributes": attributes,
			"relationships": map[string]any{
				"inAppPurchasePricePoint": map[string]any{"data": resourceIdentifier{Type: resourceTypeInAppPurchasePricePoints, ID: p.pricePointID}},
				"territory":               map[string]any{"data": resourceIdentifier{Type: resourceTypeTerritories, ID: p.territory}},
			},
		})
		if includesRelationship(r, "inAppPurchasePricePoint") {
			_, price, _ := fakePricePoint(p.pricePointID)
			included = append(included, map[string]any{
				"type":       resourceTypeInAppPurchasePricePoints,
				"id":         p.pricePointID,
				"attributes": map[string]any{"customerPrice": price, "proceeds": price},
			})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data, "included": included, "links": map[string]string{}})
}

// ---- inAppPurchaseAvailabilities ----

func (f *fakeAppStoreConnect) inAppPurchaseAvailabilityResource(purchaseID string) inAppPurchaseAvailabilityResource {
	a := f.inAppPurchases.availabilities[purchaseID]
	return inAppPurchaseAvailabilityResource{Type: resourceTypeInAppPurchaseAvailabilities, ID: purchaseID, Attributes: inAppPurchaseAvailabilityAttributes{AvailableInNewTerritories: a.availableInNewTerritories}}
}

func (f *fakeAppStoreConnect) getInAppPurchaseInAppPurchaseAvailability(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	purchaseID := r.PathValue("id")
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	if _, ok := f.inAppPurchases.availabilities[purchaseID]; !ok {
		f.writeMissingRelationship(w, "inAppPurchaseAvailabilities", purchaseID)
		return
	}
	writeJSON(w, http.StatusOK, document[inAppPurchaseAvailabilityResource]{Data: f.inAppPurchaseAvailabilityResource(purchaseID)})
}

func (f *fakeAppStoreConnect) getInAppPurchaseAvailability(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	if _, ok := f.inAppPurchases.availabilities[id]; !ok {
		writeNotFound(w, "inAppPurchaseAvailabilities", id)
		return
	}
	writeJSON(w, http.StatusOK, document[inAppPurchaseAvailabilityResource]{Data: f.inAppPurchaseAvailabilityResource(id)})
}

func (f *fakeAppStoreConnect) createInAppPurchaseAvailability(w http.ResponseWriter, r *http.Request) {
	var in document[inAppPurchaseAvailabilityCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	rel := in.Data.Relationships
	if in.Data.Type != resourceTypeInAppPurchaseAvailabilities || rel.InAppPurchase.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type inAppPurchaseAvailabilities and an inAppPurchase relationship are required")
		return
	}
	purchaseID := rel.InAppPurchase.Data.ID
	if _, ok := f.inAppPurchases.purchases[purchaseID]; !ok {
		writeNotFound(w, "inAppPurchases", purchaseID)
		return
	}
	availability := &fakeInAppPurchaseAvailability{availableInNewTerritories: in.Data.Attributes.AvailableInNewTerritories && !f.inAppPurchases.refuseNewTerritories, territories: []string{}}
	for _, t := range rel.AvailableTerritories.Data {
		if t.Type != resourceTypeTerritories || !slices.Contains(f.appMetadata.territories, t.ID) {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", fmt.Sprintf("unknown territory %s", t.ID))
			return
		}
		if !slices.Contains(f.inAppPurchases.refusedTerritories, t.ID) {
			availability.territories = append(availability.territories, t.ID)
		}
	}
	slices.Sort(availability.territories)
	f.inAppPurchases.availabilities[purchaseID] = availability
	f.inAppPurchases.availabilityCreates++
	writeJSON(w, http.StatusCreated, document[inAppPurchaseAvailabilityResource]{Data: f.inAppPurchaseAvailabilityResource(purchaseID)})
}

func (f *fakeAppStoreConnect) listInAppPurchaseAvailableTerritories(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initInAppPurchases()
	id := r.PathValue("id")
	availability, ok := f.inAppPurchases.availabilities[id]
	if !ok {
		writeNotFound(w, "inAppPurchaseAvailabilities", id)
		return
	}
	out := []territoryResource{}
	for _, t := range availability.territories {
		out = append(out, territoryResource{ID: t})
	}
	writePage(w, r, out)
}
