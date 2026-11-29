package provider

import (
	"context"
	"net/url"
)

const resourceTypeCertificates resourceType = "certificates"

type certificateAttributes struct {
	Name               string `json:"name"`
	CertificateType    string `json:"certificateType"`
	DisplayName        string `json:"displayName"`
	SerialNumber       string `json:"serialNumber"`
	Platform           string `json:"platform"`
	ExpirationDate     string `json:"expirationDate"`
	CertificateContent string `json:"certificateContent"`
	Activated          *bool  `json:"activated,omitempty"`
}

type certificateResource struct {
	Type       resourceType          `json:"type"`
	ID         string                `json:"id"`
	Attributes certificateAttributes `json:"attributes"`
}

type certificateCreateAttributes struct {
	CSRContent      string `json:"csrContent"`
	CertificateType string `json:"certificateType"`
}

type certificateCreate struct {
	Type       resourceType                `json:"type"`
	Attributes certificateCreateAttributes `json:"attributes"`
}

type certificateUpdateAttributes struct {
	Activated *bool `json:"activated,omitempty"`
}

type certificateUpdate struct {
	Type       resourceType                `json:"type"`
	ID         string                      `json:"id"`
	Attributes certificateUpdateAttributes `json:"attributes"`
}

func (c *apiClient) createCertificate(ctx context.Context, attributes certificateCreateAttributes) (*certificateResource, error) {
	out := &document[certificateResource]{}
	in := document[certificateCreate]{Data: certificateCreate{Type: resourceTypeCertificates, Attributes: attributes}}
	if err := c.post(ctx, "/v1/certificates", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getCertificate(ctx context.Context, id string) (*certificateResource, error) {
	out := &document[certificateResource]{}
	if err := c.get(ctx, "/v1/certificates/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateCertificate(ctx context.Context, id string, attributes certificateUpdateAttributes) (*certificateResource, error) {
	out := &document[certificateResource]{}
	in := document[certificateUpdate]{Data: certificateUpdate{Type: resourceTypeCertificates, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/certificates/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) deleteCertificate(ctx context.Context, id string) error {
	return c.delete(ctx, "/v1/certificates/"+url.PathEscape(id), nil)
}
