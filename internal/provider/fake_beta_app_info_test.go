package provider

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
)

// fakeBetaAppInfo is the in-memory state behind the betaAppLocalizations and
// betaAppReviewDetails endpoints. Its fields are guarded by the fake's mutex.
type fakeBetaAppInfo struct {
	localizations map[string]*fakeBetaAppLocalization
	// reviewDetails holds one detail per app, created on first use the way
	// App Store Connect gives every app one.
	reviewDetails map[string]*fakeBetaAppReviewDetail

	omitReviewDetailPassword bool
	localizationReads        int
	reviewDetailReads        int
	lastLocalizationUpdate   betaAppLocalizationUpdateAttributes
	lastReviewDetailUpdate   betaAppReviewDetailUpdateAttributes
	reviewDetailUpdates      int
}

type fakeBetaAppLocalization struct {
	appID      string
	attributes betaAppLocalizationAttributes
}

type fakeBetaAppReviewDetail struct {
	id         string
	appID      string
	attributes betaAppReviewDetailAttributes
}

func (f *fakeAppStoreConnect) registerBetaAppInfoRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/apps/{id}/betaAppLocalizations", f.listAppBetaAppLocalizations)
	mux.HandleFunc("POST /v1/betaAppLocalizations", f.createBetaAppLocalization)
	mux.HandleFunc("GET /v1/betaAppLocalizations/{id}", f.getBetaAppLocalization)
	mux.HandleFunc("PATCH /v1/betaAppLocalizations/{id}", f.updateBetaAppLocalization)
	mux.HandleFunc("DELETE /v1/betaAppLocalizations/{id}", f.deleteBetaAppLocalization)

	mux.HandleFunc("GET /v1/apps/{id}/betaAppReviewDetail", f.getAppBetaAppReviewDetail)
	mux.HandleFunc("GET /v1/betaAppReviewDetails/{id}", f.getBetaAppReviewDetail)
	mux.HandleFunc("PATCH /v1/betaAppReviewDetails/{id}", f.updateBetaAppReviewDetail)
}

// addBetaAppLocalization seeds a localization the way App Store Connect
// creates one for an app's primary locale.
func (f *fakeAppStoreConnect) addBetaAppLocalization(appID string, attributes betaAppLocalizationAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	id := f.newID("BAL")
	f.betaAppInfo.localizations[id] = &fakeBetaAppLocalization{appID: appID, attributes: attributes}
	return id
}

// seedBetaAppReviewDetail overwrites the app's detail, as a one-off script
// copying values between apps would.
func (f *fakeAppStoreConnect) seedBetaAppReviewDetail(appID string, attributes betaAppReviewDetailAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	detail := f.reviewDetailFor(appID)
	detail.attributes = attributes
	return detail.id
}

func (f *fakeAppStoreConnect) initBetaAppInfo() {
	if f.betaAppInfo.localizations == nil {
		f.betaAppInfo.localizations = map[string]*fakeBetaAppLocalization{}
		f.betaAppInfo.reviewDetails = map[string]*fakeBetaAppReviewDetail{}
	}
}

func (f *fakeAppStoreConnect) reviewDetailFor(appID string) *fakeBetaAppReviewDetail {
	f.initBetaAppInfo()
	detail, ok := f.betaAppInfo.reviewDetails[appID]
	if !ok {
		detail = &fakeBetaAppReviewDetail{id: f.newID("BARD"), appID: appID}
		f.betaAppInfo.reviewDetails[appID] = detail
	}
	return detail
}

func (f *fakeAppStoreConnect) betaAppLocalizationResource(id string, includeApp bool) betaAppLocalizationResource {
	localization := f.betaAppInfo.localizations[id]
	out := betaAppLocalizationResource{Type: resourceTypeBetaAppLocalizations, ID: id, Attributes: localization.attributes}
	if includeApp {
		out.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: localization.appID}
	}
	return out
}

func (f *fakeAppStoreConnect) betaAppLocalizationLocaleTaken(appID, locale string) bool {
	for _, localization := range f.betaAppInfo.localizations {
		if localization.appID == appID && localization.attributes.Locale == locale {
			return true
		}
	}
	return false
}

func (f *fakeAppStoreConnect) createBetaAppLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[betaAppLocalizationCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	if in.Data.Type != resourceTypeBetaAppLocalizations || in.Data.Relationships.App.Data == nil {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type betaAppLocalizations and an app relationship are required")
		return
	}
	appID := in.Data.Relationships.App.Data.ID
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	a := in.Data.Attributes
	if a.Locale == "" {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.REQUIRED", "locale is required")
		return
	}
	if f.betaAppLocalizationLocaleTaken(appID, a.Locale) {
		writeAttributeConflict(w, "locale", "A beta app localization for this locale already exists for the app.")
		return
	}
	attributes := betaAppLocalizationAttributes{Locale: a.Locale}
	setIfPresent(&attributes.Description, a.Description)
	setIfPresent(&attributes.FeedbackEmail, a.FeedbackEmail)
	setIfPresent(&attributes.MarketingURL, a.MarketingURL)
	setIfPresent(&attributes.PrivacyPolicyURL, a.PrivacyPolicyURL)
	setIfPresent(&attributes.TvOsPrivacyPolicy, a.TvOsPrivacyPolicy)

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
	id := f.newID("BAL")
	f.betaAppInfo.localizations[id] = &fakeBetaAppLocalization{appID: appID, attributes: attributes}
	if failure == createFailsAfterPersisting {
		unexpected()
		return
	}
	writeJSON(w, http.StatusCreated, document[betaAppLocalizationResource]{Data: f.betaAppLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) listAppBetaAppLocalizations(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	appID := r.PathValue("id")
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	out := []betaAppLocalizationResource{}
	for _, id := range slices.Sorted(maps.Keys(f.betaAppInfo.localizations)) {
		if f.betaAppInfo.localizations[id].appID == appID {
			out = append(out, f.betaAppLocalizationResource(id, false))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) getBetaAppLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	f.betaAppInfo.localizationReads++
	id := r.PathValue("id")
	if _, ok := f.betaAppInfo.localizations[id]; !ok {
		writeNotFound(w, "betaAppLocalizations", id)
		return
	}
	writeJSON(w, http.StatusOK, document[betaAppLocalizationResource]{Data: f.betaAppLocalizationResource(id, r.URL.Query().Get("include") == "app")})
}

func (f *fakeAppStoreConnect) updateBetaAppLocalization(w http.ResponseWriter, r *http.Request) {
	var in document[betaAppLocalizationUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	id := r.PathValue("id")
	localization, ok := f.betaAppInfo.localizations[id]
	if !ok {
		writeNotFound(w, "betaAppLocalizations", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeBetaAppLocalizations {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this beta app localization")
		return
	}
	f.betaAppInfo.lastLocalizationUpdate = in.Data.Attributes
	targets := map[string]*string{
		"description":       &localization.attributes.Description,
		"feedbackEmail":     &localization.attributes.FeedbackEmail,
		"marketingUrl":      &localization.attributes.MarketingURL,
		"privacyPolicyUrl":  &localization.attributes.PrivacyPolicyURL,
		"tvOsPrivacyPolicy": &localization.attributes.TvOsPrivacyPolicy,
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
	writeJSON(w, http.StatusOK, document[betaAppLocalizationResource]{Data: f.betaAppLocalizationResource(id, false)})
}

func (f *fakeAppStoreConnect) deleteBetaAppLocalization(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	id := r.PathValue("id")
	if _, ok := f.betaAppInfo.localizations[id]; !ok {
		writeNotFound(w, "betaAppLocalizations", id)
		return
	}
	delete(f.betaAppInfo.localizations, id)
	if f.deleteReportsNotFound {
		writeNotFound(w, "betaAppLocalizations", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) betaAppReviewDetailResource(detail *fakeBetaAppReviewDetail, includeApp bool) betaAppReviewDetailResource {
	out := betaAppReviewDetailResource{Type: resourceTypeBetaAppReviewDetails, ID: detail.id, Attributes: detail.attributes}
	if f.betaAppInfo.omitReviewDetailPassword {
		out.Attributes.DemoAccountPassword = ""
	}
	if includeApp {
		out.Relationships.App.Data = &resourceIdentifier{Type: resourceTypeApps, ID: detail.appID}
	}
	return out
}

func (f *fakeAppStoreConnect) getAppBetaAppReviewDetail(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	appID := r.PathValue("id")
	if _, ok := f.apps[appID]; !ok {
		writeNotFound(w, "apps", appID)
		return
	}
	writeJSON(w, http.StatusOK, document[betaAppReviewDetailResource]{Data: f.betaAppReviewDetailResource(f.reviewDetailFor(appID), false)})
}

func (f *fakeAppStoreConnect) findReviewDetail(id string) *fakeBetaAppReviewDetail {
	for _, detail := range f.betaAppInfo.reviewDetails {
		if detail.id == id {
			return detail
		}
	}
	return nil
}

func (f *fakeAppStoreConnect) getBetaAppReviewDetail(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	f.betaAppInfo.reviewDetailReads++
	id := r.PathValue("id")
	detail := f.findReviewDetail(id)
	if detail == nil {
		writeNotFound(w, "betaAppReviewDetails", id)
		return
	}
	writeJSON(w, http.StatusOK, document[betaAppReviewDetailResource]{Data: f.betaAppReviewDetailResource(detail, r.URL.Query().Get("include") == "app")})
}

func (f *fakeAppStoreConnect) updateBetaAppReviewDetail(w http.ResponseWriter, r *http.Request) {
	var in document[betaAppReviewDetailUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.initBetaAppInfo()
	id := r.PathValue("id")
	detail := f.findReviewDetail(id)
	if detail == nil {
		writeNotFound(w, "betaAppReviewDetails", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeBetaAppReviewDetails {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this beta app review detail")
		return
	}
	f.betaAppInfo.lastReviewDetailUpdate = in.Data.Attributes
	f.betaAppInfo.reviewDetailUpdates++
	stringTargets := map[string]*string{
		"contactFirstName":    &detail.attributes.ContactFirstName,
		"contactLastName":     &detail.attributes.ContactLastName,
		"contactPhone":        &detail.attributes.ContactPhone,
		"contactEmail":        &detail.attributes.ContactEmail,
		"demoAccountName":     &detail.attributes.DemoAccountName,
		"demoAccountPassword": &detail.attributes.DemoAccountPassword,
		"notes":               &detail.attributes.Notes,
	}
	for name, value := range in.Data.Attributes {
		if target, ok := stringTargets[name]; ok {
			switch v := value.(type) {
			case nil:
				*target = ""
			case string:
				*target = v
			default:
				writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.TYPE", name+" must be a string")
				return
			}
			continue
		}
		if name == "demoAccountRequired" {
			switch v := value.(type) {
			case nil:
				detail.attributes.DemoAccountRequired = false
			case bool:
				detail.attributes.DemoAccountRequired = v
			default:
				writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.TYPE", name+" must be a boolean")
				return
			}
			continue
		}
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", fmt.Sprintf("%s cannot be updated", name))
		return
	}
	writeJSON(w, http.StatusOK, document[betaAppReviewDetailResource]{Data: f.betaAppReviewDetailResource(detail, false)})
}
