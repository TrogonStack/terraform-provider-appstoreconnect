package provider

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

// fakeAppMetadata is the in-memory state behind the appInfos,
// appInfoLocalizations, ageRatingDeclarations and appAvailabilities
// endpoints. Its fields are guarded by the fake's mutex.
type fakeAppMetadata struct {
	appInfos       map[string]*fakeAppInfo
	localizations  map[string]*fakeAppInfoLocalization
	declarations   map[string]*fakeAgeRatingDeclaration // by app info ID
	availabilities map[string]*fakeAppAvailability      // by app ID

	// territories is the catalog of territory IDs.
	territories []string
	// refusedTerritories maps a territory ID to the reason App Store Connect
	// refuses to make it available.
	refusedTerritories map[string]string

	lastAppInfoUpdate        map[string]string
	appInfoUpdates           int
	lastLocalizationUpdate   appInfoLocalizationUpdateAttributes
	lastDeclarationUpdate    map[string]any
	declarationUpdates       int
	lastAvailabilityCreate   appAvailabilityCreateDocument
	availabilityCreates      int
	territoryAvailabilityOps []string
	localizationReads        int
}

type fakeAppInfo struct {
	appID      string
	state      string
	categories map[string]string // relationship name to category ID
}

type fakeAppInfoLocalization struct {
	appInfoID  string
	attributes appInfoLocalizationAttributes
}

type fakeAgeRatingDeclaration struct {
	id         string
	attributes map[string]any
}

type fakeAppAvailability struct {
	id                        string
	appID                     string
	availableInNewTerritories bool
	available                 map[string]bool // by territory ID, one entry per territory
}

var fakeCategoryIDs = []string{"GAMES", "GAMES_ACTION", "GAMES_PUZZLE", "UTILITIES", "EDUCATION", "PRODUCTIVITY"}

func (f *fakeAppStoreConnect) registerAppMetadataRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/apps/{id}/appInfos", f.listAppAppInfos)
	mux.HandleFunc("GET /v1/appInfos/{id}", f.getAppInfo)
	mux.HandleFunc("PATCH /v1/appInfos/{id}", f.updateAppInfo)

	mux.HandleFunc("GET /v1/appInfos/{id}/appInfoLocalizations", f.listAppInfoAppInfoLocalizations)
	mux.HandleFunc("POST /v1/appInfoLocalizations", f.createAppInfoLocalization)
	mux.HandleFunc("GET /v1/appInfoLocalizations/{id}", f.getAppInfoLocalization)
	mux.HandleFunc("PATCH /v1/appInfoLocalizations/{id}", f.updateAppInfoLocalization)
	mux.HandleFunc("DELETE /v1/appInfoLocalizations/{id}", f.deleteAppInfoLocalization)

	mux.HandleFunc("GET /v1/appInfos/{id}/ageRatingDeclaration", f.getAppInfoAgeRatingDeclaration)
	mux.HandleFunc("PATCH /v1/ageRatingDeclarations/{id}", f.updateAgeRatingDeclaration)

	mux.HandleFunc("GET /v1/territories", f.listTerritories)
	mux.HandleFunc("GET /v1/apps/{id}/appAvailabilityV2", f.getAppAppAvailability)
	mux.HandleFunc("POST /v2/appAvailabilities", f.createAppAvailability)
	mux.HandleFunc("GET /v2/appAvailabilities/{id}", f.getAppAvailability)
	mux.HandleFunc("GET /v2/appAvailabilities/{id}/territoryAvailabilities", f.listAppAvailabilityTerritoryAvailabilities)
	mux.HandleFunc("PATCH /v1/territoryAvailabilities/{id}", f.updateTerritoryAvailability)
}

func (f *fakeAppStoreConnect) initAppMetadata() {
	if f.appMetadata.appInfos == nil {
		f.appMetadata.appInfos = map[string]*fakeAppInfo{}
		f.appMetadata.localizations = map[string]*fakeAppInfoLocalization{}
		f.appMetadata.declarations = map[string]*fakeAgeRatingDeclaration{}
		f.appMetadata.availabilities = map[string]*fakeAppAvailability{}
		f.appMetadata.refusedTerritories = map[string]string{}
		f.appMetadata.territories = []string{"USA", "CAN", "GBR", "FRA", "DEU"}
	}
}

// defaultAgeRatingAttributes are the answers App Store Connect gives a new
// declaration: every frequency NONE, every flag false.
func defaultAgeRatingAttributes() map[string]any {
	attributes := map[string]any{}
	for _, field := range ageRatingFields {
		switch {
		case field.kind == ageRatingBool:
			attributes[field.api] = false
		case field.kind == ageRatingEnum && field.api != "kidsAgeBand":
			attributes[field.api] = "NONE"
		}
	}
	return attributes
}

// addAppInfo seeds an app info of an app in the given state, with the age
// rating declaration App Store Connect gives every app info.
func (f *fakeAppStoreConnect) addAppInfo(appID, state string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := f.newID("AI")
	f.appMetadata.appInfos[id] = &fakeAppInfo{appID: appID, state: state, categories: map[string]string{}}
	f.appMetadata.declarations[id] = &fakeAgeRatingDeclaration{id: f.newID("ARD"), attributes: defaultAgeRatingAttributes()}
	return id
}

func (f *fakeAppStoreConnect) setAppInfoCategory(appInfoID, relationship, categoryID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appMetadata.appInfos[appInfoID].categories[relationship] = categoryID
}

func (f *fakeAppStoreConnect) addAppInfoLocalization(appInfoID string, attributes appInfoLocalizationAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := f.newID("AIL")
	f.appMetadata.localizations[id] = &fakeAppInfoLocalization{appInfoID: appInfoID, attributes: attributes}
	return id
}

func (f *fakeAppStoreConnect) setAgeRatingAttribute(appInfoID, name string, value any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appMetadata.declarations[appInfoID].attributes[name] = value
}

// addAppAvailability seeds the availability of an app, available in the given
// territories and unavailable in the rest of the catalog.
func (f *fakeAppStoreConnect) addAppAvailability(appID string, availableInNewTerritories bool, available ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	availability := &fakeAppAvailability{id: f.newID("AA"), appID: appID, availableInNewTerritories: availableInNewTerritories, available: map[string]bool{}}
	for _, territory := range f.appMetadata.territories {
		availability.available[territory] = slices.Contains(available, territory)
	}
	f.appMetadata.availabilities[appID] = availability
	return availability.id
}

func (f *fakeAppStoreConnect) setTerritoryAvailable(appID, territory string, available bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appMetadata.availabilities[appID].available[territory] = available
}

// ---- appInfos ----

func includesRelationship(r *http.Request, name string) bool {
	return slices.Contains(strings.Split(r.URL.Query().Get("include"), ","), name)
}

func (f *fakeAppStoreConnect) appInfoResource(id string, r *http.Request) appInfoResource {
	info := f.appMetadata.appInfos[id]
	out := appInfoResource{Type: resourceTypeAppInfos, ID: id, Attributes: appInfoAttributes{State: info.state}}
	if includesRelationship(r, "app") {
		out.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: info.appID}
	}
	relationships := map[string]*toOneRelationship{
		"primaryCategory":         &out.Relationships.PrimaryCategory,
		"primarySubcategoryOne":   &out.Relationships.PrimarySubcategoryOne,
		"primarySubcategoryTwo":   &out.Relationships.PrimarySubcategoryTwo,
		"secondaryCategory":       &out.Relationships.SecondaryCategory,
		"secondarySubcategoryOne": &out.Relationships.SecondarySubcategoryOne,
		"secondarySubcategoryTwo": &out.Relationships.SecondarySubcategoryTwo,
	}
	for name, rel := range relationships {
		if categoryID, ok := info.categories[name]; ok && includesRelationship(r, name) {
			rel.Data = &resourceIdentifier{Type: resourceTypeAppCategories, ID: categoryID}
		}
	}
	return out
}

func (f *fakeAppStoreConnect) listAppAppInfos(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	appID := r.PathValue("id")
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	out := []appInfoResource{}
	for _, id := range slices.Sorted(maps.Keys(f.appMetadata.appInfos)) {
		if f.appMetadata.appInfos[id].appID == appID {
			out = append(out, f.appInfoResource(id, r))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) getAppInfo(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	if _, ok := f.appMetadata.appInfos[id]; !ok {
		writeNotFound(w, "appInfos", id)
		return
	}
	writeJSON(w, http.StatusOK, document[appInfoResource]{Data: f.appInfoResource(id, r)})
}

func (f *fakeAppStoreConnect) updateAppInfo(w http.ResponseWriter, r *http.Request) {
	var in document[appInfoUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	info, ok := f.appMetadata.appInfos[id]
	if !ok {
		writeNotFound(w, "appInfos", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeAppInfos {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this app info")
		return
	}
	if !slices.Contains(editableAppInfoStates, info.state) {
		writeError(w, http.StatusConflict, "STATE_ERROR", fmt.Sprintf("the app info is in the state %s and cannot be edited", info.state))
		return
	}
	known := map[string]bool{}
	for _, c := range appInfoCategoryRelationships {
		known[c.api] = true
	}
	sent := map[string]string{}
	for name, rel := range in.Data.Relationships {
		if !known[name] {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", name+" is not a relationship of an app info")
			return
		}
		if rel.Data == nil {
			sent[name] = ""
			continue
		}
		if rel.Data.Type != resourceTypeAppCategories || !slices.Contains(fakeCategoryIDs, rel.Data.ID) {
			writeJSON(w, http.StatusConflict, map[string]any{"errors": []apiErrorDetail{{
				Status: "409",
				Code:   "ENTITY_ERROR.RELATIONSHIP.INVALID",
				Title:  "A relationship value is invalid.",
				Detail: fmt.Sprintf("There is no app category with id %q", rel.Data.ID),
				Source: &apiErrorSource{Pointer: "/data/relationships/" + name},
			}}})
			return
		}
		sent[name] = rel.Data.ID
	}
	f.appMetadata.lastAppInfoUpdate = sent
	f.appMetadata.appInfoUpdates++
	for name, categoryID := range sent {
		if categoryID == "" {
			delete(info.categories, name)
		} else {
			info.categories[name] = categoryID
		}
	}
	// Like App Store Connect, answer without relationship linkage.
	writeJSON(w, http.StatusOK, document[appInfoResource]{Data: appInfoResource{Type: resourceTypeAppInfos, ID: id, Attributes: appInfoAttributes{State: info.state}}})
}

// ---- appInfoLocalizations ----

func (f *fakeAppStoreConnect) appInfoLocalizationResource(id string, includeAppInfo bool) appInfoLocalizationResource {
	localization := f.appMetadata.localizations[id]
	out := appInfoLocalizationResource{Type: resourceTypeAppInfoLocalizations, ID: id, Attributes: localization.attributes}
	if includeAppInfo {
		out.Relationships.AppInfo.Data = &resourceIdentifier{Type: resourceTypeAppInfos, ID: localization.appInfoID}
	}
	return out
}

func (f *fakeAppStoreConnect) appInfoLocalizationLocaleTaken(appInfoID, locale string) bool {
	for _, localization := range f.appMetadata.localizations {
		if localization.appInfoID == appInfoID && localization.attributes.Locale == locale {
			return true
		}
	}
	return false
}

func (f *fakeAppStoreConnect) listAppInfoAppInfoLocalizations(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	appInfoID := r.PathValue("id")
	if _, ok := f.appMetadata.appInfos[appInfoID]; !ok {
		writeNotFound(w, "appInfos", appInfoID)
		return
	}
	out := []appInfoLocalizationResource{}
	for _, id := range slices.Sorted(maps.Keys(f.appMetadata.localizations)) {
		if f.appMetadata.localizations[id].appInfoID == appInfoID {
			out = append(out, f.appInfoLocalizationResource(id, false))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) createAppInfoLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[appInfoLocalizationCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	if in.Data.Type != resourceTypeAppInfoLocalizations || in.Data.Relationships.AppInfo.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type appInfoLocalizations and an appInfo relationship are required")
		return
	}
	appInfoID := in.Data.Relationships.AppInfo.Data.ID
	info, ok := f.appMetadata.appInfos[appInfoID]
	if !ok {
		writeNotFound(w, "appInfos", appInfoID)
		return
	}
	if !slices.Contains(editableAppInfoStates, info.state) {
		writeError(w, http.StatusConflict, "STATE_ERROR", "the app info cannot be edited")
		return
	}
	a := in.Data.Attributes
	if a.Locale == "" || a.Name == "" {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.REQUIRED", "locale and name are required")
		return
	}
	if f.appInfoLocalizationLocaleTaken(appInfoID, a.Locale) {
		writeAttributeConflict(w, "locale", "An app info localization for this locale already exists for the app info.")
		return
	}
	attributes := appInfoLocalizationAttributes{Locale: a.Locale, Name: a.Name}
	setIfPresent(&attributes.Subtitle, a.Subtitle)
	setIfPresent(&attributes.PrivacyPolicyURL, a.PrivacyPolicyURL)
	setIfPresent(&attributes.PrivacyChoicesURL, a.PrivacyChoicesURL)
	setIfPresent(&attributes.PrivacyPolicyText, a.PrivacyPolicyText)

	failure := f.createFailure
	f.createFailure = createSucceeds
	unexpected := func() {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []apiErrorDetail{{
			Status: "500",
			Code:   "UNEXPECTED_ERROR",
			Title:  "An unexpected error occurred.",
		}}})
	}
	if failure == createFailsBeforePersisting {
		unexpected()
		return
	}
	id := f.newID("AIL")
	f.appMetadata.localizations[id] = &fakeAppInfoLocalization{appInfoID: appInfoID, attributes: attributes}
	if failure == createFailsAfterPersisting {
		unexpected()
		return
	}
	// The create response carries no appInfo linkage.
	writeJSON(w, http.StatusCreated, document[appInfoLocalizationResource]{Data: f.appInfoLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) getAppInfoLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	f.appMetadata.localizationReads++
	id := r.PathValue("id")
	if _, ok := f.appMetadata.localizations[id]; !ok {
		writeNotFound(w, "appInfoLocalizations", id)
		return
	}
	writeJSON(w, http.StatusOK, document[appInfoLocalizationResource]{Data: f.appInfoLocalizationResource(id, includesRelationship(r, "appInfo"))})
}

func (f *fakeAppStoreConnect) updateAppInfoLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[appInfoLocalizationUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	localization, ok := f.appMetadata.localizations[id]
	if !ok {
		writeNotFound(w, "appInfoLocalizations", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeAppInfoLocalizations {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this app info localization")
		return
	}
	f.appMetadata.lastLocalizationUpdate = in.Data.Attributes
	targets := map[string]*string{
		"name":              &localization.attributes.Name,
		"subtitle":          &localization.attributes.Subtitle,
		"privacyPolicyUrl":  &localization.attributes.PrivacyPolicyURL,
		"privacyChoicesUrl": &localization.attributes.PrivacyChoicesURL,
		"privacyPolicyText": &localization.attributes.PrivacyPolicyText,
	}
	for name, value := range in.Data.Attributes {
		target, ok := targets[name]
		if !ok {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", fmt.Sprintf("%s cannot be updated", name))
			return
		}
		if value == nil {
			*target = ""
		} else {
			*target = *value
		}
	}
	writeJSON(w, http.StatusOK, document[appInfoLocalizationResource]{Data: f.appInfoLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) deleteAppInfoLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	if _, ok := f.appMetadata.localizations[id]; !ok {
		writeNotFound(w, "appInfoLocalizations", id)
		return
	}
	delete(f.appMetadata.localizations, id)
	if f.deleteReportsNotFound {
		writeNotFound(w, "appInfoLocalizations", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- ageRatingDeclarations ----

func (f *fakeAppStoreConnect) getAppInfoAgeRatingDeclaration(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	appInfoID := r.PathValue("id")
	declaration, ok := f.appMetadata.declarations[appInfoID]
	if !ok {
		writeNotFound(w, "appInfos", appInfoID)
		return
	}
	writeJSON(w, http.StatusOK, document[ageRatingDeclarationResource]{Data: ageRatingDeclarationResource{
		Type: resourceTypeAgeRatingDeclaration, ID: declaration.id, Attributes: maps.Clone(declaration.attributes),
	}})
}

func (f *fakeAppStoreConnect) updateAgeRatingDeclaration(w http.ResponseWriter, r *http.Request) {
	var in document[ageRatingDeclarationUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	var appInfoID string
	for infoID, declaration := range f.appMetadata.declarations {
		if declaration.id == id {
			appInfoID = infoID
		}
	}
	if appInfoID == "" {
		writeNotFound(w, "ageRatingDeclarations", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeAgeRatingDeclaration {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this age rating declaration")
		return
	}
	if !slices.Contains(editableAppInfoStates, f.appMetadata.appInfos[appInfoID].state) {
		writeError(w, http.StatusConflict, "STATE_ERROR", "the app info cannot be edited")
		return
	}
	fields := map[string]ageRatingField{}
	for _, field := range ageRatingFields {
		fields[field.api] = field
	}
	for name, value := range in.Data.Attributes {
		field, ok := fields[name]
		if !ok {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", fmt.Sprintf("%s cannot be updated", name))
			return
		}
		valid := false
		switch v := value.(type) {
		case nil:
			valid = field.kind != ageRatingEnum
		case bool:
			valid = field.kind == ageRatingBool
		case string:
			valid = field.kind == ageRatingText || (field.kind == ageRatingEnum && slices.Contains(field.values, v))
		}
		if !valid {
			writeJSON(w, http.StatusConflict, map[string]any{"errors": []apiErrorDetail{{
				Status: "409",
				Code:   "ENTITY_ERROR.ATTRIBUTE.INVALID",
				Title:  "An attribute value is invalid.",
				Detail: fmt.Sprintf("%v is not valid for %s", value, name),
				Source: &apiErrorSource{Pointer: "/data/attributes/" + name},
			}}})
			return
		}
	}
	f.appMetadata.lastDeclarationUpdate = in.Data.Attributes
	f.appMetadata.declarationUpdates++
	declaration := f.appMetadata.declarations[appInfoID]
	for name, value := range in.Data.Attributes {
		if value == nil {
			delete(declaration.attributes, name)
		} else {
			declaration.attributes[name] = value
		}
	}
	writeJSON(w, http.StatusOK, document[ageRatingDeclarationResource]{Data: ageRatingDeclarationResource{
		Type: resourceTypeAgeRatingDeclaration, ID: id, Attributes: maps.Clone(declaration.attributes),
	}})
}

// ---- appAvailabilities ----

func (f *fakeAppStoreConnect) listTerritories(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	out := []territoryResource{}
	for _, id := range f.appMetadata.territories {
		out = append(out, territoryResource{ID: id})
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) appAvailabilityResource(a *fakeAppAvailability) appAvailabilityResource {
	return appAvailabilityResource{Type: resourceTypeAppAvailabilities, ID: a.id, Attributes: appAvailabilityAttributes{AvailableInNewTerritories: a.availableInNewTerritories}}
}

func (f *fakeAppStoreConnect) findAvailability(id string) *fakeAppAvailability {
	for _, a := range f.appMetadata.availabilities {
		if a.id == id {
			return a
		}
	}
	return nil
}

func territoryAvailabilityID(availabilityID, territory string) string {
	return "TA-" + availabilityID + "-" + territory
}

func (f *fakeAppStoreConnect) getAppAppAvailability(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	appID := r.PathValue("id")
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	availability, ok := f.appMetadata.availabilities[appID]
	if !ok {
		writeNotFound(w, "appAvailabilities", appID)
		return
	}
	writeJSON(w, http.StatusOK, document[appAvailabilityResource]{Data: f.appAvailabilityResource(availability)})
}

func (f *fakeAppStoreConnect) getAppAvailability(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	availability := f.findAvailability(id)
	if availability == nil {
		writeNotFound(w, "appAvailabilities", id)
		return
	}
	writeJSON(w, http.StatusOK, document[appAvailabilityResource]{Data: f.appAvailabilityResource(availability)})
}

func (f *fakeAppStoreConnect) createAppAvailability(w http.ResponseWriter, r *http.Request) {
	var in appAvailabilityCreateDocument
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	rel := in.Data.Relationships
	if in.Data.Type != resourceTypeAppAvailabilities || rel.App.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type appAvailabilities and an app relationship are required")
		return
	}
	appID := rel.App.Data.ID
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	if _, exists := f.appMetadata.availabilities[appID]; exists {
		writeError(w, http.StatusConflict, "ENTITY_ERROR", "the app already has an availability")
		return
	}
	included := map[string]territoryAvailabilityInclude{}
	for _, item := range in.Included {
		included[item.ID] = item
	}
	availability := &fakeAppAvailability{id: f.newID("AA"), appID: appID, availableInNewTerritories: in.Data.Attributes.AvailableInNewTerritories, available: map[string]bool{}}
	for _, linked := range rel.TerritoryAvailabilities.Data {
		item, ok := included[linked.ID]
		if !ok || item.Relationships.Territory.Data == nil {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", fmt.Sprintf("territory availability %s is not included", linked.ID))
			return
		}
		territory := item.Relationships.Territory.Data.ID
		if !slices.Contains(f.appMetadata.territories, territory) {
			writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", fmt.Sprintf("unknown territory %s", territory))
			return
		}
		availability.available[territory] = item.Attributes.Available
	}
	// A territory the request leaves out is not available.
	for _, territory := range f.appMetadata.territories {
		if _, ok := availability.available[territory]; !ok {
			availability.available[territory] = false
		}
	}
	f.appMetadata.availabilityCreates++
	f.appMetadata.lastAvailabilityCreate = in
	f.appMetadata.availabilities[appID] = availability
	writeJSON(w, http.StatusCreated, document[appAvailabilityResource]{Data: f.appAvailabilityResource(availability)})
}

func (f *fakeAppStoreConnect) listAppAvailabilityTerritoryAvailabilities(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	availability := f.findAvailability(id)
	if availability == nil {
		writeNotFound(w, "appAvailabilities", id)
		return
	}
	out := []territoryAvailabilityResource{}
	for _, territory := range slices.Sorted(maps.Keys(availability.available)) {
		item := territoryAvailabilityResource{
			Type:       resourceTypeTerritoryAvailabilty,
			ID:         territoryAvailabilityID(id, territory),
			Attributes: territoryAvailabilityAttributes{Available: availability.available[territory]},
		}
		if includesRelationship(r, "territory") {
			item.Relationships.Territory.Data = &resourceIdentifier{Type: resourceTypeTerritories, ID: territory}
		}
		out = append(out, item)
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) updateTerritoryAvailability(w http.ResponseWriter, r *http.Request) {
	var in document[territoryAvailabilityUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initAppMetadata()
	id := r.PathValue("id")
	for _, availability := range f.appMetadata.availabilities {
		for territory := range availability.available {
			if territoryAvailabilityID(availability.id, territory) != id {
				continue
			}
			if in.Data.ID != id || in.Data.Type != resourceTypeTerritoryAvailabilty {
				writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this territory availability")
				return
			}
			if reason, refused := f.appMetadata.refusedTerritories[territory]; refused && in.Data.Attributes.Available {
				writeError(w, http.StatusConflict, "ENTITY_ERROR", fmt.Sprintf("%s cannot be made available: %s", territory, reason))
				return
			}
			f.appMetadata.territoryAvailabilityOps = append(f.appMetadata.territoryAvailabilityOps, fmt.Sprintf("%s=%t", territory, in.Data.Attributes.Available))
			availability.available[territory] = in.Data.Attributes.Available
			writeJSON(w, http.StatusOK, document[territoryAvailabilityResource]{Data: territoryAvailabilityResource{
				Type: resourceTypeTerritoryAvailabilty, ID: id, Attributes: territoryAvailabilityAttributes{Available: in.Data.Attributes.Available},
			}})
			return
		}
	}
	writeNotFound(w, "territoryAvailabilities", id)
}
