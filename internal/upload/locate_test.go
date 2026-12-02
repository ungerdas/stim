package upload

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeFS is a server's files as SSH sees them: path → is a folder.
type fakeFS struct {
	home  string
	paths map[string]bool
	finds int
}

func (f *fakeFS) Stat(p string) (bool, error) {
	isDir, ok := f.paths[p]
	if !ok {
		return false, errors.New("file does not exist")
	}
	return isDir, nil
}

func (f *fakeFS) Home() (string, error) { return f.home, nil }

func (f *fakeFS) Dirs(dir string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for p := range f.paths {
		for d := p; d != "/" && d != "."; d = filepath.Dir(d) {
			if filepath.Dir(d) == dir && !seen[d] && (d != p || f.paths[p]) {
				seen[d] = true
				out = append(out, filepath.Base(d))
			}
		}
	}
	return out, nil
}

func (f *fakeFS) FindNamed(_ context.Context, dir, name string, _, _ int) ([]string, error) {
	f.finds++
	var out []string
	for p := range f.paths {
		if strings.HasPrefix(p, dir+"/") && filepath.Base(p) == name {
			out = append(out, p)
		}
	}
	return out, nil
}

func TestLocate(t *testing.T) {
	ctx := context.Background()

	// Where the client says.
	e := New(nil, nil, nil, Sites{})
	fs := &fakeFS{home: "/home/tone", paths: map[string]bool{"/home/tone/dl/Rel": true}}
	if got := e.locate(ctx, fs, "a", "/home/tone/dl/Rel", true); got != "/home/tone/dl/Rel" {
		t.Errorf("as said: %q", got)
	}

	// A client in Docker: /data for it is /home/tone/data over SSH. The next
	// torrent is found through what was learnt.
	fs = &fakeFS{home: "/home/tone", paths: map[string]bool{
		"/home/tone/data/torrents/tv/Rel":   true,
		"/home/tone/data/torrents/film/Two": true,
	}}
	if got := e.locate(ctx, fs, "docker", "/data/torrents/tv/Rel", true); got != "/home/tone/data/torrents/tv/Rel" {
		t.Errorf("docker: %q", got)
	}
	if m := e.paths["docker"]; m != (pathMap{client: "/", ssh: "/home/tone"}) {
		t.Errorf("docker map: %+v", m)
	}
	if got := e.locate(ctx, fs, "docker", "/data/torrents/film/Two", true); got != "/home/tone/data/torrents/film/Two" {
		t.Errorf("docker, second: %q", got)
	}

	// An SFTP login locked into the home folder.
	fs = &fakeFS{home: "/", paths: map[string]bool{"/downloads/Rel.mkv": false}}
	if got := e.locate(ctx, fs, "chroot", "/home/tone/downloads/Rel.mkv", false); got != "/downloads/Rel.mkv" {
		t.Errorf("chroot: %q", got)
	}
	if m := e.paths["chroot"]; m != (pathMap{client: "/home/tone", ssh: "/"}) {
		t.Errorf("chroot map: %+v", m)
	}

	// Elsewhere under home: found by name, the copy most like the client's
	// path chosen. A file of the same name is not the folder.
	fs = &fakeFS{home: "/home/tone", paths: map[string]bool{
		"/home/tone/files/complete/Rel": true,
		"/home/tone/old/Rel":            true,
		"/home/tone/junk/complete/Rel":  false,
	}}
	if got := e.locate(ctx, fs, "find", "/data/complete/Rel", true); got != "/home/tone/files/complete/Rel" {
		t.Errorf("find: %q", got)
	}

	// Nordicbox: qBittorrent's /nordicbox is /files over SFTP, whether SFTP
	// starts at the top or in a home folder elsewhere.
	for _, home := range []string{"/", "/home/tone"} {
		e := New(nil, nil, nil, Sites{})
		fs = &fakeFS{home: home, paths: map[string]bool{
			"/files/devineupload/Over.S01":  true,
			"/files/devineupload/Other.S02": true,
			"/home/tone/.cache/x":           true,
			"/proc/devineupload/Over.S01":   true, // never looked in
		}}
		if got := e.locate(ctx, fs, "nb", "/nordicbox/devineupload/Over.S01", true); got != "/files/devineupload/Over.S01" {
			t.Errorf("nordicbox (home %s): %q", home, got)
		}
		if m := e.paths["nb"]; m != (pathMap{client: "/nordicbox", ssh: "/files"}) {
			t.Errorf("nordicbox map: %+v", m)
		}
		if got := e.locate(ctx, fs, "nb", "/nordicbox/devineupload/Other.S02", true); got != "/files/devineupload/Other.S02" || fs.finds != 0 {
			t.Errorf("nordicbox, second: %q, %d searches", got, fs.finds)
		}
	}

	// SFTP starts at the top, and the folders are deeper than the client's:
	// searched for in the top folders, not in system ones.
	fs = &fakeFS{home: "/", paths: map[string]bool{
		"/files/torrents/complete/Rel": true,
		"/usr/complete/Rel":            true,
	}}
	if got := e.locate(ctx, fs, "deep", "/downloads/complete/Rel", true); got != "/files/torrents/complete/Rel" {
		t.Errorf("deep: %q", got)
	}

	// Nowhere.
	fs = &fakeFS{home: "/home/tone", paths: map[string]bool{}}
	if got := e.locate(ctx, fs, "none", "/data/Rel", true); got != "" {
		t.Errorf("nowhere: %q", got)
	}
	// Never a search from the top of a whole server, nor in its system
	// folders.
	fs = &fakeFS{home: "/", paths: map[string]bool{"/usr/x": true, "/var/x": true}}
	if e.locate(ctx, fs, "none", "/data/Rel", true); fs.finds != 0 {
		t.Errorf("searched %d times", fs.finds)
	}
}

func TestPathMap(t *testing.T) {
	for _, c := range []struct {
		client, ssh string
		want        pathMap
		ok          bool
	}{
		{"/data/tv/Rel", "/home/tone/data/tv/Rel", pathMap{"/", "/home/tone"}, true},
		{"/home/tone/downloads/Rel", "/downloads/Rel", pathMap{"/home/tone", "/"}, true},
		{"/downloads/Rel", "/home/tone/files/Rel", pathMap{"/downloads", "/home/tone/files"}, true},
		{"/a/Rel", "/b/Other", pathMap{}, false},
	} {
		got, ok := derivePathMap(c.client, c.ssh)
		if got != c.want || ok != c.ok {
			t.Errorf("derivePathMap(%s, %s) = %+v %v", c.client, c.ssh, got, ok)
		}
	}
	m := pathMap{"/downloads", "/home/tone/files"}
	if p, ok := m.apply("/downloads/X/y.mkv"); !ok || p != "/home/tone/files/X/y.mkv" {
		t.Errorf("apply: %s %v", p, ok)
	}
	if _, ok := m.apply("/downloadsX/y"); ok {
		t.Error("applied to a folder with a longer name")
	}
	if p, _ := (pathMap{"/home/tone", "/"}).apply("/home/tone/dl/X"); p != "/dl/X" {
		t.Errorf("apply to /: %s", p)
	}
}

// The client sees the files under another path than SSH does; the upload
// finds them all the same, and NBy's torrent is added where the client
// sees them.
func TestUploadElsewhere(t *testing.T) {
	v := setup(t)
	v.c.mu.Lock()
	tt := v.c.torrents[v.hash]
	tt.SavePath = "/container" + filepath.Join(v.dir, "qbit")
	v.c.torrents[v.hash] = tt
	v.c.mu.Unlock()

	ref := Ref{InstanceID: "qb", Hash: v.hash}
	p, _ := v.e.Previews(context.Background(), []Ref{ref})
	if p[0].Problem != "" || p[0].NFO != release+".nfo" {
		t.Fatalf("preview %+v", p[0])
	}
	job, _ := v.e.Start(Request{Items: []RequestItem{{Ref: ref}}})
	if it := wait(t, v.e, job.ID).Items[0]; it.State != StateDone {
		t.Fatalf("item %+v", it)
	}
	if s := v.torrents.seeded[0]; s.opts.SavePath != tt.SavePath {
		t.Errorf("seeded at %s", s.opts.SavePath)
	}

	// Gone altogether: said plainly, with the path.
	_ = os.RemoveAll(filepath.Join(v.dir, "qbit", release))
	p, _ = v.e.Previews(context.Background(), []Ref{ref})
	if p[0].Problem != CodeNotFound || !strings.Contains(p[0].Detail, tt.SavePath) {
		t.Errorf("gone: %+v", p[0])
	}
}

func TestVideos(t *testing.T) {
	name := "Show.S01.NORWEGiAN.1080p.WEB.h264-MiXED"
	rels := []string{
		name + "/Show.S01E02.NORWEGiAN.1080p.WEB.h264-A.mkv",
		name + "/Show.S01E01.NORWEGiAN.720p.WEB.h264-B.mkv",
		name + "/Sample/show.s01e02.sample.mkv",
		name + "/Show.S01E03.NORWEGiAN.1080p.WEB.h264-A.mkv",
		name + "/Show.S01.nfo",
	}
	got := videos(rels, name)
	want := []string{rels[0], rels[3], rels[1]}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("videos = %q", got)
	}
}
