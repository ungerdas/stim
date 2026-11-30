package upload

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/mediainfo"
	"github.com/ungerdas/stim/internal/sshtest"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/torrentfile"
)

const release = "Show.S01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE"

const nfoText = `Title......: Show
IMDb.......: https://www.imdb.com/title/tt0086143
TMDB.......: https://www.themoviedb.org/tv/331766`

func bstr(s string) string { return strconv.Itoa(len(s)) + ":" + s }

// original makes the .torrent another site gave: passkey in the announce
// URL and that site's source.
func original() (data []byte, hash string) {
	info := "d5:filesl" +
		"d6:lengthi100e4:pathl" + bstr("Show.S01E01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE.mkv") + "ee" +
		"d6:lengthi" + strconv.Itoa(len(nfoText)) + "e4:pathl" + bstr(release+".nfo") + "ee" +
		"e4:name" + bstr(release) + "12:piece lengthi16384e6:pieces20:ABCDEFGHIJKLMNOPQRST7:privatei1e6:source7:NorBitse"
	sum := sha1.Sum([]byte(info))
	return []byte("d8:announce" + bstr("https://norbits.example/announce?passkey=SECRET") + "4:info" + info + "e"), hex.EncodeToString(sum[:])
}

type fakeClient struct {
	mu       sync.Mutex
	torrents map[string]client.Torrent
}

func (f *fakeClient) Kind() client.Kind                       { return "qbittorrent" }
func (f *fakeClient) Capabilities() client.Capabilities       { return client.Capabilities{Labels: true} }
func (f *fakeClient) Version(context.Context) (string, error) { return "5.3.0", nil }
func (f *fakeClient) Torrents(context.Context) ([]client.Torrent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []client.Torrent
	for _, t := range f.torrents {
		out = append(out, t)
	}
	return out, nil
}
func (f *fakeClient) Pause(context.Context, []string) error        { return nil }
func (f *fakeClient) Resume(context.Context, []string) error       { return nil }
func (f *fakeClient) Remove(context.Context, []string, bool) error { return nil }
func (f *fakeClient) Torrent(_ context.Context, hash string) (client.Torrent, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	return t, ok, nil
}
func (f *fakeClient) AddStopped(context.Context, []byte, client.AddOptions) error { return nil }
func (f *fakeClient) Recheck(context.Context, string) error                       { return nil }
func (f *fakeClient) RemoveKeepData(context.Context, string) error                { return nil }

type fakeClients struct {
	c    *fakeClient
	inst store.Instance
}

func (f fakeClients) Lookup(id string) (client.Client, store.Instance, bool) {
	return f.c, f.inst, id == f.inst.ID
}

type seeded struct {
	data []byte
	opts client.AddOptions
}

type fakeTorrents struct {
	orig   []byte
	mu     sync.Mutex
	seeded []seeded
}

func (f *fakeTorrents) TorrentFile(context.Context, string, string) ([]byte, error) {
	return f.orig, nil
}
func (f *fakeTorrents) SeedExisting(_ context.Context, _ string, data []byte, opts client.AddOptions, progress func(float64)) (string, error) {
	f.mu.Lock()
	f.seeded = append(f.seeded, seeded{data, opts})
	f.mu.Unlock()
	progress(1)
	tf, _ := torrentfile.Parse(data)
	return tf.InfoHashes()[0], nil
}

type settings store.NBy

func (s settings) NBySettings() store.NBy { return store.NBy(s) }

type env struct {
	e        *Engine
	c        *fakeClient
	torrents *fakeTorrents
	hash     string
	dir      string
	got      map[string]string
	gotMu    *sync.Mutex
	refuse   *bool
}

func setup(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	rel := filepath.Join(dir, "qbit", release)
	if err := os.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(rel, "Show.S01E01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE.mkv"), make([]byte, 100), 0o644)
	_ = os.WriteFile(filepath.Join(rel, release+".nfo"), []byte(nfoText), 0o644)

	// A stand-in for mediainfo: it reads the URL it gets, so the whole way
	// over SFTP is used, and prints a report.
	script := filepath.Join(dir, "mediainfo")
	_ = os.WriteFile(script, []byte("#!/bin/sh\ncurl -sf -r 0-9 \"$1\" >/dev/null || exit 3\n"+
		"printf 'General\\nComplete name                            : %s\\nFormat                                   : Matroska\\n\\nVideo\\nWidth                                    : 1 920 pixels\\nHeight                                   : 1 080 pixels\\n' \"$1\"\n"), 0o755)
	old := mediainfo.Binary
	mediainfo.Binary = script
	t.Cleanup(func() { mediainfo.Binary = old })

	host, port, key := sshtest.Serve(t, nil)
	inst := store.Instance{ID: "qb", Name: "Qbit 1 - Seedhost", SSHHost: host, SSHPort: port, SSHUser: "u",
		SSHPassword: sshtest.Password, SSHHostKey: strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))}
	data, hash := original()
	c := &fakeClient{torrents: map[string]client.Torrent{hash: {Hash: hash, Name: release, SavePath: filepath.Join(dir, "qbit"),
		Progress: 1, Tracker: "norbits.net", Label: "tv"}}}

	got := map[string]string{}
	var gotMu sync.Mutex
	refuse := false
	mux := http.NewServeMux()
	mux.HandleFunc("/api/torrents/filter", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"attributes":{"name":"Show.S01.NORWEGiAN.720p.WEB.h264-OTHER"}}]}`)
	})
	var uploaded []byte
	mux.HandleFunc("/api/torrents/upload", func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseMultipartForm(1 << 20)
		gotMu.Lock()
		for k, v := range r.MultipartForm.Value {
			got[k] = v[0]
		}
		for k, v := range r.MultipartForm.File {
			f, _ := v[0].Open()
			b, _ := io.ReadAll(f)
			got["file:"+k] = v[0].Filename
			if k == "torrent" {
				uploaded = b
				got["torrent"] = string(b)
			}
		}
		gotMu.Unlock()
		if refuse {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"success":false,"message":"Validation Error.","data":{"name":["The name has already been taken."]}}`)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "data": "http://" + r.Host + "/torrent/download/1.rss"})
	})
	mux.HandleFunc("/torrent/download/1.rss", func(w http.ResponseWriter, r *http.Request) {
		// NBy's copy: its own announce URL with the passkey.
		tf, _ := torrentfile.Parse(uploaded)
		_, _ = w.Write(tf.WithTrackers([]string{"https://nordicbytes.example/announce/PASSKEY"}))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	ft := &fakeTorrents{orig: data}
	e := New(fakeClients{c, inst}, ft, settings{APIKey: "k", Anonymous: true, NorTitle: true}, srv.URL)
	return &env{e: e, c: c, torrents: ft, hash: hash, dir: dir, got: got, gotMu: &gotMu, refuse: &refuse}
}

func wait(t *testing.T, e *Engine, id string) Job {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		for _, j := range e.Jobs() {
			if j.ID == id && j.FinishedAt != 0 {
				return j
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the upload never finished")
	return Job{}
}

func TestPreview(t *testing.T) {
	v := setup(t)
	list, err := v.e.Previews(context.Background(), []Ref{{InstanceID: "qb", Hash: v.hash}})
	if err != nil {
		t.Fatal(err)
	}
	p := list[0]
	d := p.Description
	if p.Problem != "" || p.NFO != release+".nfo" || !strings.HasPrefix(p.Video, "Show.S01E01") || p.Client != "Qbit 1 - Seedhost" {
		t.Errorf("preview %+v", p)
	}
	if d.CategoryID != 2 || d.TypeID != 4 || d.ResolutionID != 3 || *d.Season != 1 || *d.Episode != 0 || d.TMDB != 331766 || d.IMDB != 86143 {
		t.Errorf("description %+v", d)
	}
	if p.Existing == nil || p.Existing.Same || len(p.Existing.Similar) != 1 {
		t.Errorf("existing %+v", p.Existing)
	}
}

func TestUpload(t *testing.T) {
	v := setup(t)
	job, err := v.e.Start(Request{Items: []RequestItem{{Ref: Ref{InstanceID: "qb", Hash: v.hash}}}})
	if err != nil {
		t.Fatal(err)
	}
	it := wait(t, v.e, job.ID).Items[0]
	if it.State != StateDone || it.NewHash == "" || it.Name != release {
		t.Fatalf("item %+v", it)
	}
	v.gotMu.Lock()
	defer v.gotMu.Unlock()
	for k, want := range map[string]string{
		"name": release, "category_id": "2", "type_id": "4", "resolution_id": "3", "tmdb": "331766", "imdb": "86143",
		"season_number": "1", "episode_number": "0", "anonymous": "1", "file:nfo": release + ".nfo",
	} {
		if v.got[k] != want {
			t.Errorf("%s = %q, want %q", k, v.got[k], want)
		}
	}
	if !strings.Contains(v.got["mediainfo"], "Complete name                            : Show.S01E01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE.mkv\n") {
		t.Errorf("mediainfo: %q", v.got["mediainfo"])
	}
	up := v.got["torrent"]
	if strings.Contains(up, "SECRET") || strings.Contains(up, "NorBits") || !strings.Contains(up, "6:source3:NBy") {
		t.Errorf("uploaded torrent: %s", up)
	}
	if len(v.torrents.seeded) != 1 {
		t.Fatalf("seeded %d", len(v.torrents.seeded))
	}
	s := v.torrents.seeded[0]
	if !strings.Contains(string(s.data), "PASSKEY") || s.opts.SavePath != filepath.Join(v.dir, "qbit") || s.opts.Label != "tv" {
		t.Errorf("seeded %s with %+v", s.data, s.opts)
	}
	// Every file is there in full: no need to hash them again.
	if !s.opts.SkipCheck {
		t.Error("the client was asked to check files known to be complete")
	}
}

func TestUploadRefused(t *testing.T) {
	v := setup(t)
	*v.refuse = true
	job, _ := v.e.Start(Request{Items: []RequestItem{{Ref: Ref{InstanceID: "qb", Hash: v.hash}}}})
	it := wait(t, v.e, job.ID).Items[0]
	if it.State != StateFailed || it.Code != CodeRefused || !strings.Contains(it.Error, "already been taken") {
		t.Errorf("item %+v", it)
	}
	if len(v.torrents.seeded) != 0 {
		t.Error("seeded a refused upload")
	}
}

func TestCorrections(t *testing.T) {
	v := setup(t)
	name, tmdb := "Show.Corrected.S01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE", 42
	job, _ := v.e.Start(Request{Items: []RequestItem{{Ref: Ref{InstanceID: "qb", Hash: v.hash},
		Changes: Changes{Name: &name, TMDB: &tmdb}}}})
	if it := wait(t, v.e, job.ID).Items[0]; it.State != StateDone {
		t.Fatalf("item %+v", it)
	}
	if v.got["name"] != name || v.got["tmdb"] != "42" {
		t.Errorf("name %q tmdb %q", v.got["name"], v.got["tmdb"])
	}
}

// A release without an NFO goes up without one, with the TMDB ID the
// person gives.
func TestNoNFO(t *testing.T) {
	v := setup(t)
	_ = os.Remove(filepath.Join(v.dir, "qbit", release, release+".nfo"))
	ref := Ref{InstanceID: "qb", Hash: v.hash}
	p, _ := v.e.Previews(context.Background(), []Ref{ref})
	if p[0].Problem != CodeNoTMDB || p[0].NFO != "" || p[0].Detail != "the release has no NFO" || p[0].Description.Name != release {
		t.Fatalf("preview %+v", p[0])
	}
	// Without an ID it stops before NBy.
	job, _ := v.e.Start(Request{Items: []RequestItem{{Ref: ref}}})
	if it := wait(t, v.e, job.ID).Items[0]; it.State != StateFailed || it.Code != CodeNoTMDB {
		t.Fatalf("without TMDB: %+v", it)
	}
	tmdb := 331766
	job, _ = v.e.Start(Request{Items: []RequestItem{{Ref: ref, Changes: Changes{TMDB: &tmdb}}}})
	if it := wait(t, v.e, job.ID).Items[0]; it.State != StateDone {
		t.Fatalf("item %+v", it)
	}
	v.gotMu.Lock()
	defer v.gotMu.Unlock()
	if _, sent := v.got["file:nfo"]; sent || v.got["tmdb"] != "331766" || v.got["imdb"] != "0" || v.got["name"] != release {
		t.Errorf("sent %v", v.got)
	}
	// A file of the torrent is missing: the client checks.
	if v.torrents.seeded[0].opts.SkipCheck {
		t.Error("skipped the check with a file missing")
	}
}

func TestProblems(t *testing.T) {
	v := setup(t)
	ctx := context.Background()
	ref := []Ref{{InstanceID: "qb", Hash: v.hash}}

	// Not fully downloaded.
	v.c.mu.Lock()
	tt := v.c.torrents[v.hash]
	tt.Progress = 0.5
	v.c.torrents[v.hash] = tt
	v.c.mu.Unlock()
	if p, _ := v.e.Previews(ctx, ref); p[0].Problem != CodeNotComplete || p[0].Source != release {
		t.Errorf("incomplete: %+v", p[0])
	}
	// Already from NBy.
	tt.Progress, tt.Tracker = 1, "nordicbytes.org"
	v.c.mu.Lock()
	v.c.torrents[v.hash] = tt
	v.c.mu.Unlock()
	if p, _ := v.e.Previews(ctx, ref); p[0].Problem != CodeFromNBy {
		t.Errorf("from NBy: %+v", p[0])
	}
	// No key.
	v.e.settings = settings{}
	if _, err := v.e.Previews(ctx, ref); codeOf(err) != CodeNotConfigured {
		t.Errorf("no key: %v", err)
	}
}

func TestOnServer(t *testing.T) {
	one := torrentfile.Layout{Name: "Rel", Multi: true, Files: []torrentfile.Entry{{Path: "Rel.mkv"}}}
	two := torrentfile.Layout{Name: "Rel", Multi: true, Files: []torrentfile.Entry{{Path: "Rel.mkv"}, {Path: "Rel.nfo"}}}
	single := torrentfile.Layout{Name: "Rel.mkv", Files: []torrentfile.Entry{{Path: ""}}}
	for _, c := range []struct {
		t    client.Torrent
		l    torrentfile.Layout
		rel  string
		want string
	}{
		{client.Torrent{SavePath: "/d"}, two, "Rel/Rel.nfo", "/d/Rel/Rel.nfo"},
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Rel"}, two, "Rel/Rel.nfo", "/d/Rel/Rel.nfo"},
		// A renamed top folder.
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Other"}, two, "Rel/Rel.nfo", "/d/Other/Rel.nfo"},
		// qBittorrent: one file in a folder, and the content path is the file.
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Rel/Rel.mkv"}, one, "Rel/Rel.mkv", "/d/Rel/Rel.mkv"},
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Other/Rel.mkv"}, one, "Rel/Rel.mkv", "/d/Other/Rel.mkv"},
		// The other clients: the folder.
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Rel"}, one, "Rel/Rel.mkv", "/d/Rel/Rel.mkv"},
		{client.Torrent{SavePath: "/d", ContentPath: "/d/Rel.mkv"}, single, "Rel.mkv", "/d/Rel.mkv"},
	} {
		if got := onServer(c.t, c.l, c.rel); got != c.want {
			t.Errorf("onServer(%+v, %s) = %s, want %s", c.t, c.rel, got, c.want)
		}
	}
}

// The hash check is only skipped when every file is there in full, in the
// folder the new torrent will use.
func TestSkipCheckOnlyWhenComplete(t *testing.T) {
	run := func(v *env) client.AddOptions {
		t.Helper()
		job, _ := v.e.Start(Request{Items: []RequestItem{{Ref: Ref{InstanceID: "qb", Hash: v.hash}}}})
		if it := wait(t, v.e, job.ID).Items[0]; it.State != StateDone {
			t.Fatalf("item %+v", it)
		}
		return v.torrents.seeded[len(v.torrents.seeded)-1].opts
	}
	// A file shorter than in the torrent.
	v := setup(t)
	_ = os.WriteFile(filepath.Join(v.dir, "qbit", release, release+".nfo"), []byte(nfoText[:10]+nfoText[20:]), 0o644)
	if run(v).SkipCheck {
		t.Error("skipped with a file of the wrong size")
	}
	// The client keeps the files in a renamed folder: the new torrent would
	// look under the torrent's own name.
	v = setup(t)
	_ = os.Rename(filepath.Join(v.dir, "qbit", release), filepath.Join(v.dir, "qbit", "Renamed"))
	v.c.mu.Lock()
	tt := v.c.torrents[v.hash]
	tt.ContentPath = filepath.Join(v.dir, "qbit", "Renamed")
	v.c.torrents[v.hash] = tt
	v.c.mu.Unlock()
	if run(v).SkipCheck {
		t.Error("skipped with the files in a renamed folder")
	}
}
