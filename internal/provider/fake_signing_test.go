package provider

import (
	"encoding/base64"
	"maps"
	"net/http"
	"slices"
	"strings"
)

type fakeCertificate struct {
	attributes certificateAttributes
	csr        string
}

type fakeDevice struct {
	attributes deviceAttributes
}

type fakeSigning struct {
	certificates map[string]*fakeCertificate
	devices      map[string]*fakeDevice

	certificateDeleteReportsNotFound bool
	certificateCreateFailure         fakeCreateFailure
	certificateCreates               int
	certificateReads                 int
	lastCertificateCreate            certificateCreateAttributes
	lastCertificateUpdate            certificateUpdateAttributes
	certificateUpdates               int

	deviceCreateFailure fakeCreateFailure
	deviceReads         int
	deviceUpdates       []deviceUpdateAttributes
	deviceDisables      int
}

// signing returns the certificate and device state. The caller must hold f.mu.
func (f *fakeAppStoreConnect) signing() *fakeSigning {
	if f.signingState == nil {
		f.signingState = &fakeSigning{
			certificates: map[string]*fakeCertificate{},
			devices:      map[string]*fakeDevice{},
		}
	}
	return f.signingState
}

func (f *fakeAppStoreConnect) registerSigningRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/certificates", f.createCertificate)
	mux.HandleFunc("GET /v1/certificates/{id}", f.getCertificate)
	mux.HandleFunc("PATCH /v1/certificates/{id}", f.updateCertificate)
	mux.HandleFunc("DELETE /v1/certificates/{id}", f.deleteCertificate)

	mux.HandleFunc("GET /v1/devices", f.listDevices)
	mux.HandleFunc("POST /v1/devices", f.createDevice)
	mux.HandleFunc("GET /v1/devices/{id}", f.getDevice)
	mux.HandleFunc("PATCH /v1/devices/{id}", f.updateDevice)
}

func fakeCertificateContent(csr string) string {
	return base64.StdEncoding.EncodeToString([]byte("DER:" + csr))
}

func (f *fakeAppStoreConnect) addCertificate(certificateType string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.storeCertificate(certificateType, "existing")
}

// storeCertificate persists a certificate. The caller must hold f.mu.
func (f *fakeAppStoreConnect) storeCertificate(certificateType, csr string) string {
	state := f.signing()
	id := f.newID("CERT")
	activated := true
	state.certificates[id] = &fakeCertificate{csr: csr, attributes: certificateAttributes{
		Name:               "Example Certificate",
		CertificateType:    certificateType,
		DisplayName:        "Example Developer",
		SerialNumber:       "SERIAL" + id,
		Platform:           "IOS",
		ExpirationDate:     "2027-01-01T00:00:00.000+0000",
		CertificateContent: fakeCertificateContent(csr),
		Activated:          &activated,
	}}
	return id
}

func (f *fakeAppStoreConnect) certificateResource(id string) certificateResource {
	return certificateResource{Type: resourceTypeCertificates, ID: id, Attributes: f.signing().certificates[id].attributes}
}

func (f *fakeAppStoreConnect) createCertificate(w http.ResponseWriter, r *http.Request) {
	var in document[certificateCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	a := in.Data.Attributes
	if in.Data.Type != resourceTypeCertificates {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.TYPE.INVALID", "type certificates is required")
		return
	}
	if !slices.Contains(certificateTypes, a.CertificateType) {
		writeInvalidAttribute(w, "certificateType", "The certificate type is not valid.")
		return
	}
	if !strings.Contains(a.CSRContent, "CERTIFICATE REQUEST") {
		writeInvalidAttribute(w, "csrContent", "The certificate signing request is not valid.")
		return
	}
	state.certificateCreates++
	state.lastCertificateCreate = a
	failure := state.certificateCreateFailure
	state.certificateCreateFailure = createSucceeds
	if failure == createFailsBeforePersisting {
		writeServerError(w)
		return
	}
	id := f.storeCertificate(a.CertificateType, a.CSRContent)
	if failure == createFailsAfterPersisting {
		writeServerError(w)
		return
	}
	writeJSON(w, http.StatusCreated, document[certificateResource]{Data: f.certificateResource(id)})
}

func (f *fakeAppStoreConnect) getCertificate(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	state.certificateReads++
	id := r.PathValue("id")
	if _, ok := state.certificates[id]; !ok {
		writeNotFound(w, "certificates", id)
		return
	}
	writeJSON(w, http.StatusOK, document[certificateResource]{Data: f.certificateResource(id)})
}

func (f *fakeAppStoreConnect) updateCertificate(w http.ResponseWriter, r *http.Request) {
	var in document[certificateUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	id := r.PathValue("id")
	certificate, ok := state.certificates[id]
	if !ok {
		writeNotFound(w, "certificates", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeCertificates {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this certificate")
		return
	}
	state.certificateUpdates++
	state.lastCertificateUpdate = in.Data.Attributes
	if in.Data.Attributes.Activated != nil {
		activated := *in.Data.Attributes.Activated
		certificate.attributes.Activated = &activated
	}
	writeJSON(w, http.StatusOK, document[certificateResource]{Data: f.certificateResource(id)})
}

func (f *fakeAppStoreConnect) deleteCertificate(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	id := r.PathValue("id")
	if _, ok := state.certificates[id]; !ok {
		writeNotFound(w, "certificates", id)
		return
	}
	delete(state.certificates, id)
	if state.certificateDeleteReportsNotFound {
		writeNotFound(w, "certificates", id)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (f *fakeAppStoreConnect) addDevice(attributes deviceAttributes) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.storeDevice(attributes)
}

// storeDevice persists a device. The caller must hold f.mu.
func (f *fakeAppStoreConnect) storeDevice(attributes deviceAttributes) string {
	if attributes.Status == "" {
		attributes.Status = "ENABLED"
	}
	if attributes.DeviceClass == "" {
		attributes.DeviceClass = "IPHONE"
	}
	if attributes.Model == "" {
		attributes.Model = "iPhone 15"
	}
	if attributes.AddedDate == "" {
		attributes.AddedDate = "2026-01-01T00:00:00.000+0000"
	}
	id := f.newID("DEV")
	f.signing().devices[id] = &fakeDevice{attributes: attributes}
	return id
}

func (f *fakeAppStoreConnect) deviceResource(id string) deviceResource {
	return deviceResource{Type: resourceTypeDevices, ID: id, Attributes: f.signing().devices[id].attributes}
}

func (f *fakeAppStoreConnect) deviceUDIDTaken(udid string) bool {
	for _, d := range f.signing().devices {
		if d.attributes.UDID == udid {
			return true
		}
	}
	return false
}

func (f *fakeAppStoreConnect) listDevices(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	// Like the real API, filter[udid] is not an exact match.
	filter := r.URL.Query().Get("filter[udid]")
	out := []deviceResource{}
	for _, id := range slices.Sorted(maps.Keys(state.devices)) {
		if filter == "" || strings.HasPrefix(state.devices[id].attributes.UDID, filter) {
			out = append(out, f.deviceResource(id))
		}
	}
	writePage(w, r, out)
}

func (f *fakeAppStoreConnect) createDevice(w http.ResponseWriter, r *http.Request) {
	var in document[deviceCreate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	a := in.Data.Attributes
	if in.Data.Type != resourceTypeDevices {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.TYPE.INVALID", "type devices is required")
		return
	}
	if !slices.Contains(devicePlatforms, a.Platform) {
		writeInvalidAttribute(w, "platform", "The platform is not valid.")
		return
	}
	if f.deviceUDIDTaken(a.UDID) {
		writeAttributeConflict(w, "udid", "A device with this UDID is already registered.")
		return
	}
	failure := state.deviceCreateFailure
	state.deviceCreateFailure = createSucceeds
	if failure == createFailsBeforePersisting {
		writeServerError(w)
		return
	}
	id := f.storeDevice(deviceAttributes{Name: a.Name, Platform: a.Platform, UDID: a.UDID})
	if failure == createFailsAfterPersisting {
		writeServerError(w)
		return
	}
	writeJSON(w, http.StatusCreated, document[deviceResource]{Data: f.deviceResource(id)})
}

func (f *fakeAppStoreConnect) getDevice(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	state.deviceReads++
	id := r.PathValue("id")
	if _, ok := state.devices[id]; !ok {
		writeNotFound(w, "devices", id)
		return
	}
	writeJSON(w, http.StatusOK, document[deviceResource]{Data: f.deviceResource(id)})
}

func (f *fakeAppStoreConnect) updateDevice(w http.ResponseWriter, r *http.Request) {
	var in document[deviceUpdate]
	if !readBody(w, r, &in) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	state := f.signing()
	id := r.PathValue("id")
	device, ok := state.devices[id]
	if !ok {
		writeNotFound(w, "devices", id)
		return
	}
	if in.Data.ID != id || in.Data.Type != resourceTypeDevices {
		writeError(w, http.StatusConflict, "ENTITY_ERROR.ATTRIBUTE.INVALID", "the body does not identify this device")
		return
	}
	a := in.Data.Attributes
	if a.Status != nil && !slices.Contains(deviceStatuses, *a.Status) {
		writeInvalidAttribute(w, "status", "The status is not valid.")
		return
	}
	state.deviceUpdates = append(state.deviceUpdates, a)
	if a.Status != nil && *a.Status == deviceStatusDisabled {
		state.deviceDisables++
	}
	setIfPresent(&device.attributes.Name, a.Name)
	setIfPresent(&device.attributes.Status, a.Status)
	writeJSON(w, http.StatusOK, document[deviceResource]{Data: f.deviceResource(id)})
}
