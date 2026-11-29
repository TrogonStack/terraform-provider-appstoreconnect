package provider

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

const (
	resourceTypeUsers           resourceType = "users"
	resourceTypeUserInvitations resourceType = "userInvitations"
)

// userRoles is the UserRole enum of the App Store Connect OpenAPI specification.
var userRoles = []string{
	"ADMIN",
	"FINANCE",
	"ACCOUNT_HOLDER",
	"SALES",
	"MARKETING",
	"APP_MANAGER",
	"DEVELOPER",
	"ACCESS_TO_REPORTS",
	"CUSTOMER_SUPPORT",
	"CREATE_APPS",
	"CLOUD_MANAGED_DEVELOPER_ID",
	"CLOUD_MANAGED_APP_DISTRIBUTION",
	"GENERATE_INDIVIDUAL_KEYS",
}

// appLinkages is the body of the to-many visibleApps relationship endpoints
// and the shape of the visibleApps relationship in a request.
type appLinkages struct {
	Data []resourceIdentifier `json:"data"`
}

func newAppLinkages(appIDs []string) appLinkages {
	linkages := appLinkages{Data: make([]resourceIdentifier, 0, len(appIDs))}
	for _, id := range appIDs {
		linkages.Data = append(linkages.Data, resourceIdentifier{Type: resourceTypeApps, ID: id})
	}
	return linkages
}

func (l appLinkages) ids() []string {
	ids := make([]string, 0, len(l.Data))
	for _, linkage := range l.Data {
		ids = append(ids, linkage.ID)
	}
	return ids
}

type visibleAppsRelationships struct {
	VisibleApps *appLinkages `json:"visibleApps,omitempty"`
}

// User invitations.

type userInvitationAttributes struct {
	Email               string   `json:"email"`
	FirstName           string   `json:"firstName"`
	LastName            string   `json:"lastName"`
	ExpirationDate      string   `json:"expirationDate"`
	Roles               []string `json:"roles"`
	AllAppsVisible      bool     `json:"allAppsVisible"`
	ProvisioningAllowed bool     `json:"provisioningAllowed"`
}

type userInvitationResource struct {
	Type       resourceType             `json:"type"`
	ID         string                   `json:"id"`
	Attributes userInvitationAttributes `json:"attributes"`
}

type userInvitationCreateAttributes struct {
	Email               string   `json:"email"`
	FirstName           string   `json:"firstName"`
	LastName            string   `json:"lastName"`
	Roles               []string `json:"roles"`
	AllAppsVisible      *bool    `json:"allAppsVisible,omitempty"`
	ProvisioningAllowed *bool    `json:"provisioningAllowed,omitempty"`
}

type userInvitationCreate struct {
	Type          resourceType                   `json:"type"`
	Attributes    userInvitationCreateAttributes `json:"attributes"`
	Relationships *visibleAppsRelationships      `json:"relationships,omitempty"`
}

func (c *apiClient) createUserInvitation(ctx context.Context, attributes userInvitationCreateAttributes, visibleAppIDs []string) (*userInvitationResource, error) {
	out := &document[userInvitationResource]{}
	create := userInvitationCreate{Type: resourceTypeUserInvitations, Attributes: attributes}
	if len(visibleAppIDs) > 0 {
		linkages := newAppLinkages(visibleAppIDs)
		create.Relationships = &visibleAppsRelationships{VisibleApps: &linkages}
	}
	if err := c.post(ctx, "/v1/userInvitations", document[userInvitationCreate]{Data: create}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getUserInvitation(ctx context.Context, id string) (*userInvitationResource, error) {
	out := &document[userInvitationResource]{}
	if err := c.get(ctx, "/v1/userInvitations/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteUserInvitation(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/userInvitations/"+url.PathEscape(id), nil)
}

func (c *apiClient) listUserInvitationVisibleAppIDs(ctx context.Context, id string) ([]string, error) {
	return c.listVisibleAppIDs(ctx, "/v1/userInvitations/"+url.PathEscape(id)+"/relationships/visibleApps")
}

var errUserInvitationEmailAmbiguous = errors.New("more than one user invitation has this email")

func (c *apiClient) findUserInvitationByEmail(ctx context.Context, email string) (*userInvitationResource, error) {
	invitations, err := listAll[userInvitationResource](ctx, c, "/v1/userInvitations", url.Values{"filter[email]": {email}, "limit": {"200"}})
	if err != nil {
		return nil, err
	}
	var found *userInvitationResource
	for i := range invitations {
		if !strings.EqualFold(invitations[i].Attributes.Email, email) {
			continue
		}
		if found != nil {
			return nil, errUserInvitationEmailAmbiguous
		}
		found = &invitations[i]
	}
	return found, nil
}

// Users.

type userAttributes struct {
	Username            string   `json:"username"`
	FirstName           string   `json:"firstName"`
	LastName            string   `json:"lastName"`
	Roles               []string `json:"roles"`
	AllAppsVisible      bool     `json:"allAppsVisible"`
	ProvisioningAllowed bool     `json:"provisioningAllowed"`
}

type userResource struct {
	Type       resourceType   `json:"type"`
	ID         string         `json:"id"`
	Attributes userAttributes `json:"attributes"`
}

type userUpdateAttributes struct {
	Roles               *[]string `json:"roles,omitempty"`
	AllAppsVisible      *bool     `json:"allAppsVisible,omitempty"`
	ProvisioningAllowed *bool     `json:"provisioningAllowed,omitempty"`
}

type userUpdate struct {
	Type       resourceType         `json:"type"`
	ID         string               `json:"id"`
	Attributes userUpdateAttributes `json:"attributes"`
}

func (a userUpdateAttributes) empty() bool {
	return a.Roles == nil && a.AllAppsVisible == nil && a.ProvisioningAllowed == nil
}

func (c *apiClient) getUser(ctx context.Context, id string) (*userResource, error) {
	out := &document[userResource]{}
	if err := c.get(ctx, "/v1/users/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateUser(ctx context.Context, id string, attributes userUpdateAttributes) (*userResource, error) {
	out := &document[userResource]{}
	body := document[userUpdate]{Data: userUpdate{Type: resourceTypeUsers, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/users/"+url.PathEscape(id), body, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteUser(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/users/"+url.PathEscape(id), nil)
}

func (c *apiClient) listUserVisibleAppIDs(ctx context.Context, id string) ([]string, error) {
	return c.listVisibleAppIDs(ctx, "/v1/users/"+url.PathEscape(id)+"/relationships/visibleApps")
}

// replaceUserVisibleApps sets the complete list of apps the user can see.
func (c *apiClient) replaceUserVisibleApps(ctx context.Context, id string, appIDs []string) error {
	return c.patch(ctx, "/v1/users/"+url.PathEscape(id)+"/relationships/visibleApps", newAppLinkages(appIDs), nil)
}

func (c *apiClient) listVisibleAppIDs(ctx context.Context, path string) ([]string, error) {
	linkages, err := listAll[resourceIdentifier](ctx, c, path, url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	return appLinkages{Data: linkages}.ids(), nil
}

var errUserUsernameAmbiguous = errors.New("more than one user has this username")

// findUserByUsername returns the user whose username equals the email, ignoring
// case, or nil when the team has none. The filter narrows the listing, and the
// exact comparison guards against a filter that matches more than the email.
func (c *apiClient) findUserByUsername(ctx context.Context, username string) (*userResource, error) {
	users, err := listAll[userResource](ctx, c, "/v1/users", url.Values{"filter[username]": {username}, "limit": {"200"}})
	if err != nil {
		return nil, err
	}
	var found *userResource
	for i := range users {
		if !strings.EqualFold(users[i].Attributes.Username, username) {
			continue
		}
		if found != nil {
			return nil, errUserUsernameAmbiguous
		}
		found = &users[i]
	}
	return found, nil
}
