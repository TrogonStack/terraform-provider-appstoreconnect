package provider

import (
	"maps"
	"net/http"
	"slices"
	"strings"
)

type fakeUser struct {
	attributes userAttributes
	apps       map[string]bool
}

type fakeUserInvitation struct {
	attributes userInvitationAttributes
	apps       map[string]bool
}

// fakeUserDirectory holds everything the user, user invitation and beta
// recruitment criteria endpoints need. It is guarded by the mutex of the
// fakeAppStoreConnect that embeds it.
type fakeUserDirectory struct {
	users       map[string]*fakeUser
	invitations map[string]*fakeUserInvitation

	invitationCreateFailure  fakeCreateFailure
	invitationCreateAttempts int
	invitationDeleteNotFound bool
	userDeleteNotFound       bool
	lowercaseEmails          bool

	userPatches        []userUpdateAttributes
	visibleAppReplaces [][]string
	deletedUsers       []string

	criteria fakeRecruitmentState
}

func (f *fakeAppStoreConnect) registerUserRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/users", f.listUsers)
	mux.HandleFunc("GET /v1/users/{id}", f.getUser)
	mux.HandleFunc("PATCH /v1/users/{id}", f.updateUser)
	mux.HandleFunc("DELETE /v1/users/{id}", f.deleteUser)
	mux.HandleFunc("GET /v1/users/{id}/relationships/visibleApps", f.listUserVisibleApps)
	mux.HandleFunc("PATCH /v1/users/{id}/relationships/visibleApps", f.replaceUserVisibleApps)

	mux.HandleFunc("GET /v1/userInvitations", f.listUserInvitations)
	mux.HandleFunc("POST /v1/userInvitations", f.createUserInvitation)
	mux.HandleFunc("GET /v1/userInvitations/{id}", f.getUserInvitation)
	mux.HandleFunc("DELETE /v1/userInvitations/{id}", f.deleteUserInvitation)
	mux.HandleFunc("GET /v1/userInvitations/{id}/relationships/visibleApps", f.listInvitationVisibleApps)

	f.registerRecruitmentCriteriaRoutes(mux)
}

func appSet(ids []string) map[string]bool {
	set := map[string]bool{}
	for _, id := range ids {
		set[id] = true
	}
	return set
}

// addUser persists a team user the way a person who accepted an invitation
// earlier would exist.
func (f *fakeAppStoreConnect) addUser(username, firstName, lastName string, roles []string, appIDs ...string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.persistUser(userAttributes{Username: username, FirstName: firstName, LastName: lastName, Roles: roles}, appIDs)
}

func (f *fakeAppStoreConnect) persistUser(attributes userAttributes, appIDs []string) string {
	if f.directory.users == nil {
		f.directory.users = map[string]*fakeUser{}
	}
	id := f.newID("USER")
	f.directory.users[id] = &fakeUser{attributes: attributes, apps: appSet(appIDs)}
	return id
}

func (f *fakeAppStoreConnect) addUserInvitation(email, firstName, lastName string, roles []string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.persistInvitation(userInvitationAttributes{Email: email, FirstName: firstName, LastName: lastName, Roles: roles, ExpirationDate: "2026-02-01T00:00:00Z"}, nil)
}

func (f *fakeAppStoreConnect) persistInvitation(attributes userInvitationAttributes, appIDs []string) string {
	if f.directory.invitations == nil {
		f.directory.invitations = map[string]*fakeUserInvitation{}
	}
	if f.directory.lowercaseEmails {
		attributes.Email = strings.ToLower(attributes.Email)
	}
	id := f.newID("INV")
	f.directory.invitations[id] = &fakeUserInvitation{attributes: attributes, apps: appSet(appIDs)}
	return id
}

// acceptUserInvitation does what App Store Connect does when the invited
// person accepts: the invitation disappears and a user takes its place.
func (f *fakeAppStoreConnect) acceptUserInvitation(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	invitation := f.directory.invitations[id]
	delete(f.directory.invitations, id)
	userID := f.persistUser(userAttributes{
		Username:            invitation.attributes.Email,
		FirstName:           invitation.attributes.FirstName,
		LastName:            invitation.attributes.LastName,
		Roles:               invitation.attributes.Roles,
		AllAppsVisible:      invitation.attributes.AllAppsVisible,
		ProvisioningAllowed: invitation.attributes.ProvisioningAllowed,
	}, slices.Collect(maps.Keys(invitation.apps)))
	return userID
}

func (f *fakeAppStoreConnect) userSnapshot(id string) (userAttributes, []string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	user, ok := f.directory.users[id]
	if !ok {
		return userAttributes{}, nil, false
	}
	return user.attributes, slices.Sorted(maps.Keys(user.apps)), true
}

func (f *fakeAppStoreConnect) userIDByUsername(username string) (string, bool) {
	for id, user := range f.directory.users {
		if strings.EqualFold(user.attributes.Username, username) {
			return id, true
		}
	}
	return "", false
}

func (f *fakeAppStoreConnect) emailInUse(email string) bool {
	if _, ok := f.userIDByUsername(email); ok {
		return true
	}
	for _, invitation := range f.directory.invitations {
		if strings.EqualFold(invitation.attributes.Email, email) {
			return true
		}
	}
	return false
}

func validRoles(roles []string) bool {
	for _, role := range roles {
		if !slices.Contains(userRoles, role) {
			return false
		}
	}
	return len(roles) > 0
}

func (f *fakeAppStoreConnect) unknownApp(w http.ResponseWriter, appIDs []string) bool {
	for _, id := range appIDs {
		if _, ok := f.apps[id]; !ok {
			writeNotFound(w, "apps", id)
			return true
		}
	}
	return false
}

func appLinkageIDs(w http.ResponseWriter, linkages appLinkages) ([]string, bool) {
	ids := make([]string, 0, len(linkages.Data))
	for _, linkage := range linkages.Data {
		if linkage.Type != resourceTypeApps {
			writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.RELATIONSHIP.INVALID", "visibleApps linkages must have type apps")
			return nil, false
		}
		ids = append(ids, linkage.ID)
	}
	return ids, true
}

func appLinkagePage(w http.ResponseWriter, r *http.Request, apps map[string]bool) {
	out := []resourceIdentifier{}
	for _, id := range slices.Sorted(maps.Keys(apps)) {
		out = append(out, resourceIdentifier{Type: resourceTypeApps, ID: id})
	}
	writePage(w, r, out)
}

// Users.

func (f *fakeAppStoreConnect) userResource(id string) userResource {
	return userResource{Type: resourceTypeUsers, ID: id, Attributes: f.directory.users[id].attributes}
}

func (f *fakeAppStoreConnect) listUsers(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	filter := r.URL.Query().Get("filter[username]")
	out := []userResource{}
	for _, id := range slices.Sorted(maps.Keys(f.directory.users)) {
		if filter == "" || strings.EqualFold(f.directory.users[id].attributes.Username, filter) {
			out = append(out, f.userResource(id))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) getUser(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.directory.users[id]; !ok {
		writeNotFound(w, "users", id)
		return
	}
	writeJSON(w, http.StatusOK, document[userResource]{Data: f.userResource(id)})
}

func (f *fakeAppStoreConnect) updateUser(w http.ResponseWriter, r *http.Request) {
	var in document[userUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	user, ok := f.directory.users[id]
	if !ok {
		writeNotFound(w, "users", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeUsers {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this user")
		return
	}
	a := in.Data.Attributes
	if a.Roles != nil && !validRoles(*a.Roles) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "roles must be a non-empty list of valid roles")
		return
	}
	f.directory.userPatches = append(f.directory.userPatches, a)
	if a.Roles != nil {
		user.attributes.Roles = *a.Roles
	}
	setIfPresent(&user.attributes.AllAppsVisible, a.AllAppsVisible)
	setIfPresent(&user.attributes.ProvisioningAllowed, a.ProvisioningAllowed)
	writeJSON(w, http.StatusOK, document[userResource]{Data: f.userResource(id)})
}

func (f *fakeAppStoreConnect) deleteUser(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.directory.users[id]; !ok {
		writeNotFound(w, "users", id)
		return
	}
	delete(f.directory.users, id)
	f.directory.deletedUsers = append(f.directory.deletedUsers, id)
	if f.directory.userDeleteNotFound {
		writeNotFound(w, "users", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) listUserVisibleApps(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	user, ok := f.directory.users[id]
	if !ok {
		writeNotFound(w, "users", id)
		return
	}
	appLinkagePage(w, r, user.apps)
}

func (f *fakeAppStoreConnect) replaceUserVisibleApps(w http.ResponseWriter, r *http.Request) {
	var in appLinkages
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	user, ok := f.directory.users[id]
	if !ok {
		writeNotFound(w, "users", id)
		return
	}
	appIDs, ok := appLinkageIDs(w, in)
	if !ok || f.unknownApp(w, appIDs) {
		return
	}
	f.directory.visibleAppReplaces = append(f.directory.visibleAppReplaces, appIDs)
	user.apps = appSet(appIDs)
	w.WriteHeader(http.StatusNoContent)
}

// User invitations.

func (f *fakeAppStoreConnect) userInvitationResource(id string) userInvitationResource {
	return userInvitationResource{Type: resourceTypeUserInvitations, ID: id, Attributes: f.directory.invitations[id].attributes}
}

func (f *fakeAppStoreConnect) createUserInvitation(w http.ResponseWriter, r *http.Request) {
	var in document[userInvitationCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.directory.invitationCreateAttempts++
	a := in.Data.Attributes
	if in.Data.Type != resourceTypeUserInvitations || a.Email == "" || a.FirstName == "" || a.LastName == "" {
		writeError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR.ATTRIBUTE.REQUIRED", "type userInvitations, an email, a first name and a last name are required")
		return
	}
	if !validRoles(a.Roles) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "roles must be a non-empty list of valid roles")
		return
	}
	if f.emailInUse(a.Email) {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID.DUPLICATE", "A user or a pending invitation already exists for this email.")
		return
	}
	var appIDs []string
	if in.Data.Relationships != nil && in.Data.Relationships.VisibleApps != nil {
		var ok bool
		if appIDs, ok = appLinkageIDs(w, *in.Data.Relationships.VisibleApps); !ok || f.unknownApp(w, appIDs) {
			return
		}
	}
	failure := f.directory.invitationCreateFailure
	f.directory.invitationCreateFailure = createSucceeds
	unexpected := func() {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"errors": []apiErrorDetail{{Status: "500", Code: "UNEXPECTED_ERROR", Title: "An unexpected error occurred."}}})
	}
	if failure == createFailsBeforePersisting {
		unexpected()
		return
	}
	attributes := userInvitationAttributes{
		Email:          a.Email,
		FirstName:      a.FirstName,
		LastName:       a.LastName,
		Roles:          a.Roles,
		ExpirationDate: "2026-02-01T00:00:00Z",
	}
	setIfPresent(&attributes.AllAppsVisible, a.AllAppsVisible)
	setIfPresent(&attributes.ProvisioningAllowed, a.ProvisioningAllowed)
	id := f.persistInvitation(attributes, appIDs)
	if failure == createFailsAfterPersisting {
		unexpected()
		return
	}
	writeJSON(w, http.StatusCreated, document[userInvitationResource]{Data: f.userInvitationResource(id)})
}

func (f *fakeAppStoreConnect) listUserInvitations(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	filter := r.URL.Query().Get("filter[email]")
	out := []userInvitationResource{}
	for _, id := range slices.Sorted(maps.Keys(f.directory.invitations)) {
		if filter == "" || strings.EqualFold(f.directory.invitations[id].attributes.Email, filter) {
			out = append(out, f.userInvitationResource(id))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) getUserInvitation(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.directory.invitations[id]; !ok {
		writeNotFound(w, "userInvitations", id)
		return
	}
	writeJSON(w, http.StatusOK, document[userInvitationResource]{Data: f.userInvitationResource(id)})
}

func (f *fakeAppStoreConnect) deleteUserInvitation(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	if _, ok := f.directory.invitations[id]; !ok {
		writeNotFound(w, "userInvitations", id)
		return
	}
	delete(f.directory.invitations, id)
	if f.directory.invitationDeleteNotFound {
		writeNotFound(w, "userInvitations", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) listInvitationVisibleApps(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := r.PathValue("id")
	invitation, ok := f.directory.invitations[id]
	if !ok {
		writeNotFound(w, "userInvitations", id)
		return
	}
	appLinkagePage(w, r, invitation.apps)
}
