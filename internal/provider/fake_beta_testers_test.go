package provider

import (
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

type fakeBetaTester struct {
	attributes betaTesterAttributes
	groups     map[string]bool
}

// fakeBetaTesterState holds everything the beta tester endpoints need. It is
// guarded by the mutex of the fakeAppStoreConnect that embeds it.
type fakeBetaTesterState struct {
	testers               map[string]*fakeBetaTester
	teamUsers             map[string]bool
	createFailure         fakeCreateFailure
	createAttempts        int
	deleteReportsNotFound bool
	lowercaseEmails       bool
	relationshipAdds      [][]string
	relationshipRemoves   [][]string
}

func (f *fakeAppStoreConnect) registerBetaTesterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/betaTesters", f.listBetaTesters)
	mux.HandleFunc("POST /v1/betaTesters", f.createBetaTester)
	mux.HandleFunc("GET /v1/betaTesters/{id}", f.getBetaTester)
	mux.HandleFunc("DELETE /v1/betaTesters/{id}", f.deleteBetaTester)
	mux.HandleFunc("GET /v1/betaTesters/{id}/relationships/betaGroups", f.listBetaTesterGroupLinkages)
	mux.HandleFunc("POST /v1/betaTesters/{id}/relationships/betaGroups", f.addBetaTesterGroupLinkages)
	mux.HandleFunc("DELETE /v1/betaTesters/{id}/relationships/betaGroups", f.removeBetaTesterGroupLinkages)
}

// addTeamUser makes the email belong to a team user, the only kind of tester
// an internal beta group accepts.
func (f *fakeAppStoreConnect) addTeamUser(email string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.testers.teamUsers == nil {
		f.testers.teamUsers = map[string]bool{}
	}
	f.testers.teamUsers[strings.ToLower(email)] = true
}

func (f *fakeAppStoreConnect) addBetaGroup(appID, name string, internal bool) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.newID("BG")
	f.betaGroups[id] = &fakeBetaGroup{appID: appID, attributes: betaGroupAttributes{Name: name, IsInternalGroup: internal}}
	return id
}

// addBetaTester persists a tester the way a one-off script outside Terraform would.
func (f *fakeAppStoreConnect) addBetaTester(email, firstName, lastName string, groupIDs ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.persistBetaTester(email, firstName, lastName, groupIDs)
}

func (f *fakeAppStoreConnect) persistBetaTester(email, firstName, lastName string, groupIDs []string) string {
	if f.testers.testers == nil {
		f.testers.testers = map[string]*fakeBetaTester{}
	}
	if f.testers.lowercaseEmails {
		email = strings.ToLower(email)
	}
	id := f.newID("BT")
	f.testers.testers[id] = &fakeBetaTester{
		attributes: betaTesterAttributes{Email: email, FirstName: firstName, LastName: lastName, InviteType: "EMAIL", State: "INVITED"},
		groups:     map[string]bool{},
	}
	for _, groupID := range groupIDs {
		f.testers.testers[id].groups[groupID] = true
	}
	return id
}

func (f *fakeAppStoreConnect) betaTesterGroups(id string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Sorted(maps.Keys(f.testers.testers[id].groups))
}

func (f *fakeAppStoreConnect) setBetaTesterGroups(id string, groupIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	groups := map[string]bool{}
	for _, groupID := range groupIDs {
		groups[groupID] = true
	}
	f.testers.testers[id].groups = groups
}

func (f *fakeAppStoreConnect) betaTesterByEmail(email string) (string, bool) {
	for id, tester := range f.testers.testers {
		if strings.EqualFold(tester.attributes.Email, email) {
			return id, true
		}
	}
	return "", false
}

// checkGroupMembership applies the rules App Store Connect enforces when a
// tester joins groups. It reports whether the request may proceed.
func (f *fakeAppStoreConnect) checkGroupMembership(w http.ResponseWriter, email string, groupIDs []string) bool {
	for _, groupID := range groupIDs {
		group, ok := f.betaGroups[groupID]
		if !ok {
			writeNotFound(w, "betaGroups", groupID)
			return false
		}
		if group.attributes.IsInternalGroup && !f.testers.teamUsers[strings.ToLower(email)] {
			writeError(w, http.StatusConflict, "STATE_ERROR", fmt.Sprintf("%s is not a team user, and only team users can be added to the internal group %s", email, group.attributes.Name))
			return false
		}
	}
	return true
}

func (f *fakeAppStoreConnect) betaTesterResource(id string) betaTesterResource {
	return betaTesterResource{Type: resourceTypeBetaTesters, ID: id, Attributes: f.testers.testers[id].attributes}
}

func (f *fakeAppStoreConnect) createBetaTester(w http.ResponseWriter, r *http.Request) {
	var in document[betaTesterCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.testers.createAttempts++
	if in.Data.Type != resourceTypeBetaTesters || in.Data.Attributes.Email == "" {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.ATTRIBUTE.REQUIRED", "type betaTesters and an email are required")
		return
	}
	email := in.Data.Attributes.Email
	if _, exists := f.betaTesterByEmail(email); exists {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE", "A tester with this email already exists.")
		return
	}
	var groupIDs []string
	if in.Data.Relationships != nil && in.Data.Relationships.BetaGroups != nil {
		for _, linkage := range in.Data.Relationships.BetaGroups.Data {
			if linkage.Type != resourceTypeBetaGroups {
				writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.INVALID", "betaGroups linkages must have type betaGroups")
				return
			}
			groupIDs = append(groupIDs, linkage.ID)
		}
	}
	if !f.checkGroupMembership(w, email, groupIDs) {
		return
	}
	failure := f.testers.createFailure
	f.testers.createFailure = createSucceeds
	unexpected := func() {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []apiErrorDetail{{Status: "500", Code: "UNEXPECTED_ERROR", Title: "An unexpected error occurred."}}})
	}
	if failure == createFailsBeforePersisting {
		unexpected()
		return
	}
	name := func(v *string) string {
		if v == nil {
			return ""
		}
		return *v
	}
	id := f.persistBetaTester(email, name(in.Data.Attributes.FirstName), name(in.Data.Attributes.LastName), groupIDs)
	if failure == createFailsAfterPersisting {
		unexpected()
		return
	}
	writeJSON(w, http.StatusCreated, document[betaTesterResource]{Data: f.betaTesterResource(id)})
}

func (f *fakeAppStoreConnect) listBetaTesters(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	filter := r.URL.Query().Get("filter[email]")
	out := []betaTesterResource{}
	for _, id := range slices.Sorted(maps.Keys(f.testers.testers)) {
		if filter == "" || strings.EqualFold(f.testers.testers[id].attributes.Email, filter) {
			out = append(out, f.betaTesterResource(id))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) getBetaTester(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.testers.testers[id]; !ok {
		writeNotFound(w, "betaTesters", id)
		return
	}
	writeJSON(w, http.StatusOK, document[betaTesterResource]{Data: f.betaTesterResource(id)})
}

func (f *fakeAppStoreConnect) deleteBetaTester(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.testers.testers[id]; !ok {
		writeNotFound(w, "betaTesters", id)
		return
	}
	delete(f.testers.testers, id)
	if f.testers.deleteReportsNotFound {
		writeNotFound(w, "betaTesters", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) listBetaTesterGroupLinkages(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	tester, ok := f.testers.testers[id]
	if !ok {
		writeNotFound(w, "betaTesters", id)
		return
	}
	out := []resourceIdentifier{}
	for _, groupID := range slices.Sorted(maps.Keys(tester.groups)) {
		out = append(out, resourceIdentifier{Type: resourceTypeBetaGroups, ID: groupID})
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) addBetaTesterGroupLinkages(w http.ResponseWriter, r *http.Request) {
	var in betaTesterLinkages
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	tester, ok := f.testers.testers[id]
	if !ok {
		writeNotFound(w, "betaTesters", id)
		return
	}
	groupIDs := linkageIDs(in)
	if !f.checkGroupMembership(w, tester.attributes.Email, groupIDs) {
		return
	}
	f.testers.relationshipAdds = append(f.testers.relationshipAdds, groupIDs)
	for _, groupID := range groupIDs {
		tester.groups[groupID] = true
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) removeBetaTesterGroupLinkages(w http.ResponseWriter, r *http.Request) {
	var in betaTesterLinkages
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	tester, ok := f.testers.testers[id]
	if !ok {
		writeNotFound(w, "betaTesters", id)
		return
	}
	groupIDs := linkageIDs(in)
	f.testers.relationshipRemoves = append(f.testers.relationshipRemoves, groupIDs)
	for _, groupID := range groupIDs {
		delete(tester.groups, groupID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func linkageIDs(linkages betaTesterLinkages) []string {
	ids := make([]string, 0, len(linkages.Data))
	for _, linkage := range linkages.Data {
		ids = append(ids, linkage.ID)
	}
	return ids
}
