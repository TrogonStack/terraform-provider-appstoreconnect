package provider

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

type betaTesterAttributes struct {
	FirstName  string `json:"firstName"`
	LastName   string `json:"lastName"`
	Email      string `json:"email"`
	InviteType string `json:"inviteType"`
	State      string `json:"state"`
}

type betaTesterResource struct {
	Type       resourceType         `json:"type"`
	ID         string               `json:"id"`
	Attributes betaTesterAttributes `json:"attributes"`
}

type betaTesterCreateAttributes struct {
	Email     string  `json:"email"`
	FirstName *string `json:"firstName,omitempty"`
	LastName  *string `json:"lastName,omitempty"`
}

// betaTesterLinkages is the body of the to-many relationship endpoints and the
// shape of the betaGroups relationship in a create request.
type betaTesterLinkages struct {
	Data []resourceIdentifier `json:"data"`
}

type betaTesterCreateRelationships struct {
	BetaGroups *betaTesterLinkages `json:"betaGroups,omitempty"`
}

type betaTesterCreate struct {
	Type          resourceType                   `json:"type"`
	Attributes    betaTesterCreateAttributes     `json:"attributes"`
	Relationships *betaTesterCreateRelationships `json:"relationships,omitempty"`
}

func betaGroupLinkages(groupIDs []string) betaTesterLinkages {
	linkages := betaTesterLinkages{Data: make([]resourceIdentifier, 0, len(groupIDs))}
	for _, id := range groupIDs {
		linkages.Data = append(linkages.Data, resourceIdentifier{Type: resourceTypeBetaGroups, ID: id})
	}
	return linkages
}

func (c *apiClient) createBetaTester(ctx context.Context, attributes betaTesterCreateAttributes, groupIDs []string) (*betaTesterResource, error) {
	out := &document[betaTesterResource]{}
	create := betaTesterCreate{Type: resourceTypeBetaTesters, Attributes: attributes}
	if len(groupIDs) > 0 {
		linkages := betaGroupLinkages(groupIDs)
		create.Relationships = &betaTesterCreateRelationships{BetaGroups: &linkages}
	}
	if err := c.post(ctx, "/v1/betaTesters", document[betaTesterCreate]{Data: create}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getBetaTester(ctx context.Context, id string) (*betaTesterResource, error) {
	out := &document[betaTesterResource]{}
	if err := c.get(ctx, "/v1/betaTesters/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteBetaTester(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/betaTesters/"+url.PathEscape(id), nil)
}

func (c *apiClient) listBetaTesterGroupIDs(ctx context.Context, id string) ([]string, error) {
	linkages, err := listAll[resourceIdentifier](ctx, c, "/v1/betaTesters/"+url.PathEscape(id)+"/relationships/betaGroups", url.Values{"limit": {"200"}})
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(linkages))
	for _, linkage := range linkages {
		ids = append(ids, linkage.ID)
	}
	return ids, nil
}

func (c *apiClient) addBetaTesterToGroups(ctx context.Context, id string, groupIDs []string) error {
	return c.post(ctx, "/v1/betaTesters/"+url.PathEscape(id)+"/relationships/betaGroups", betaGroupLinkages(groupIDs), nil)
}

func (c *apiClient) removeBetaTesterFromGroups(ctx context.Context, id string, groupIDs []string) error {
	return c.delete(ctx, "/v1/betaTesters/"+url.PathEscape(id)+"/relationships/betaGroups", betaGroupLinkages(groupIDs))
}

var errBetaTesterEmailAmbiguous = errors.New("more than one beta tester has this email")

func (c *apiClient) findBetaTesterByEmail(ctx context.Context, email string) (*betaTesterResource, error) {
	testers, err := listAll[betaTesterResource](ctx, c, "/v1/betaTesters", url.Values{"filter[email]": {email}, "limit": {"200"}})
	if err != nil {
		return nil, err
	}
	var found *betaTesterResource
	for i := range testers {
		if !strings.EqualFold(testers[i].Attributes.Email, email) {
			continue
		}
		if found != nil {
			return nil, errBetaTesterEmailAmbiguous
		}
		found = &testers[i]
	}
	return found, nil
}
