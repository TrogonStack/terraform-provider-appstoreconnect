package provider

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/go-retryablehttp"
)

const testAssetURL = "https://store-test.blobstore.apple.com"

type testAssetTransport func(*http.Request) (*http.Response, error)

func (f testAssetTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func testAssetClient(t *testing.T, handler http.HandlerFunc) *http.Client {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	client := newAssetUploadClient()
	inner := client.Transport.(*retryablehttp.RoundTripper).Client.HTTPClient
	inner.Transport = testAssetTransport(func(req *http.Request) (*http.Response, error) {
		local := req.Clone(req.Context())
		local.URL.Host = server.Listener.Addr().String()
		return server.Client().Transport.RoundTrip(local)
	})
	return client
}

func TestAssetPreflight(t *testing.T) {
	good := uploadOperation{URL: testAssetURL + "/part", Method: http.MethodPut, Length: 1}
	last := good
	last.URL = "https://store-test.object-storage.apple.com/part"
	last.Offset = 1
	if err := validateUploadOperations([]uploadOperation{last, good}, 2); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*uploadOperation){
		func(o *uploadOperation) { o.Length = math.MaxInt64 },
		func(o *uploadOperation) { o.Offset = 0 },
		func(o *uploadOperation) { o.Offset = 2 },
		func(o *uploadOperation) { o.Length = 0 },
		func(o *uploadOperation) { o.Method = http.MethodPost },
		func(o *uploadOperation) { o.URL = "http://store-test.blobstore.apple.com/part" },
		func(o *uploadOperation) { o.URL = testAssetURL + ".example.invalid" },
		func(o *uploadOperation) { o.URL = "https://localhost/part" },
		func(o *uploadOperation) { o.URL = "https://user@" + strings.TrimPrefix(testAssetURL, "https://") },
	} {
		invalid := last
		change(&invalid)
		client := &http.Client{Transport: testAssetTransport(func(*http.Request) (*http.Response, error) {
			t.Fatal("sent part before checking the full operation list")
			return nil, nil
		})}
		if err := uploadAsset(t.Context(), client, []uploadOperation{good, invalid}, []byte("ab")); err == nil {
			t.Fatal("accepted invalid operation")
		}
	}
	if err := validateUploadOperations([]uploadOperation{good}, 2); err == nil {
		t.Fatal("accepted truncated upload")
	}
}

func TestAssetRefusesRedirectAndRedactsErrors(t *testing.T) {
	for _, code := range []int{307, 308, 403} {
		var calls atomic.Int32
		client := testAssetClient(t, func(w http.ResponseWriter, r *http.Request) {
			calls.Add(1)
			if r.URL.Path == "/next" {
				t.Error("followed redirect")
				return
			}
			w.Header().Set("Location", testAssetURL+"/next")
			http.Error(w, "private-response", code)
		})
		checkAssetError(t, client)
		if calls.Load() != 1 {
			t.Errorf("got %d calls", calls.Load())
		}
	}
	checkAssetError(t, &http.Client{Transport: testAssetTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("private-response") })})
}
func checkAssetError(t *testing.T, client *http.Client) {
	t.Helper()
	op := uploadOperation{URL: testAssetURL + "/part?private-query", Length: 1, Method: http.MethodPut}
	err := uploadAsset(context.Background(), client, []uploadOperation{op}, []byte("a"))
	if err == nil || strings.Contains(err.Error(), "private-") {
		t.Error("expected a redacted upload error")
	}
}
