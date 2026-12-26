package storetest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

func (a *AppStore) createUpload(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "buildUploads")
	if !ok {
		return
	}
	appID := d.rel("app", "apps")
	if a.apps[appID] == "" || d.str("platform") != "IOS" || d.str("cfBundleShortVersionString") == "" || d.str("cfBundleVersion") == "" {
		ascError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR", "app, platform IOS, version and build number are required")
		return
	}
	id := a.id("upload")
	a.uploads[id] = &ascUpload{appID: appID, version: d.str("cfBundleShortVersionString"), number: d.str("cfBundleVersion"), state: "AWAITING_UPLOAD"}
	writeJSON(w, http.StatusCreated, map[string]any{"data": one("buildUploads", id, map[string]any{"state": map[string]any{"state": "AWAITING_UPLOAD"}})})
}

func (a *AppStore) createFile(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "buildUploadFiles")
	if !ok {
		return
	}
	uploadID := d.rel("buildUpload", "buildUploads")
	var size int64
	_ = json.Unmarshal(d.Data.Attributes["fileSize"], &size)
	if a.uploads[uploadID] == nil || d.str("assetType") != "ASSET" || d.str("uti") != "com.apple.ipa" || d.str("fileName") == "" || size <= 0 {
		ascError(w, http.StatusUnprocessableEntity, "ENTITY_ERROR", "buildUpload, assetType ASSET, uti com.apple.ipa, fileName and fileSize are required")
		return
	}
	id := a.id("file")
	a.files[id] = &ascFile{uploadID: uploadID, size: size, data: make([]byte, size), got: map[int64]bool{}}
	var ops []map[string]any
	for off := int64(0); off < size; off += a.PartSize {
		n := min(a.PartSize, size-off)
		ops = append(ops, map[string]any{
			"method": "PUT", "url": fmt.Sprintf("%s/upload-parts/%s/%d?X-Amz-Signature=presigned", a.URL, id, off),
			"offset": off, "length": n,
			"requestHeaders": []map[string]string{{"name": "Content-Type", "value": "application/octet-stream"}},
		})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"data": one("buildUploadFiles", id, map[string]any{"uploadOperations": ops})})
}

// putPart takes one presigned part. It needs no API token, like Apple's storage.
func (a *AppStore) putPart(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.Header.Get("Authorization") != "" {
		a.partAuth = true
	}
	f := a.files[r.PathValue("file")]
	off, err := strconv.ParseInt(r.PathValue("offset"), 10, 64)
	if f == nil || err != nil || r.URL.Query().Get("X-Amz-Signature") != "presigned" || off < 0 || off >= f.size {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	body, _ := io.ReadAll(io.LimitReader(r.Body, a.PartSize+1))
	if int64(len(body)) != min(a.PartSize, f.size-off) {
		http.Error(w, "wrong part length", http.StatusBadRequest)
		return
	}
	copy(f.data[off:], body)
	f.got[off] = true
	w.WriteHeader(http.StatusOK)
}

func (a *AppStore) commitFile(w http.ResponseWriter, r *http.Request) {
	d, ok := readDoc(w, r, "buildUploadFiles")
	if !ok {
		return
	}
	f := a.files[r.PathValue("id")]
	if f == nil || d.Data.ID != r.PathValue("id") {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such build upload file")
		return
	}
	var attrs struct {
		Uploaded            bool `json:"uploaded"`
		SourceFileChecksums struct {
			File struct{ Hash, Algorithm string } `json:"file"`
		} `json:"sourceFileChecksums"`
	}
	raw, _ := json.Marshal(d.Data.Attributes)
	_ = json.Unmarshal(raw, &attrs)
	sum := sha256.Sum256(f.data)
	if !attrs.Uploaded || int64(len(f.got))*a.PartSize < f.size ||
		attrs.SourceFileChecksums.File.Algorithm != "SHA_256" || attrs.SourceFileChecksums.File.Hash != hex.EncodeToString(sum[:]) {
		ascError(w, http.StatusConflict, "ENTITY_ERROR.CHECKSUM", "the parts or the SHA-256 checksum do not match")
		return
	}
	u := a.uploads[f.uploadID]
	u.state = "PROCESSING"
	if a.uploadFailure != "" {
		u.errCode, a.uploadFailure = a.uploadFailure, ""
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": one("buildUploadFiles", r.PathValue("id"), map[string]any{"uploaded": true})})
}

// getUpload reports PROCESSING on the first poll, then the outcome.
func (a *AppStore) getUpload(w http.ResponseWriter, r *http.Request) {
	u := a.uploads[r.PathValue("id")]
	if u == nil {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such build upload")
		return
	}
	if u.state == "PROCESSING" {
		if u.polls++; u.polls > 1 {
			if u.errCode != "" {
				u.state = "FAILED"
			} else {
				u.state, u.buildID = "COMPLETE", a.id("build")
				a.builds[u.buildID] = &ASCBuild{ID: u.buildID, AppID: u.appID, Version: u.version, Number: u.number, ProcessingState: "PROCESSING"}
			}
		}
	}
	state := map[string]any{"state": u.state}
	if u.state == "FAILED" {
		state["errors"] = []map[string]string{{"code": u.errCode, "description": "The build was refused."}}
	}
	doc := one("buildUploads", r.PathValue("id"), map[string]any{"state": state})
	var build any
	if u.buildID != "" {
		build = map[string]string{"type": "builds", "id": u.buildID}
	}
	doc["relationships"] = map[string]any{"build": map[string]any{"data": build}}
	writeJSON(w, http.StatusOK, map[string]any{"data": doc})
}

func buildDoc(b *ASCBuild) map[string]any {
	return one("builds", b.ID, map[string]any{"version": b.Number, "processingState": b.ProcessingState})
}

// getBuild finishes processing on the first read after the upload completed.
func (a *AppStore) getBuild(w http.ResponseWriter, r *http.Request) {
	b := a.builds[r.PathValue("id")]
	if b == nil {
		ascError(w, http.StatusNotFound, "NOT_FOUND", "no such build")
		return
	}
	if b.ProcessingState == "PROCESSING" {
		b.ProcessingState = a.buildOutcome
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": buildDoc(b)})
}

func (a *AppStore) listBuilds(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data := []any{}
	for _, b := range a.builds {
		if b.AppID == q.Get("filter[app]") && b.Number == q.Get("filter[version]") && b.Version == q.Get("filter[preReleaseVersion.version]") {
			data = append(data, buildDoc(b))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": data})
}
