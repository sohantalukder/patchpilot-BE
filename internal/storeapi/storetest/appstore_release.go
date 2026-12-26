package storetest

import (
	"encoding/json"
	"net/http"
	"slices"
)

func (a *AppStore) listGroups(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data := []any{}
	for id, g := range a.groups {
		if g.appID == q.Get("filter[app]") && g.name == q.Get("filter[name]") {
			data = append(data, one("betaGroups", id, map[string]any{"name": g.name}))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (a *AppStore) addToGroup(w http.ResponseWriter, r *http.Request) {
	g := a.groups[r.PathValue("id")]
	var body struct{ Data []struct{ Type, ID string } }
	if g == nil || json.NewDecoder(r.Body).Decode(&body) != nil || len(body.Data) == 0 {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such beta group")
		return
	}
	for _, b := range body.Data {
		build := a.builds[b.ID]
		if b.Type != "builds" || build == nil || build.AppID != g.appID || build.ProcessingState != "VALID" {
			ascError(w, http.StatusConflict, "ENTITY_ERROR", "the build is not a processed build of this app")
			return
		}
		g.builds = append(g.builds, b.ID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func versionDoc(v *ASCVersion) map[string]any {
	return one("appStoreVersions", v.ID, map[string]any{"versionString": v.VersionString, "appVersionState": v.State, "platform": "IOS"})
}

func (a *AppStore) listVersions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data := []any{}
	for _, v := range a.versions {
		if v.AppID == r.PathValue("id") && q.Get("filter[platform]") == "IOS" && (q.Get("filter[versionString]") == "" || v.VersionString == q.Get("filter[versionString]")) {
			data = append(data, versionDoc(v))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (a *AppStore) createVersion(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "appStoreVersions")
	if !ok {
		return
	}
	appID := d.rel("app", "apps")
	if a.apps[appID] == "" || d.str("platform") != "IOS" || d.str("versionString") == "" {
		ascError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR", "app, platform and versionString are required")
		return
	}
	for _, v := range a.versions {
		if v.AppID == appID && v.VersionString == d.str("versionString") {
			ascError(w, http.StatusConflict, "ENTITY_ERROR.DUPLICATE", "this version already exists")
			return
		}
	}
	v := &ASCVersion{ID: a.id("version"), AppID: appID, VersionString: d.str("versionString"), State: "PREPARE_FOR_SUBMISSION"}
	a.versions[v.ID] = v
	writeJSON(w, http.StatusCreated, map[string]any{"data": versionDoc(v)})
}

func (a *AppStore) getVersion(w http.ResponseWriter, r *http.Request) {
	v := a.versions[r.PathValue("id")]
	if v == nil {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such version")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": versionDoc(v)})
}

func (a *AppStore) getVersionBuild(w http.ResponseWriter, r *http.Request) {
	v := a.versions[r.PathValue("id")]
	if v == nil {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such version")
		return
	}
	var data any
	if b := a.builds[v.BuildID]; b != nil {
		data = buildDoc(b)
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (a *AppStore) attachBuild(w http.ResponseWriter, r *http.Request) {
	v := a.versions[r.PathValue("id")]
	var body struct{ Data struct{ Type, ID string } }
	if v == nil || json.NewDecoder(r.Body).Decode(&body) != nil {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such version")
		return
	}
	b := a.builds[body.Data.ID]
	if body.Data.Type != "builds" || b == nil || b.AppID != v.AppID || b.Version != v.VersionString || b.ProcessingState != "VALID" {
		ascError(w, http.StatusConflict, "ENTITY_ERROR", "the build is not a processed build of this version")
		return
	}
	v.BuildID = b.ID
	w.WriteHeader(http.StatusNoContent)
}

func (a *AppStore) listSubmissions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data := []any{}
	for _, s := range a.submissions {
		if s.AppID == q.Get("filter[app]") && (q.Get("filter[state]") == "" || s.State == q.Get("filter[state]")) {
			data = append(data, one("reviewSubmissions", s.ID, map[string]any{"state": s.State, "platform": "IOS"}))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}

func (a *AppStore) createSubmission(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "reviewSubmissions")
	if !ok {
		return
	}
	appID := d.rel("app", "apps")
	for _, s := range a.submissions {
		if s.AppID == appID && s.State == "READY_FOR_REVIEW" {
			ascError(w, http.StatusConflict, "ENTITY_ERROR", "an open review submission already exists")
			return
		}
	}
	s := &ASCSubmission{ID: a.id("submission"), AppID: appID, State: "READY_FOR_REVIEW"}
	a.submissions[s.ID] = s
	writeJSON(w, http.StatusCreated, map[string]any{"data": one("reviewSubmissions", s.ID, map[string]any{"state": s.State})})
}

func (a *AppStore) createSubmissionItem(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "reviewSubmissionItems")
	if !ok {
		return
	}
	s := a.submissions[d.rel("reviewSubmission", "reviewSubmissions")]
	v := a.versions[d.rel("appStoreVersion", "appStoreVersions")]
	if s == nil || v == nil || s.State != "READY_FOR_REVIEW" || v.BuildID == "" {
		ascError(w, http.StatusConflict, "ENTITY_ERROR", "an open submission and a version with a build are required")
		return
	}
	if slices.Contains(s.Versions, v.ID) {
		ascError(w, http.StatusConflict, "ENTITY_ERROR.DUPLICATE", "the version is already in this submission")
		return
	}
	s.Versions = append(s.Versions, v.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"data": one("reviewSubmissionItems", a.id("item"), map[string]any{})})
}

func (a *AppStore) updateSubmission(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "reviewSubmissions")
	if !ok {
		return
	}
	s := a.submissions[r.PathValue("id")]
	var submitted bool
	_ = json.Unmarshal(d.Data.Attributes["submitted"], &submitted)
	if s == nil || !submitted || s.State != "READY_FOR_REVIEW" || len(s.Versions) == 0 {
		ascError(w, http.StatusConflict, "ENTITY_ERROR", "only an open submission with items can be submitted")
		return
	}
	s.State = "WAITING_FOR_REVIEW"
	for _, id := range s.Versions {
		a.versions[id].State = "WAITING_FOR_REVIEW"
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": one("reviewSubmissions", s.ID, map[string]any{"state": s.State})})
}

func phasedDoc(p *ASCPhased) map[string]any {
	return one("appStoreVersionPhasedReleases", p.ID, map[string]any{"phasedReleaseState": p.State, "currentDayNumber": 1, "startDate": "2026-12-26T00:00:00Z"})
}

func (a *AppStore) getPhased(w http.ResponseWriter, r *http.Request) {
	if p := a.phasedOf(r.PathValue("id")); p != nil {
		writeJSON(w, http.StatusOK, map[string]any{"data": phasedDoc(p)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": nil})
}

func (a *AppStore) createPhased(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "appStoreVersionPhasedReleases")
	if !ok {
		return
	}
	v := a.versions[d.rel("appStoreVersion", "appStoreVersions")]
	if st := d.str("phasedReleaseState"); v == nil || (st != "INACTIVE" && st != "ACTIVE") || a.phasedOf(v.ID) != nil {
		ascError(w, http.StatusConflict, "ENTITY_ERROR", "a version without a phased release and state INACTIVE or ACTIVE are required")
		return
	}
	p := &ASCPhased{ID: a.id("phased"), VersionID: v.ID, State: d.str("phasedReleaseState")}
	a.phased[p.ID] = p
	writeJSON(w, http.StatusCreated, map[string]any{"data": phasedDoc(p)})
}

func (a *AppStore) updatePhased(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "appStoreVersionPhasedReleases")
	if !ok {
		return
	}
	p := a.phased[r.PathValue("id")]
	st := d.str("phasedReleaseState")
	if p == nil || p.State == "COMPLETE" || (st != "ACTIVE" && st != "PAUSED" && st != "COMPLETE") {
		ascError(w, http.StatusConflict, "ENTITY_ERROR", "this phased release cannot move to "+st)
		return
	}
	p.State = st
	writeJSON(w, http.StatusOK, map[string]any{"data": phasedDoc(p)})
}
