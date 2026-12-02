package tl

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDescribe(t *testing.T) {
	const nfo = "IMDb: https://www.imdb.com/title/tt7907916/"
	for _, c := range []struct {
		name                 string
		tv, episode, english bool
		width, height        int
		want                 int
	}{
		{"Wisting.S04E01.NORWEGiAN.1080p.WEB-DL.H.264-NORViNE", true, true, false, 1920, 1080, TVForeign},
		{"Kystvakten.S03.NORWEGiAN.720p.WEB-DL.H.264-STIM", true, false, false, 1280, 720, TVForeign},
		{"Who.Stole.Billions.S01E02.NORDiC.1080p.AMZN.WEB-DL.H.264-NORViNE", true, true, true, 1920, 1080, TVEpisodesHD},
		{"Show.S01E02.576p.WEB-DL", true, true, true, 1024, 576, TVEpisodes},
		{"Show.S01.NORDiC.1080p.WEB-DL", true, false, true, 1920, 1080, TVBoxsets},
		{"Paa.Tynn.Is.2024.NORWEGiAN.1080p.WEB-DL.H.264-STIM", false, false, false, 1920, 800, MovieForeign},
		{"Film.2024.NORDiC.2160p.WEB-DL.H.265", false, false, true, 3840, 1600, Movie4K},
		{"Film.2024.NORDiC.1080p.AMZN.WEB-DL.H.264", false, false, true, 1920, 800, MovieWEB},
		{"Film.2024.1080p.BluRay.REMUX.AVC", false, false, true, 1920, 1080, MovieBluray},
		{"Film.2024.1080p.BluRay.x264", false, false, true, 1920, 1080, MovieBlurayRip},
		{"Film.2024.COMPLETE.BLURAY", false, false, true, 1920, 1080, MovieBluray},
		{"Film.1999.PAL.DVD", false, false, true, 720, 576, MovieDVD},
		{"Film.1999.DVDRip.x264", false, false, true, 720, 576, MovieDVDRip},
	} {
		d := Describe(c.name, nfo, c.tv, c.episode, c.english, c.width, c.height)
		if d.Category != c.want {
			t.Errorf("%s: category %d, want %d", c.name, d.Category, c.want)
		}
		if wantIMDB := map[bool]string{true: "", false: "tt7907916"}[c.tv]; d.IMDB != wantIMDB {
			t.Errorf("%s: imdb %q", c.name, d.IMDB)
		}
		if !Known(d.Category) {
			t.Errorf("%s: unknown category %d", c.name, d.Category)
		}
	}
}

func TestUpload(t *testing.T) {
	const key = "0123456789abcdef0123456789abcdef"
	var got map[string]string
	answer := func(w http.ResponseWriter) { _, _ = io.WriteString(w, "123456") }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/torrents/upload/apiupload" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
		}
		got = map[string]string{}
		for k, v := range r.MultipartForm.Value {
			got[k] = v[0]
		}
		for k, fh := range r.MultipartForm.File {
			f, _ := fh[0].Open()
			b, _ := io.ReadAll(f)
			got["file:"+k] = fh[0].Filename + "=" + string(b)
		}
		answer(w)
	}))
	defer srv.Close()
	c := New(srv.URL, key)
	u := Upload{Category: MovieForeign, IMDB: "tt7907916", Torrent: []byte("d4:infodee"), TorrentName: "Film.torrent", NFO: []byte("nfo"), NFOName: "Film.nfo"}

	id, err := c.Upload(context.Background(), u)
	if err != nil || id != "123456" {
		t.Fatalf("id %q, %v", id, err)
	}
	want := map[string]string{"announcekey": key, "category": "36", "nonscene": "on", "imdb": "tt7907916",
		"file:torrent": "Film.torrent=d4:infodee", "file:nfo": "Film.nfo=nfo"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}
	// No IMDb, no NFO: neither is sent.
	if _, err := c.Upload(context.Background(), Upload{Category: TVForeign, Torrent: []byte("d4:infodee"), TorrentName: "S.torrent"}); err != nil {
		t.Fatal(err)
	}
	if _, ok := got["imdb"]; ok {
		t.Error("imdb sent")
	}
	if _, ok := got["file:nfo"]; ok {
		t.Error("nfo sent")
	}

	// The site's refusals.
	answer = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, "Invalid announce key")
	}
	if _, err := c.Upload(context.Background(), u); !errors.Is(err, ErrAuth) {
		t.Errorf("invalid key: %v", err)
	}
	answer = func(w http.ResponseWriter) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = io.WriteString(w, "<html><title>Just a moment...</title>cf-chl</html>")
	}
	if _, err := c.Upload(context.Background(), u); !errors.Is(err, ErrBlocked) {
		t.Errorf("cloudflare: %v", err)
	}
	answer = func(w http.ResponseWriter) { _, _ = io.WriteString(w, "Torrent already exists, announce "+key) }
	_, err = c.Upload(context.Background(), u)
	var refused *Refused
	if !errors.As(err, &refused) || strings.Contains(err.Error(), key) || !strings.Contains(refused.Message, "already exists") {
		t.Errorf("refused: %v", err)
	}
}

func TestTrackers(t *testing.T) {
	tr := Trackers("KEY")
	if len(tr) != 2 || tr[0] != "https://tracker.tleechreload.org/a/KEY/announce" || !IsTracker(tr[1]) || IsTracker("https://nordicbytes.org/announce/x") {
		t.Errorf("%v", tr)
	}
}
