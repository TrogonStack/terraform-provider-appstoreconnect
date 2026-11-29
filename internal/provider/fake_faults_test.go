package provider

import (
	"net/http"
	"strings"
)

// fakeFault makes one matching request fail without reaching the fake's
// endpoints, after letting skip matching requests through.
type fakeFault struct {
	method string
	path   string // substring of the request path
	skip   int
	status int
}

// failRequest registers a one-shot failure of a request, for the Nth matching
// request (skip counts the ones let through first). A 400 is not retried by the
// client, a 500 is only retried for requests other than POST.
func (f *fakeAppStoreConnect) failRequest(method, pathContains string, skip, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faults = append(f.faults, &fakeFault{method: method, path: pathContains, skip: skip, status: status})
}

func (f *fakeAppStoreConnect) injectFault(w http.ResponseWriter, r *http.Request) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, fault := range f.faults {
		if fault.method != r.Method || !strings.Contains(r.URL.Path, fault.path) {
			continue
		}
		if fault.skip > 0 {
			fault.skip--
			return false
		}
		f.faults = append(f.faults[:i], f.faults[i+1:]...)
		writeError(w, fault.status, "UNEXPECTED_ERROR", "injected failure")
		return true
	}
	return false
}
