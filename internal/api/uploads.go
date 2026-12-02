package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/ungerdas/stim/internal/nby"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/upload"
)

// nbyView is the NBy settings without the key.
func nbyView(cfg store.NBy) map[string]any {
	return map[string]any{"hasApiKey": cfg.APIKey != "", "anonymous": cfg.Anonymous, "norTitle": cfg.NorTitle}
}

// nbyInput changes the settings; an empty apiKey keeps the saved one, and
// clearKey removes it.
type nbyInput struct {
	APIKey    string `json:"apiKey"`
	ClearKey  bool   `json:"clearKey"`
	Anonymous *bool  `json:"anonymous"`
	NorTitle  *bool  `json:"norTitle"`
}

func (in nbyInput) merge(cfg store.NBy) store.NBy {
	if k := strings.TrimSpace(in.APIKey); k != "" {
		cfg.APIKey = k
	}
	if in.ClearKey {
		cfg.APIKey = ""
	}
	if in.Anonymous != nil {
		cfg.Anonymous = *in.Anonymous
	}
	if in.NorTitle != nil {
		cfg.NorTitle = *in.NorTitle
	}
	return cfg
}

func (s *Server) nbySettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, nbyView(s.store.NBySettings()))
}

func (s *Server) saveNBySettings(w http.ResponseWriter, r *http.Request) {
	var in nbyInput
	if !readJSON(w, r, &in) {
		return
	}
	cfg := in.merge(s.store.NBySettings())
	if err := s.store.SetNBySettings(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, nbyView(cfg))
}

// testNBy tries a key: the one typed in, or the saved one.
func (s *Server) testNBy(w http.ResponseWriter, r *http.Request) {
	var in nbyInput
	if !readJSON(w, r, &in) {
		return
	}
	cfg := in.merge(s.store.NBySettings())
	if cfg.APIKey == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "code": upload.CodeNotConfigured, "error": "no API key"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	name, err := s.uploads.Check(ctx, cfg.APIKey)
	if err != nil {
		code := upload.CodeFailed
		if errors.Is(err, nby.ErrAuth) {
			code = upload.CodeAuth
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "code": code, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "site": name})
}

// tlView is the TorrentLeech settings without the passkey.
func tlView(cfg store.TL) map[string]any {
	return map[string]any{"hasPasskey": cfg.Passkey != ""}
}

func (s *Server) tlSettings(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, tlView(s.store.TLSettings()))
}

// saveTLSettings: an empty passkey keeps the saved one, clearKey removes it.
func (s *Server) saveTLSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Passkey  string `json:"passkey"`
		ClearKey bool   `json:"clearKey"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	cfg := s.store.TLSettings()
	if k := strings.TrimSpace(in.Passkey); k != "" {
		cfg.Passkey = k
	}
	if in.ClearKey {
		cfg.Passkey = ""
	}
	if err := s.store.SetTLSettings(cfg); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tlView(cfg))
}

func (s *Server) previewUpload(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []upload.Ref `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 200 {
		writeError(w, http.StatusBadRequest, "pick between 1 and 200 torrents")
		return
	}
	// MediaInfo of a big film far away takes a while.
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Minute)
	defer cancel()
	list, err := s.uploads.Previews(ctx, in.Items)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Server) listUploads(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.uploads.Jobs())
}

func (s *Server) startUpload(w http.ResponseWriter, r *http.Request) {
	var in upload.Request
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) == 0 || len(in.Items) > 200 {
		writeError(w, http.StatusBadRequest, "pick between 1 and 200 torrents")
		return
	}
	job, err := s.uploads.Start(in)
	if err != nil {
		writeUploadError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) cancelUpload(w http.ResponseWriter, r *http.Request) {
	if !s.uploads.Cancel(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "no running upload with that id")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) dismissUpload(w http.ResponseWriter, r *http.Request) {
	if !s.uploads.Dismiss(r.PathValue("id")) {
		writeError(w, http.StatusNotFound, "no finished upload with that id")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeUploadError(w http.ResponseWriter, err error) {
	var p *upload.Problem
	if errors.As(err, &p) && p.Code == upload.CodeNotConfigured {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "code": p.Code})
		return
	}
	writeError(w, http.StatusBadGateway, err.Error())
}
