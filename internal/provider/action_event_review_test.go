package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestEventReview(t *testing.T) {
	for _, unexpected := range []bool{false, true} {
		items := []map[string]any{}
		if unexpected {
			items = append(items, map[string]any{"id": "other"})
		}
		sent := false
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method + " " + r.URL.Path {
			case "GET /v1/reviewSubmissions/sub/items":
				_ = json.NewEncoder(w).Encode(map[string]any{"data": items})
			case "POST /v1/reviewSubmissionItems":
				var b struct{ Data map[string]any }
				if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
					t.Error(err)
				}
				b.Data["attributes"] = map[string]string{"state": "READY_FOR_REVIEW"}
				items = append(items, b.Data)
				w.WriteHeader(201)
			case "PATCH /v1/reviewSubmissions/sub":
				sent = true
				w.WriteHeader(200)
			default:
				t.Error(r.URL.Path)
				w.WriteHeader(400)
			}
		}))
		credentials, _ := newTestCredentials(t)
		a := eventReview{}
		a.cfg = &uploadConfig{client: newAPIClient(server.URL, server.Client(), newTokenSource(credentials))}
		err := a.finish(context.Background(), "sub", "version", "event")
		server.Close()
		if (err != nil) != unexpected || sent == unexpected || (!unexpected && len(items) != 2) {
			t.Fatalf("unexpected=%v sent=%v err=%v", unexpected, sent, err)
		}
	}
}
