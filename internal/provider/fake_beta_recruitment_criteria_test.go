package provider

import (
	"net/http"
	"slices"
)

type fakeRecruitmentCriteria struct {
	groupID string
	filters []deviceFamilyOsVersionFilter
	version int
}

type fakeRecruitmentState struct {
	criteria          map[string]*fakeRecruitmentCriteria
	createFailure     fakeCreateFailure
	createAttempts    int
	deleteNotFound    bool
	missingIsNotFound bool
	updates           int
	afterFailure      func()
}

func (f *fakeAppStoreConnect) registerRecruitmentCriteriaRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/betaRecruitmentCriteria", f.createRecruitmentCriteria)
	mux.HandleFunc("PATCH /v1/betaRecruitmentCriteria/{id}", f.updateRecruitmentCriteria)
	mux.HandleFunc("DELETE /v1/betaRecruitmentCriteria/{id}", f.deleteRecruitmentCriteria)
	mux.HandleFunc("GET /v1/betaGroups/{id}/betaRecruitmentCriteria", f.getGroupRecruitmentCriteria)
}

func (f *fakeAppStoreConnect) addRecruitmentCriteria(groupID string, filters ...deviceFamilyOsVersionFilter) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.persistRecruitmentCriteria(groupID, filters)
}

func (f *fakeAppStoreConnect) persistRecruitmentCriteria(groupID string, filters []deviceFamilyOsVersionFilter) string {
	state := &f.directory.criteria
	if state.criteria == nil {
		state.criteria = map[string]*fakeRecruitmentCriteria{}
	}
	id := f.newID("BRC")
	state.criteria[id] = &fakeRecruitmentCriteria{groupID: groupID, filters: filters, version: 1}
	return id
}

func (f *fakeAppStoreConnect) recruitmentCriteriaFor(groupID string) (string, *fakeRecruitmentCriteria) {
	for id, c := range f.directory.criteria.criteria {
		if c.groupID == groupID {
			return id, c
		}
	}
	return "", nil
}

func (f *fakeAppStoreConnect) recruitmentFilters(groupID string) ([]deviceFamilyOsVersionFilter, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, c := f.recruitmentCriteriaFor(groupID)
	if c == nil {
		return nil, false
	}
	return slices.Clone(c.filters), true
}

func (f *fakeAppStoreConnect) recruitmentCriteriaCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.directory.criteria.criteria)
}

func (f *fakeAppStoreConnect) setRecruitmentFilters(groupID string, filters ...deviceFamilyOsVersionFilter) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, c := f.recruitmentCriteriaFor(groupID)
	c.filters = filters
	c.version++
}

func (f *fakeAppStoreConnect) removeRecruitmentCriteria(groupID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id, _ := f.recruitmentCriteriaFor(groupID)
	delete(f.directory.criteria.criteria, id)
}

func (f *fakeAppStoreConnect) recruitmentCriteriaResource(id string) betaRecruitmentCriteriaResource {
	c := f.directory.criteria.criteria[id]
	filters := c.filters
	if filters == nil {
		filters = []deviceFamilyOsVersionFilter{}
	}
	return betaRecruitmentCriteriaResource{
		Type: resourceTypeBetaRecruitmentCriteria,
		ID:   id,
		Attributes: betaRecruitmentCriteriaAttributes{
			LastModifiedDate:             "2026-01-0" + string(rune('0'+c.version%10)) + "T00:00:00Z",
			DeviceFamilyOsVersionFilters: filters,
		},
	}
}

func validFilters(filters []deviceFamilyOsVersionFilter) bool {
	for _, filter := range filters {
		if !slices.Contains(deviceFamilies, filter.DeviceFamily) {
			return false
		}
	}
	return true
}

func (f *fakeAppStoreConnect) createRecruitmentCriteria(w http.ResponseWriter, r *http.Request) {
	var in document[betaRecruitmentCriteriaCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	state := &f.directory.criteria
	state.createAttempts++
	group := in.Data.Relationships.BetaGroup.Data
	if in.Data.Type != resourceTypeBetaRecruitmentCriteria || group == nil || group.Type != resourceTypeBetaGroups {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.REQUIRED", "type betaRecruitmentCriteria and a betaGroup relationship are required")
		return
	}
	if _, ok := f.betaGroups[group.ID]; !ok {
		writeNotFound(w, "betaGroups", group.ID)
		return
	}
	filters := in.Data.Attributes.DeviceFamilyOsVersionFilters
	if filters == nil || !validFilters(filters) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "deviceFamilyOsVersionFilters must be present and name valid device families")
		return
	}
	if _, existing := f.recruitmentCriteriaFor(group.ID); existing != nil {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.RELATIONSHIP.INVALID", "The beta group already has recruitment criteria.")
		return
	}
	failure := state.createFailure
	state.createFailure = createSucceeds
	unexpected := func() {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []apiErrorDetail{{Status: "500", Code: "UNEXPECTED_ERROR", Title: "An unexpected error occurred."}}})
	}
	if failure == createFailsBeforePersisting {
		unexpected()
		return
	}
	id := f.persistRecruitmentCriteria(group.ID, filters)
	if failure == createFailsAfterPersisting {
		if state.afterFailure != nil {
			state.afterFailure()
		}
		unexpected()
		return
	}
	writeJSON(w, http.StatusCreated, document[betaRecruitmentCriteriaResource]{Data: f.recruitmentCriteriaResource(id)})
}

func (f *fakeAppStoreConnect) updateRecruitmentCriteria(w http.ResponseWriter, r *http.Request) {
	var in document[betaRecruitmentCriteriaUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	c, ok := f.directory.criteria.criteria[id]
	if !ok {
		writeNotFound(w, "betaRecruitmentCriteria", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeBetaRecruitmentCriteria {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify these criteria")
		return
	}
	filters := in.Data.Attributes.DeviceFamilyOsVersionFilters
	if !validFilters(filters) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "deviceFamilyOsVersionFilters must name valid device families")
		return
	}
	f.directory.criteria.updates++
	c.filters = filters
	c.version++
	writeJSON(w, http.StatusOK, document[betaRecruitmentCriteriaResource]{Data: f.recruitmentCriteriaResource(id)})
}

func (f *fakeAppStoreConnect) deleteRecruitmentCriteria(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.directory.criteria.criteria[id]; !ok {
		writeNotFound(w, "betaRecruitmentCriteria", id)
		return
	}
	delete(f.directory.criteria.criteria, id)
	if f.directory.criteria.deleteNotFound {
		writeNotFound(w, "betaRecruitmentCriteria", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) getGroupRecruitmentCriteria(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	groupID := r.PathValue("id")
	if _, ok := f.betaGroups[groupID]; !ok {
		writeNotFound(w, "betaGroups", groupID)
		return
	}
	id, c := f.recruitmentCriteriaFor(groupID)
	if c == nil {
		if f.directory.criteria.missingIsNotFound {
			writeNotFound(w, "betaRecruitmentCriteria", groupID)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": nil, "links": map[string]string{"self": "http://" + r.Host + r.URL.RequestURI()}})
		return
	}
	writeJSON(w, http.StatusOK, document[betaRecruitmentCriteriaResource]{Data: f.recruitmentCriteriaResource(id)})
}
