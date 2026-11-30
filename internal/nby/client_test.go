package nby

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const key = "secret-key"

func fakeNBy(t *testing.T, got map[string]string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer "+key {
			w.WriteHeader(http.StatusUnauthorized)
			return false
		}
		return true
	}
	mux.HandleFunc("/api/site", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			_, _ = io.WriteString(w, `{"success":true,"data":{"name":"NBy"},"message":"Site retrieved."}`)
		}
	})
	mux.HandleFunc("/api/torrents/filter", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		got["filter"] = r.URL.Query().Get("name")
		_, _ = io.WriteString(w, `{"data":[
			{"attributes":{"name":"Show.S01E02.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE"}},
			{"attributes":{"name":"Show.S01E02.NORWEGiAN.1080p.TV2.WEB-DL.H.265-NORViNE"}},
			{"attributes":{"name":"Show.S01E02.NORWEGiAN.720p.WEB.h264-OTHER"}}]}`)
	})
	mux.HandleFunc("/api/torrents/upload", func(w http.ResponseWriter, r *http.Request) {
		if !auth(w, r) {
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		for k, v := range r.MultipartForm.Value {
			got[k] = v[0]
		}
		for k, v := range r.MultipartForm.File {
			f, _ := v[0].Open()
			b, _ := io.ReadAll(f)
			got["file:"+k] = v[0].Filename + "=" + string(b)
		}
		if got["name"] == "Taken" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"message":"Validation Error.","data":{"name":["The name has already been taken."]}}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": "http://" + r.Host + "/torrent/download/7.rsskey", "message": "Torrent uploaded successfully."})
	})
	mux.HandleFunc("/torrent/download/7.rsskey", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			_, _ = io.WriteString(w, "d8:announce5:x/abc4:infod4:name1:aee")
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestClient(t *testing.T) {
	got := map[string]string{}
	srv := fakeNBy(t, got)
	ctx := context.Background()
	c := New(srv.URL, key)

	if name, err := c.Check(ctx); err != nil || name != "NBy" {
		t.Fatalf("check: %q %v", name, err)
	}
	if _, err := New(srv.URL, "wrong").Check(ctx); !errors.Is(err, ErrAuth) {
		t.Errorf("wrong key: %v", err)
	}

	ex, err := c.Find(ctx, "Show.S01E02.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE")
	if err != nil {
		t.Fatal(err)
	}
	if got["filter"] != "Show.S01E02" || !ex.Same || len(ex.Similar) != 1 || !strings.HasSuffix(ex.Similar[0], "-OTHER") {
		t.Errorf("find: searched %q, got %+v", got["filter"], ex)
	}

	season, episode := 1, 2
	u := Upload{
		Description: Description{Name: "Show.S01E02.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE", CategoryID: CategoryTV, TypeID: TypeWEBDL,
			ResolutionID: 3, Season: &season, Episode: &episode, IMDB: 86143, TMDB: 331766},
		Anonymous: true, MediaInfo: "General\nComplete name : x.mkv",
		Torrent: []byte("d4:infod4:name1:aee"), TorrentName: "x.torrent", NFO: []byte("nfo text"), NFOName: "x.nfo",
	}
	link, err := c.Upload(ctx, u)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{
		"category_id": "2", "type_id": "4", "resolution_id": "3", "imdb": "86143", "tmdb": "331766", "tvdb": "0",
		"anonymous": "1", "season_number": "1", "episode_number": "2", "file:torrent": "x.torrent=d4:infod4:name1:aee",
		"file:nfo": "x.nfo=nfo text", "mediainfo": "General\nComplete name : x.mkv",
	} {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	data, err := c.Download(ctx, link)
	if err != nil || !strings.Contains(string(data), "4:info") {
		t.Errorf("download: %q %v", data, err)
	}

	// A film sends no season or episode.
	delete(got, "season_number")
	u.CategoryID, u.Season, u.Episode = CategoryMovie, nil, nil
	if _, err := c.Upload(ctx, u); err != nil || got["season_number"] != "" {
		t.Errorf("film: %v, season %q", err, got["season_number"])
	}

	u.Name = "Taken"
	_, err = c.Upload(ctx, u)
	var fe *FieldError
	if !errors.As(err, &fe) || !strings.Contains(err.Error(), "already been taken") {
		t.Errorf("refusal: %v", err)
	}
}
