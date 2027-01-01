package provider

import (
	"context"
	"crypto/sha256"
	"fmt"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestEventShot(t *testing.T) {
	f := t.TempDir() + "/card.png"
	b := []byte("\x89PNG\r\n\x1a\n")
	if err := os.WriteFile(f, b, 0600); err != nil {
		t.Fatal(err)
	}
	m := shotPlan{ID: types.StringValue("123"), File: types.StringValue(f), Kind: types.StringValue("EVENT_CARD")}
	if _, err := m.bytes(); err == nil {
		t.Fatal("unchecked file")
	}
	m.Hash = types.StringValue(fmt.Sprintf("%x", sha256.Sum256(b)))
	if _, err := m.bytes(); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path != "/v1/appEventScreenshots/123" {
			t.Error(q.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprint(w, `{"data":{"id":"123","attributes":{"appEventAssetType":"EVENT_CARD","assetDeliveryState":{"state":"COMPLETE"}}}}`)
	}))
	defer server.Close()
	credentials, _ := newTestCredentials(t)
	r := eventShot{client: newAPIClient(server.URL, server.Client(), newTokenSource(credentials))}
	if err := r.wait(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	m.Kind = types.StringValue("EVENT_DETAILS_PAGE")
	if r.wait(context.Background(), m) == nil {
		t.Fatal("accepted wrong slot")
	}
}
func TestEventStorageHost(t *testing.T) {
	op := uploadOperation{Method: "PUT", URL: "https://northamerica-1.object-storage.apple.com/part", Length: 1}
	if err := validateUploadOperations([]uploadOperation{op}, 1); err != nil {
		t.Fatal(err)
	}
	op.URL = "https://northamerica-1.object-storage.apple.com.invalid/part"
	if validateUploadOperations([]uploadOperation{op}, 1) == nil {
		t.Fatal("invalid suffix accepted")
	}
}
