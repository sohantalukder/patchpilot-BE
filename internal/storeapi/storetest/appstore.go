package storetest

import (
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// AppStore is an in-memory App Store Connect API: apps, build uploads with
// presigned part URLs, builds and their processing, TestFlight groups,
// versions, review submissions and phased releases. Every /v1 call must
// carry an ES256 token from the key it was made with.
type AppStore struct {
	URL    string
	Client *http.Client
	// IssuerID, KeyID and P8 are the API key the fake accepts.
	IssuerID, KeyID string
	P8              []byte
	// PartSize is how many bytes each upload operation covers.
	PartSize int64

	mu   sync.Mutex
	pub  *ecdsa.PublicKey
	next int
	// rateLimited is how many coming /v1 calls get a 429.
	rateLimited int
	// uploadFailure, when set, fails the next build upload with this error code.
	uploadFailure string
	// buildOutcome is the processingState new builds end in (VALID by default).
	buildOutcome string
	calls        int
	partAuth     bool

	apps        map[string]string // id -> bundle ID
	groups      map[string]*ascGroup
	uploads     map[string]*ascUpload
	files       map[string]*ascFile
	builds      map[string]*ASCBuild
	versions    map[string]*ASCVersion
	submissions map[string]*ASCSubmission
	phased      map[string]*ASCPhased
}

type ascGroup struct {
	appID, name string
	builds      []string
}

type ascUpload struct {
	appID, version, number string
	state                  string
	errCode                string
	buildID                string
	polls                  int
}

type ascFile struct {
	uploadID string
	size     int64
	data     []byte
	got      map[int64]bool
}

// ASCBuild is a build the fake knows.
type ASCBuild struct {
	ID, AppID, Version, Number, ProcessingState string
}

// ASCVersion is an App Store version the fake knows.
type ASCVersion struct {
	ID, AppID, VersionString, State, BuildID string
}

// ASCSubmission is a review submission the fake knows.
type ASCSubmission struct {
	ID, AppID, State string
	Versions         []string
}

// ASCPhased is a phased release the fake knows.
type ASCPhased struct {
	ID, VersionID, State string
}

// NewAppStore starts a fake App Store Connect server over TLS with a fresh API key; Client trusts it.
func NewAppStore(t testing.TB) *AppStore {
	p8, key := P8(t)
	a := &AppStore{
		IssuerID: "69a6de70-0000-47e3-e053-5b8c7c11a4d1", KeyID: "FAKEKEY123", P8: p8, PartSize: 64 << 10, pub: &key.PublicKey,
		buildOutcome: "VALID",
		apps:         map[string]string{}, groups: map[string]*ascGroup{}, uploads: map[string]*ascUpload{}, files: map[string]*ascFile{},
		builds: map[string]*ASCBuild{}, versions: map[string]*ASCVersion{}, submissions: map[string]*ASCSubmission{}, phased: map[string]*ASCPhased{},
	}
	mux := http.NewServeMux()
	h := func(pattern string, fn http.HandlerFunc) { mux.HandleFunc(pattern, a.auth(fn)) }
	h("GET /v1/apps", a.listApps)
	h("POST /v1/buildUploads", a.createUpload)
	h("GET /v1/buildUploads/{id}", a.getUpload)
	h("POST /v1/buildUploadFiles", a.createFile)
	h("PATCH /v1/buildUploadFiles/{id}", a.commitFile)
	mux.HandleFunc("PUT /upload-parts/{file}/{offset}", a.putPart)
	h("GET /v1/builds", a.listBuilds)
	h("GET /v1/builds/{id}", a.getBuild)
	h("GET /v1/betaGroups", a.listGroups)
	h("POST /v1/betaGroups/{id}/relationships/builds", a.addToGroup)
	h("GET /v1/apps/{id}/appStoreVersions", a.listVersions)
	h("POST /v1/appStoreVersions", a.createVersion)
	h("GET /v1/appStoreVersions/{id}", a.getVersion)
	h("PATCH /v1/appStoreVersions/{id}/relationships/build", a.attachBuild)
	h("GET /v1/appStoreVersions/{id}/build", a.getVersionBuild)
	h("GET /v1/reviewSubmissions", a.listSubmissions)
	h("POST /v1/reviewSubmissions", a.createSubmission)
	h("POST /v1/reviewSubmissionItems", a.createSubmissionItem)
	h("PATCH /v1/reviewSubmissions/{id}", a.updateSubmission)
	h("GET /v1/appStoreVersions/{id}/appStoreVersionPhasedRelease", a.getPhased)
	h("POST /v1/appStoreVersionPhasedReleases", a.createPhased)
	h("PATCH /v1/appStoreVersionPhasedReleases/{id}", a.updatePhased)
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	a.URL, a.Client = srv.URL, srv.Client()
	return a
}

// AddApp registers an app and returns its ID.
func (a *AppStore) AddApp(bundleID string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := a.id("app")
	a.apps[id] = bundleID
	return id
}

// AddBetaGroup adds a TestFlight group to an app and returns its ID.
func (a *AppStore) AddBetaGroup(appID, name string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	id := a.id("group")
	a.groups[id] = &ascGroup{appID: appID, name: name}
	return id
}

// BetaGroupBuilds lists the build IDs in a TestFlight group.
func (a *AppStore) BetaGroupBuilds(groupID string) []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.groups[groupID].builds...)
}

// RateLimitNext makes the next n /v1 calls answer 429 with Retry-After: 0.
func (a *AppStore) RateLimitNext(n int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rateLimited = n
}

// FailNextUpload makes the next build upload end FAILED with this error code.
func (a *AppStore) FailNextUpload(code string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.uploadFailure = code
}

// SetBuildOutcome sets the processingState new builds end in: VALID, FAILED or INVALID.
func (a *AppStore) SetBuildOutcome(state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.buildOutcome = state
}

// Calls counts /v1 requests, refused ones included.
func (a *AppStore) Calls() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.calls
}

// PartsCarriedToken reports whether any upload part request carried an Authorization header.
func (a *AppStore) PartsCarriedToken() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.partAuth
}

// UploadedBytes is what arrived for a build upload's file, in order.
func (a *AppStore) UploadedBytes(uploadID string) []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range a.files {
		if f.uploadID == uploadID {
			return append([]byte(nil), f.data...)
		}
	}
	return nil
}

// Version is a copy of an App Store version, or nil.
func (a *AppStore) Version(id string) *ASCVersion {
	a.mu.Lock()
	defer a.mu.Unlock()
	if v := a.versions[id]; v != nil {
		c := *v
		return &c
	}
	return nil
}

// SetVersionState sets a version's appVersionState, e.g. READY_FOR_DISTRIBUTION.
func (a *AppStore) SetVersionState(id, state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.versions[id].State = state
}

// Submissions lists copies of every review submission.
func (a *AppStore) Submissions() []ASCSubmission {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []ASCSubmission
	for _, s := range a.submissions {
		c := *s
		c.Versions = append([]string(nil), s.Versions...)
		out = append(out, c)
	}
	return out
}

// Phased is a copy of a version's phased release, or nil.
func (a *AppStore) Phased(versionID string) *ASCPhased {
	a.mu.Lock()
	defer a.mu.Unlock()
	if p := a.phasedOf(versionID); p != nil {
		c := *p
		return &c
	}
	return nil
}

func (a *AppStore) phasedOf(versionID string) *ASCPhased {
	for _, p := range a.phased {
		if p.VersionID == versionID {
			return p
		}
	}
	return nil
}

func (a *AppStore) id(kind string) string {
	a.next++
	return fmt.Sprintf("%s-%d", kind, a.next)
}

// auth checks the token as Apple documents it, then serializes the handler.
func (a *AppStore) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.calls++
		if a.rateLimited > 0 {
			a.rateLimited--
			w.Header().Set("Retry-After", "0")
			w.Header().Set("X-Rate-Limit", "user-hour-lim:3500;user-hour-rem:0;")
			ascError(w, http.StatusTooManyRequests, "RATE_LIMIT_EXCEEDED", "The request rate limit has been reached.")
			return
		}
		if err := a.checkToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")); err != nil {
			ascError(w, http.StatusUnauthorized, "NOT_AUTHORIZED", err.Error())
			return
		}
		h(w, r)
	}
}

func (a *AppStore) checkToken(raw string) error {
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		return fmt.Errorf("not an ES256 token")
	}
	if h := tok.Headers[0]; h.KeyID != a.KeyID || h.ExtraHeaders["typ"] != "JWT" {
		return fmt.Errorf("wrong kid or typ")
	}
	var c jwt.Claims
	if err := tok.Claims(a.pub, &c); err != nil {
		return fmt.Errorf("bad signature")
	}
	if c.Issuer != a.IssuerID || !c.Audience.Contains("appstoreconnect-v1") || c.IssuedAt == nil || c.Expiry == nil {
		return fmt.Errorf("wrong claims")
	}
	if life := c.Expiry.Time().Sub(c.IssuedAt.Time()); life <= 0 || life > 20*time.Minute || time.Now().After(c.Expiry.Time()) {
		return fmt.Errorf("token lifetime")
	}
	return nil
}

func ascError(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string]any{"errors": []map[string]string{{
		"status": fmt.Sprint(status), "code": code, "title": http.StatusText(status), "detail": detail,
	}}})
}

// ascDoc is a JSON:API request document.
type ascDoc struct {
	Data struct {
		Type          string                     `json:"type"`
		ID            string                     `json:"id"`
		Attributes    map[string]json.RawMessage `json:"attributes"`
		Relationships map[string]struct {
			Data json.RawMessage `json:"data"`
		} `json:"relationships"`
	} `json:"data"`
}

func readDoc(w http.ResponseWriter, r *http.Request, typ string) (*ascDoc, bool) {
	var d ascDoc
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil || d.Data.Type != typ {
		ascError(w, http.StatusBadRequest, "PARAMETER_ERROR.INVALID", "expected a "+typ+" document")
		return nil, false
	}
	return &d, true
}

func (d *ascDoc) str(name string) string {
	var s string
	_ = json.Unmarshal(d.Data.Attributes[name], &s)
	return s
}

func (d *ascDoc) rel(name, typ string) string {
	var res struct{ Type, ID string }
	_ = json.Unmarshal(d.Data.Relationships[name].Data, &res)
	if res.Type != typ {
		return ""
	}
	return res.ID
}

func one(typ, id string, attrs map[string]any) map[string]any {
	return map[string]any{"type": typ, "id": id, "attributes": attrs}
}

func (a *AppStore) listApps(w http.ResponseWriter, r *http.Request) {
	want := r.URL.Query().Get("filter[bundleId]")
	data := []any{}
	for id, b := range a.apps {
		if strings.HasPrefix(b, want) {
			data = append(data, one("apps", id, map[string]any{"bundleId": b}))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

// AddOpenSubmission adds a READY_FOR_REVIEW submission that already holds
// these versions, as an interrupted earlier run would leave it.
func (a *AppStore) AddOpenSubmission(appID string, versionIDs ...string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := &ASCSubmission{ID: a.id("submission"), AppID: appID, State: "READY_FOR_REVIEW", Versions: versionIDs}
	a.submissions[s.ID] = s
	return s.ID
}
