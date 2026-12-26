package storetest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"google.golang.org/api/androidpublisher/v3"
)

// startUpload begins a resumable upload, or takes a whole multipart one.
func (p *Play) startUpload(w http.ResponseWriter, r *http.Request) {
	e := p.openEdit(w, r.PathValue("pkg"), r.PathValue("edit"))
	if e == nil {
		return
	}
	switch r.URL.Query().Get("uploadType") {
	case "resumable":
		p.next++
		id := strconv.Itoa(p.next)
		p.sessions[id] = &playSession{pkg: e.pkg, edit: r.PathValue("edit")}
		w.Header().Set("Location", p.URL+"/upload-sessions/"+id)
		w.WriteHeader(http.StatusOK)
	case "multipart":
		data, err := mediaPart(r)
		if err != nil {
			playError(w, http.StatusBadRequest, "badRequest", err.Error())
			return
		}
		p.stats.UploadChunks++
		p.finishBundle(w, e, data)
	default:
		playError(w, http.StatusBadRequest, "badRequest", "Unsupported uploadType.")
	}
}

// uploadChunk takes one resumable chunk ("Content-Range: bytes a-b/*", or
// "/total" on the last one) and answers "resume incomplete" until the end.
func (p *Play) uploadChunk(w http.ResponseWriter, r *http.Request) {
	s := p.sessions[r.PathValue("id")]
	if s == nil {
		http.NotFound(w, r)
		return
	}
	e := p.openEdit(w, s.pkg, s.edit)
	if e == nil {
		return
	}
	spec, ok := strings.CutPrefix(r.Header.Get("Content-Range"), "bytes ")
	rng, total, ok2 := strings.Cut(spec, "/")
	if !ok || !ok2 {
		playError(w, http.StatusBadRequest, "badRequest", "Bad Content-Range.")
		return
	}
	body, _ := io.ReadAll(r.Body)
	if rng != "*" {
		start, _, _ := strings.Cut(rng, "-")
		if off, err := strconv.Atoi(start); err != nil || off != len(s.data) {
			playError(w, http.StatusBadRequest, "badRequest", "Chunk out of order.")
			return
		}
		s.data = append(s.data, body...)
		p.stats.UploadChunks++
	}
	if total == "*" || total != strconv.Itoa(len(s.data)) {
		w.Header().Set("X-Http-Status-Code-Override", "308")
		w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(s.data)-1))
		w.WriteHeader(http.StatusOK)
		return
	}
	delete(p.sessions, r.PathValue("id"))
	p.finishBundle(w, e, s.data)
}

func (p *Play) finishBundle(w http.ResponseWriter, e *playEdit, data []byte) {
	a := p.apps[e.pkg]
	code := a.nextCode
	a.nextCode++
	e.bundles[code] = data
	sum := sha256.Sum256(data)
	writeJSON(w, http.StatusOK, androidpublisher.Bundle{VersionCode: code, Sha256: hex.EncodeToString(sum[:])})
}

// mediaPart is the media (second) part of a multipart/related upload.
func mediaPart(r *http.Request) ([]byte, error) {
	_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil {
		return nil, err
	}
	mr := multipart.NewReader(r.Body, params["boundary"])
	if _, err := mr.NextPart(); err != nil {
		return nil, err
	}
	part, err := mr.NextPart()
	if err != nil {
		return nil, err
	}
	return io.ReadAll(part)
}
