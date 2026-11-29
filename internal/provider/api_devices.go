package provider

import (
	"context"
	"net/url"
)

const resourceTypeDevices resourceType = "devices"

type deviceAttributes struct {
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	UDID        string `json:"udid"`
	DeviceClass string `json:"deviceClass"`
	Status      string `json:"status"`
	Model       string `json:"model"`
	AddedDate   string `json:"addedDate"`
}

type deviceResource struct {
	Type       resourceType     `json:"type"`
	ID         string           `json:"id"`
	Attributes deviceAttributes `json:"attributes"`
}

type deviceCreateAttributes struct {
	Name     string `json:"name"`
	Platform string `json:"platform"`
	UDID     string `json:"udid"`
}

type deviceCreate struct {
	Type       resourceType           `json:"type"`
	Attributes deviceCreateAttributes `json:"attributes"`
}

type deviceUpdateAttributes struct {
	Name   *string `json:"name,omitempty"`
	Status *string `json:"status,omitempty"`
}

type deviceUpdate struct {
	Type       resourceType           `json:"type"`
	ID         string                 `json:"id"`
	Attributes deviceUpdateAttributes `json:"attributes"`
}

func (c *apiClient) createDevice(ctx context.Context, attributes deviceCreateAttributes) (*deviceResource, error) {
	out := &document[deviceResource]{}
	in := document[deviceCreate]{Data: deviceCreate{Type: resourceTypeDevices, Attributes: attributes}}
	if err := c.post(ctx, "/v1/devices", in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) getDevice(ctx context.Context, id string) (*deviceResource, error) {
	out := &document[deviceResource]{}
	if err := c.get(ctx, "/v1/devices/"+url.PathEscape(id), nil, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

func (c *apiClient) updateDevice(ctx context.Context, id string, attributes deviceUpdateAttributes) (*deviceResource, error) {
	out := &document[deviceResource]{}
	in := document[deviceUpdate]{Data: deviceUpdate{Type: resourceTypeDevices, ID: id, Attributes: attributes}}
	if err := c.patch(ctx, "/v1/devices/"+url.PathEscape(id), in, out); err != nil {
		return nil, err
	}
	return &out.Data, nil
}

// findDeviceByUDID returns the device registered with exactly the given UDID,
// or nil. The filter[udid] parameter is not documented as an exact match, so
// the candidates are compared here.
func (c *apiClient) findDeviceByUDID(ctx context.Context, udid string) (*deviceResource, error) {
	candidates, err := listAll[deviceResource](ctx, c, "/v1/devices", url.Values{
		"filter[udid]": {udid},
		"limit":        {"200"},
	})
	if err != nil {
		return nil, err
	}
	for i := range candidates {
		if candidates[i].Attributes.UDID == udid {
			return &candidates[i], nil
		}
	}
	return nil, nil
}
