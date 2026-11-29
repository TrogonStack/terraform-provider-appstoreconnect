package provider

import (
	"context"
	"net/url"
)

const resourceTypeBetaRecruitmentCriteria resourceType = "betaRecruitmentCriteria"

// deviceFamilies is the DeviceFamily enum of the App Store Connect OpenAPI specification.
var deviceFamilies = []string{"IPHONE", "IPAD", "APPLE_TV", "APPLE_WATCH", "MAC", "VISION"}

type deviceFamilyOsVersionFilter struct {
	DeviceFamily       string  `json:"deviceFamily"`
	MinimumOsInclusive *string `json:"minimumOsInclusive,omitempty"`
	MaximumOsInclusive *string `json:"maximumOsInclusive,omitempty"`
}

type betaRecruitmentCriteriaAttributes struct {
	LastModifiedDate             string                        `json:"lastModifiedDate"`
	DeviceFamilyOsVersionFilters []deviceFamilyOsVersionFilter `json:"deviceFamilyOsVersionFilters"`
}

type betaRecruitmentCriteriaResource struct {
	Type       resourceType                      `json:"type"`
	ID         string                            `json:"id"`
	Attributes betaRecruitmentCriteriaAttributes `json:"attributes"`
}

type betaRecruitmentCriteriaCreateAttributes struct {
	DeviceFamilyOsVersionFilters []deviceFamilyOsVersionFilter `json:"deviceFamilyOsVersionFilters"`
}

type betaRecruitmentCriteriaCreateRelationships struct {
	BetaGroup toOneRelationship `json:"betaGroup"`
}

type betaRecruitmentCriteriaCreate struct {
	Type          resourceType                               `json:"type"`
	Attributes    betaRecruitmentCriteriaCreateAttributes    `json:"attributes"`
	Relationships betaRecruitmentCriteriaCreateRelationships `json:"relationships"`
}

type betaRecruitmentCriteriaUpdate struct {
	Type       resourceType                            `json:"type"`
	ID         string                                  `json:"id"`
	Attributes betaRecruitmentCriteriaCreateAttributes `json:"attributes"`
}

func (c *apiClient) createBetaRecruitmentCriteria(ctx context.Context, betaGroupID string, filters []deviceFamilyOsVersionFilter) (*betaRecruitmentCriteriaResource, error) {
	out := &document[betaRecruitmentCriteriaResource]{}
	create := betaRecruitmentCriteriaCreate{
		Type:       resourceTypeBetaRecruitmentCriteria,
		Attributes: betaRecruitmentCriteriaCreateAttributes{DeviceFamilyOsVersionFilters: filters},
		Relationships: betaRecruitmentCriteriaCreateRelationships{
			BetaGroup: toOneRelationship{Data: &resourceIdentifier{Type: resourceTypeBetaGroups, ID: betaGroupID}},
		},
	}
	if err := c.post(ctx, "/v1/betaRecruitmentCriteria", document[betaRecruitmentCriteriaCreate]{Data: create}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateBetaRecruitmentCriteria(ctx context.Context, id string, filters []deviceFamilyOsVersionFilter) (*betaRecruitmentCriteriaResource, error) {
	out := &document[betaRecruitmentCriteriaResource]{}
	update := betaRecruitmentCriteriaUpdate{
		Type:       resourceTypeBetaRecruitmentCriteria,
		ID:         id,
		Attributes: betaRecruitmentCriteriaCreateAttributes{DeviceFamilyOsVersionFilters: filters},
	}
	if err := c.patch(ctx, "/v1/betaRecruitmentCriteria/"+url.PathEscape(id), document[betaRecruitmentCriteriaUpdate]{Data: update}, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteBetaRecruitmentCriteria(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/betaRecruitmentCriteria/"+url.PathEscape(id), nil)
}

// getBetaGroupRecruitmentCriteria reads the criteria of a beta group through
// the group's own endpoint. It returns nil when the group has none: the
// specification does not say whether that is a null body or a 404, so callers
// must treat both as "none", and a 404 is reported as an error for them to check.
func (c *apiClient) getBetaGroupRecruitmentCriteria(ctx context.Context, betaGroupID string) (*betaRecruitmentCriteriaResource, error) {
	out := &document[*betaRecruitmentCriteriaResource]{}
	if err := c.get(ctx, "/v1/betaGroups/"+url.PathEscape(betaGroupID)+"/betaRecruitmentCriteria", nil, out); err != nil {
		return nil, err
	}
	if out.Data == nil || out.Data.ID == "" {
		return nil, nil
	}
	return out.Data, nil
}
