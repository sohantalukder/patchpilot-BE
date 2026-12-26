package storetest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"google.golang.org/api/androidpublisher/v3"
)

// PlayToken is the access token the fake Play server hands out and expects.
const PlayToken = "fake-play-token"

// Play is an in-memory Google Play Developer API: the token exchange,
// edits, tracks, resumable and multipart bundle uploads, and commit. Like
// Play, a commit ends every other open edit.
type Play struct {
	URL    string
	Client *http.Client

	mu               sync.Mutex
	apps             map[string]*playApp
	edits            map[string]*playEdit
	sessions         map[string]*playSession
	next             int
	reviewInProgress bool
	conflictCommits  int
	stats            PlayStats
}

// PlayStats counts what the fake saw.
type PlayStats struct {
	EditsInserted, EditsCommitted, EditsDeleted int
	// UploadChunks counts resumable chunks; a multipart upload counts one.
	UploadChunks int
	// ReviewsCancelled counts commits that would have cancelled a review in
	// progress (any changesInReviewBehavior but ERROR_IF_IN_REVIEW).
	ReviewsCancelled int
}

type playApp struct {
	tracks   map[string][]*androidpublisher.TrackRelease
	bundles  map[int64][]byte
	nextCode int64
}

type playEdit struct {
	pkg     string
	open    bool
	tracks  map[string][]*androidpublisher.TrackRelease
	bundles map[int64][]byte
}

type playSession struct {
	pkg, edit string
	data      []byte
}

// NewPlay starts a fake Play server over TLS; Client trusts it.
func NewPlay(t testing.TB) *Play {
	p := &Play{apps: map[string]*playApp{}, edits: map[string]*playEdit{}, sessions: map[string]*playSession{}}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", p.token)
	const app = "/androidpublisher/v3/applications/{pkg}"
	mux.HandleFunc("POST "+app+"/edits", p.auth(p.insertEdit))
	mux.HandleFunc("DELETE "+app+"/edits/{edit}", p.auth(p.deleteEdit))
	mux.HandleFunc("POST "+app+"/edits/{edit}", p.auth(p.commit)) // {edit} is "<id>:commit"
	mux.HandleFunc("GET "+app+"/edits/{edit}/tracks", p.auth(p.listTracks))
	mux.HandleFunc("GET "+app+"/edits/{edit}/tracks/{track}", p.auth(p.getTrack))
	mux.HandleFunc("PUT "+app+"/edits/{edit}/tracks/{track}", p.auth(p.updateTrack))
	mux.HandleFunc("POST /upload"+app+"/edits/{edit}/bundles", p.auth(p.startUpload))
	mux.HandleFunc("POST /upload-sessions/{id}", p.auth(p.uploadChunk))
	srv := httptest.NewTLSServer(mux)
	t.Cleanup(srv.Close)
	p.URL, p.Client = srv.URL, srv.Client()
	return p
}

// AddApp makes an app with the standard tracks, all empty. The first bundle
// gets version code 100.
func (p *Play) AddApp(pkg string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.apps[pkg] = &playApp{
		tracks:   map[string][]*androidpublisher.TrackRelease{"production": nil, "beta": nil, "alpha": nil, "internal": nil},
		bundles:  map[int64][]byte{},
		nextCode: 100,
	}
}

// Releases is a copy of a track's committed releases.
func (p *Play) Releases(pkg, track string) []*androidpublisher.TrackRelease {
	p.mu.Lock()
	defer p.mu.Unlock()
	return cloneReleases(p.apps[pkg].tracks[track])
}

// Bundle is the committed bundle with this version code, or nil.
func (p *Play) Bundle(pkg string, code int64) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.apps[pkg].bundles[code]
}

// SetReviewInProgress makes commits see changes in review.
func (p *Play) SetReviewInProgress(on bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reviewInProgress = on
}

// ConflictOnNextCommits makes the next n commits find their edit already
// ended, as when another client commits first.
func (p *Play) ConflictOnNextCommits(n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conflictCommits = n
}

// Stats is a copy of the counters.
func (p *Play) Stats() PlayStats {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stats
}

// OpenEdits counts edits neither committed, deleted nor ended.
func (p *Play) OpenEdits() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, e := range p.edits {
		if e.open {
			n++
		}
	}
	return n
}

func (p *Play) token(w http.ResponseWriter, r *http.Request) {
	if r.FormValue("grant_type") != "urn:ietf:params:oauth:grant-type:jwt-bearer" || r.FormValue("assertion") == "" {
		http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"access_token": PlayToken, "token_type": "Bearer", "expires_in": 3600})
}

func (p *Play) auth(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+PlayToken {
			playError(w, http.StatusUnauthorized, "", "Request had invalid authentication credentials.")
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		h(w, r)
	}
}

func playError(w http.ResponseWriter, code int, reason, msg string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{
		"code": code, "message": msg, "errors": []map[string]string{{"reason": reason, "message": msg}},
	}})
}

// openEdit finds an open edit of the request's app or writes Play's answer.
func (p *Play) openEdit(w http.ResponseWriter, pkg, id string) *playEdit {
	e := p.edits[id]
	if e == nil || e.pkg != pkg || !e.open {
		playError(w, http.StatusBadRequest, "", "This Edit has been deleted.")
		return nil
	}
	return e
}

func (p *Play) insertEdit(w http.ResponseWriter, r *http.Request) {
	pkg := r.PathValue("pkg")
	a := p.apps[pkg]
	if a == nil {
		playError(w, http.StatusNotFound, "notFound", "Package not found: "+pkg+".")
		return
	}
	p.next++
	id := fmt.Sprintf("edit-%d", p.next)
	tracks := map[string][]*androidpublisher.TrackRelease{}
	for name, rs := range a.tracks {
		tracks[name] = cloneReleases(rs)
	}
	p.edits[id] = &playEdit{pkg: pkg, open: true, tracks: tracks, bundles: map[int64][]byte{}}
	p.stats.EditsInserted++
	writeJSON(w, http.StatusOK, androidpublisher.AppEdit{Id: id, ExpiryTimeSeconds: "3600"})
}

func (p *Play) deleteEdit(w http.ResponseWriter, r *http.Request) {
	e := p.openEdit(w, r.PathValue("pkg"), r.PathValue("edit"))
	if e == nil {
		return
	}
	e.open = false
	p.stats.EditsDeleted++
	w.WriteHeader(http.StatusNoContent)
}

func (p *Play) commit(w http.ResponseWriter, r *http.Request) {
	id, ok := strings.CutSuffix(r.PathValue("edit"), ":commit")
	if !ok {
		http.NotFound(w, r)
		return
	}
	e := p.openEdit(w, r.PathValue("pkg"), id)
	if e == nil {
		return
	}
	if p.conflictCommits > 0 {
		p.conflictCommits--
		e.open = false
		playError(w, http.StatusBadRequest, "", "This Edit has been deleted.")
		return
	}
	if p.reviewInProgress {
		if r.URL.Query().Get("changesInReviewBehavior") == "ERROR_IF_IN_REVIEW" {
			playError(w, http.StatusBadRequest, "", "Changes are currently in review and cannot be sent for review automatically.")
			return
		}
		p.stats.ReviewsCancelled++
	}
	a := p.apps[e.pkg]
	a.tracks = e.tracks
	for code, b := range e.bundles {
		a.bundles[code] = b
	}
	for _, other := range p.edits {
		if other.pkg == e.pkg {
			other.open = false
		}
	}
	p.stats.EditsCommitted++
	writeJSON(w, http.StatusOK, androidpublisher.AppEdit{Id: id})
}

func (p *Play) listTracks(w http.ResponseWriter, r *http.Request) {
	e := p.openEdit(w, r.PathValue("pkg"), r.PathValue("edit"))
	if e == nil {
		return
	}
	res := androidpublisher.TracksListResponse{Kind: "androidpublisher#tracksListResponse"}
	for name, rs := range e.tracks {
		res.Tracks = append(res.Tracks, &androidpublisher.Track{Track: name, Releases: cloneReleases(rs)})
	}
	writeJSON(w, http.StatusOK, res)
}

func (p *Play) getTrack(w http.ResponseWriter, r *http.Request) {
	e := p.openEdit(w, r.PathValue("pkg"), r.PathValue("edit"))
	if e == nil {
		return
	}
	name := r.PathValue("track")
	rs, ok := e.tracks[name]
	if !ok {
		playError(w, http.StatusNotFound, "notFound", "Track not found: "+name)
		return
	}
	writeJSON(w, http.StatusOK, androidpublisher.Track{Track: name, Releases: cloneReleases(rs)})
}

// updateTrack applies the documented rules a real track update enforces.
func (p *Play) updateTrack(w http.ResponseWriter, r *http.Request) {
	e := p.openEdit(w, r.PathValue("pkg"), r.PathValue("edit"))
	if e == nil {
		return
	}
	name := r.PathValue("track")
	if _, ok := e.tracks[name]; !ok {
		playError(w, http.StatusNotFound, "notFound", "Track not found: "+name)
		return
	}
	var t androidpublisher.Track
	if err := json.NewDecoder(r.Body).Decode(&t); err != nil {
		playError(w, http.StatusBadRequest, "badRequest", "Invalid JSON.")
		return
	}
	if msg := p.checkReleases(e, e.tracks[name], t.Releases); msg != "" {
		playError(w, http.StatusBadRequest, "badRequest", msg)
		return
	}
	e.tracks[name] = cloneReleases(t.Releases)
	t.Track = name
	writeJSON(w, http.StatusOK, t)
}

func (p *Play) checkReleases(e *playEdit, old, rs []*androidpublisher.TrackRelease) string {
	a := p.apps[e.pkg]
	staged, completed := 0, 0
	for _, rel := range rs {
		switch rel.Status {
		case "draft", "completed":
			if rel.UserFraction != 0 {
				return "userFraction can only be set with status inProgress or halted."
			}
			if rel.Status == "completed" {
				completed++
			}
		case "inProgress", "halted":
			if rel.UserFraction <= 0 || rel.UserFraction >= 1 {
				return "userFraction must be greater than 0 and less than 1."
			}
			staged++
		default:
			return "Invalid release status: " + rel.Status
		}
		if rel.InAppUpdatePriority < 0 || rel.InAppUpdatePriority > 5 {
			return "inAppUpdatePriority must be between 0 and 5."
		}
		if len(rel.VersionCodes) == 0 {
			return "A release needs at least one version code."
		}
		for _, c := range rel.VersionCodes {
			if a.bundles[c] == nil && e.bundles[c] == nil {
				return fmt.Sprintf("Version code %d is not in this app.", c)
			}
		}
		for _, o := range old {
			if o.Status != "draft" && slicesEqual(o.VersionCodes, rel.VersionCodes) && o.InAppUpdatePriority != rel.InAppUpdatePriority {
				return "inAppUpdatePriority cannot be changed once the release is rolled out."
			}
		}
	}
	if staged > 1 || completed > 1 {
		return "A track can have at most one staged and one completed release."
	}
	return ""
}

func slicesEqual(a, b []int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func cloneReleases(rs []*androidpublisher.TrackRelease) []*androidpublisher.TrackRelease {
	if rs == nil {
		return nil
	}
	b, _ := json.Marshal(rs)
	var out []*androidpublisher.TrackRelease
	_ = json.Unmarshal(b, &out)
	return out
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
