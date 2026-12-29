package provider

import (
	"context"
	"fmt"
	"net/http"
)

type buildDelivery struct {
	ID         string
	Attributes struct {
		Version      string `json:"cfBundleShortVersionString"`
		Platform     string
		UploadedDate *string
		State        struct{ State string }
		Build        string `json:"cfBundleVersion"`
	}
}

// listAll flattens missing or null data into an empty list. Only an explicit
// array on every page can establish that a delivery is absent.
func (c *apiClient) uploadHistory(ctx context.Context, appID string) ([]buildDelivery, error) {
	var uploads []buildDelivery
	endpoint := c.endpoint("/v1/apps/"+appID+"/buildUploads", nil)
	for pages := 0; endpoint != ""; pages++ {
		if pages == maxListPages {
			return nil, fmt.Errorf("upload history exceeds %d pages", maxListPages)
		}
		var current page[buildDelivery]
		if err := c.send(ctx, http.MethodGet, endpoint, nil, &current); err != nil {
			return nil, err
		}
		if current.Data == nil {
			return nil, fmt.Errorf("missing upload history on page %d", pages+1)
		}
		uploads = append(uploads, current.Data...)
		next, err := c.nextPage(current.Links.Next)
		if err != nil {
			return nil, err
		}
		endpoint = next
	}
	return uploads, nil
}
