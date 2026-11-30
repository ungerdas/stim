package upload

import (
	"context"
	"os"
	"path"
	"strings"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/remotefiles"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// The client and the SSH user don't always see the disk the same way: a
// client in Docker may keep its downloads in /data while SSH sees them in
// /home/user/data, and an SFTP login locked into the home folder sees
// /home/user/downloads as /downloads. Stim then looks for the torrent's
// files itself and remembers how the client's paths translate.

// pathMap turns a path as the client says it into the path over SSH.
type pathMap struct {
	client string // "/" or a folder without a trailing slash
	ssh    string
}

// apply translates p, when p lies under the client's folder.
func (m pathMap) apply(p string) (string, bool) {
	switch {
	case m.client == "/":
		return path.Join(m.ssh, p), true
	case p == m.client || strings.HasPrefix(p, m.client+"/"):
		return path.Join(m.ssh, strings.TrimPrefix(p, m.client)), true
	}
	return "", false
}

// derivePathMap works out the translation from one path seen both ways: what
// the two have in common at the end is the same folders.
func derivePathMap(clientPath, sshPath string) (pathMap, bool) {
	c := strings.Split(strings.Trim(path.Clean(clientPath), "/"), "/")
	s := strings.Split(strings.Trim(path.Clean(sshPath), "/"), "/")
	n := 0
	for n < len(c) && n < len(s) && c[len(c)-1-n] == s[len(s)-1-n] {
		n++
	}
	if n == 0 {
		return pathMap{}, false
	}
	return pathMap{
		client: "/" + strings.Join(c[:len(c)-n], "/"),
		ssh:    "/" + strings.Join(s[:len(s)-n], "/"),
	}, true
}

// sharedTail is how many folders at the end two paths have in common.
func sharedTail(a, b string) int {
	x := strings.Split(strings.Trim(a, "/"), "/")
	y := strings.Split(strings.Trim(b, "/"), "/")
	n := 0
	for n < len(x) && n < len(y) && x[len(x)-1-n] == y[len(y)-1-n] {
		n++
	}
	return n
}

// contentRoot is the torrent's top folder, or its file, as the client sees
// it.
func contentRoot(t client.Torrent, l torrentfile.Layout) string {
	if t.ContentPath == "" {
		return path.Join(t.SavePath, l.Name)
	}
	if !l.Multi {
		return t.ContentPath
	}
	root := t.ContentPath
	// qBittorrent gives the file itself as the content path when the
	// torrent holds just one file, even one in a folder.
	if len(l.Files) == 1 {
		only := "/" + l.Files[0].Path
		if strings.HasSuffix(root, only) {
			root = strings.TrimSuffix(root, only)
		}
	}
	return root
}

// underRoot is where a file of the torrent is, given where its top folder
// (or file) is.
func underRoot(root string, l torrentfile.Layout, rel string) string {
	if !l.Multi {
		return root
	}
	return path.Join(root, strings.TrimPrefix(rel, l.Name+"/"))
}

// onServer is where a file of the torrent is, as the client sees it.
func onServer(t client.Torrent, l torrentfile.Layout, rel string) string {
	return underRoot(contentRoot(t, l), l, rel)
}

// fileSystem is what locate needs of an SSH session.
type fileSystem interface {
	Stat(p string) (isDir bool, err error)
	Home() (string, error)
	// Dirs lists the folders (and links) in p by name.
	Dirs(p string) ([]string, error)
	FindNamed(ctx context.Context, dir, name string, maxDepth, limit int) ([]string, error)
}

// sessionFS adapts a remotefiles.Session.
type sessionFS struct{ s *remotefiles.Session }

func (f sessionFS) Stat(p string) (bool, error) {
	fi, err := f.s.Stat(p)
	if err != nil {
		return false, err
	}
	return fi.IsDir(), nil
}
func (f sessionFS) Home() (string, error) { return f.s.Home() }
func (f sessionFS) Dirs(p string) ([]string, error) {
	list, err := f.s.ReadDir(p)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, fi := range list {
		if fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			out = append(out, fi.Name())
		}
	}
	return out, nil
}
func (f sessionFS) FindNamed(ctx context.Context, dir, name string, maxDepth, limit int) ([]string, error) {
	return f.s.FindNamed(ctx, dir, name, maxDepth, limit)
}

// findDepth is how deep under the home folder Stim looks for a torrent the
// client's path doesn't lead to.
const findDepth = 6

// systemDirs are top folders of a Linux server that never hold downloads.
var systemDirs = map[string]bool{
	"bin": true, "boot": true, "dev": true, "etc": true, "lib": true, "lib32": true, "lib64": true,
	"libx32": true, "lost+found": true, "proc": true, "root": true, "run": true, "sbin": true,
	"snap": true, "sys": true, "tmp": true, "usr": true, "var": true,
}

// byTail tries the client's path with its first folders swapped for the
// top folders seen over SSH: the client's /nordicbox/x/Rel may be
// /files/x/Rel over SSH, or /home/user/nordicbox/x/Rel. The longest match
// wins.
func (e *Engine) byTail(fs fileSystem, root, home string, is func(string) bool) string {
	prefixes := []string{}
	seen := map[string]bool{}
	add := func(p string) {
		if !seen[p] {
			seen[p] = true
			prefixes = append(prefixes, p)
		}
	}
	if home != "/" {
		add(home)
	}
	add("/")
	for _, base := range []string{"/", home} {
		dirs, _ := fs.Dirs(base)
		for _, d := range dirs {
			if strings.HasPrefix(d, ".") || (base == "/" && systemDirs[d]) {
				continue
			}
			add(path.Join(base, d))
		}
	}
	parts := strings.Split(strings.Trim(path.Clean(root), "/"), "/")
	for k := len(parts); k >= 1; k-- {
		tail := strings.Join(parts[len(parts)-k:], "/")
		for _, p := range prefixes {
			if k == len(parts) && p == "/" {
				continue // the client's own path
			}
			if c := path.Join(p, tail); is(c) {
				return c
			}
		}
	}
	return ""
}

// locate finds the torrent's top folder (or file) over SSH, starting from
// where the client says it is. It returns "" when it is nowhere Stim looks.
func (e *Engine) locate(ctx context.Context, fs fileSystem, instanceID, root string, dir bool) string {
	is := func(p string) bool {
		isDir, err := fs.Stat(p)
		return err == nil && isDir == dir
	}
	if is(root) {
		return root
	}
	e.mu.Lock()
	m, known := e.paths[instanceID]
	e.mu.Unlock()
	if known {
		if p, ok := m.apply(root); ok && is(p) {
			return p
		}
	}
	home, _ := fs.Home()
	if home == "" {
		home = "/"
	}
	found := e.byTail(fs, root, home, is)
	// Then by name, the one with most folders in common with the client's
	// path: under home, or, when SSH starts at the top (a container or a
	// locked-in login), in the folders there. Never through a whole server.
	if found == "" {
		bases := []string{home}
		if home == "/" {
			bases = nil
			dirs, _ := fs.Dirs("/")
			for _, d := range dirs {
				if !systemDirs[d] && !strings.HasPrefix(d, ".") {
					bases = append(bases, "/"+d)
				}
			}
		}
		best := -1
		for _, b := range bases {
			hits, _ := fs.FindNamed(ctx, b, path.Base(root), findDepth, 50)
			for _, h := range hits {
				if n := sharedTail(root, h); n > best && is(h) {
					found, best = h, n
				}
			}
		}
	}
	if found == "" {
		return ""
	}
	if m, ok := derivePathMap(root, found); ok {
		e.mu.Lock()
		e.paths[instanceID] = m
		e.mu.Unlock()
	}
	return found
}
