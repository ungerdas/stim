// Package upload puts torrents Stim's clients already seed on other sites
// (NBy, TorrentLeech): it reads the release's NFO and makes a MediaInfo
// report over SSH, uploads a copy of the .torrent made for each site, and
// seeds that site's torrent in the same client from the same files.
package upload

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/mediainfo"
	"github.com/ungerdas/stim/internal/nby"
	"github.com/ungerdas/stim/internal/remotefiles"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/tl"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// Why an item can't be uploaded, for the web UI to explain.
const (
	CodeNotConfigured = "not-configured" // no key for the site
	CodeAuth          = "auth"           // the site refused the key
	CodeBlocked       = "blocked"        // Cloudflare in front of the site said no
	CodeCannotAdd     = "cannot-add"     // the client can't take torrents from Stim
	CodeNotComplete   = "not-complete"   // not fully downloaded
	CodeFromNBy       = "from-nby"       // already an NBy torrent
	CodeFromTL        = "from-tl"        // already a TorrentLeech torrent
	CodeNoSSH         = "no-ssh"         // SSH to the client's server not set up and tested
	CodeNoVideo       = "no-video"
	CodeNotFound      = "not-found"     // the files aren't where the client says, over SSH
	CodeMissingFiles  = "missing-files" // a file of the torrent isn't there in full
	CodeElsewhere     = "elsewhere"     // not under the torrent's own name in the save folder
	CodeNoTMDB        = "no-tmdb"       // NBy requires it for films and TV
	CodeMediaInfo     = "mediainfo"
	CodeTooBig        = "too-big"              // NBy takes .torrent files up to 1 MiB
	CodeRefused       = "refused"              // the site turned the upload down
	CodeNotSeeding    = "uploaded-not-seeding" // on the site, but not seeding here
	CodeFailed        = "failed"
)

// maxTorrent is NBy's limit for a .torrent file (upload rule 1.7).
const maxTorrent = 1 << 20

// Problem is an error with a code.
type Problem struct {
	Code string
	Err  error
}

func (p *Problem) Error() string { return p.Err.Error() }
func (p *Problem) Unwrap() error { return p.Err }

func problem(code, format string, args ...any) error {
	return &Problem{Code: code, Err: fmt.Errorf(format, args...)}
}

func codeOf(err error) string {
	var p *Problem
	switch {
	case errors.As(err, &p):
		return p.Code
	case errors.Is(err, nby.ErrAuth), errors.Is(err, tl.ErrAuth):
		return CodeAuth
	case errors.Is(err, tl.ErrBlocked):
		return CodeBlocked
	}
	var fe *nby.FieldError
	var refused *tl.Refused
	if errors.As(err, &fe) || errors.As(err, &refused) {
		return CodeRefused
	}
	return CodeFailed
}

// Clients finds a client and its settings.
type Clients interface {
	Lookup(id string) (client.Client, store.Instance, bool)
}

// Torrents is what uploading borrows from moving.
type Torrents interface {
	TorrentFile(ctx context.Context, instanceID, hash string) ([]byte, error)
	SeedExisting(ctx context.Context, instanceID string, data []byte, opts client.AddOptions, progress func(float64)) (string, error)
}

// Settings hands out the sites' settings.
type Settings interface {
	NBySettings() store.NBy
	TLSettings() store.TL
}

// Sites are where uploads go: the real sites, outside tests.
type Sites struct {
	NBy string
	TL  string
}

// Engine runs uploads, one torrent at a time per job.
type Engine struct {
	clients  Clients
	torrents Torrents
	settings Settings
	sites    Sites

	mu      sync.Mutex
	jobs    []*Job
	cancels map[string]context.CancelFunc
	paths   map[string]pathMap // per client, when it sees the disk differently from SSH
	reports map[string]report  // MediaInfo made lately, by torrent and file

	// How Stim keeps at TorrentLeech until it has registered a new torrent.
	followEvery, followFor time.Duration
}

// New makes an engine.
func New(c Clients, t Torrents, s Settings, sites Sites) *Engine {
	return &Engine{clients: c, torrents: t, settings: s, sites: sites,
		cancels: map[string]context.CancelFunc{}, paths: map[string]pathMap{}, reports: map[string]report{},
		followEvery: followEvery, followFor: followFor}
}

func (e *Engine) nby() (*nby.Client, error) {
	set := e.settings.NBySettings()
	if set.APIKey == "" {
		return nil, problem(CodeNotConfigured, "no NBy API key has been saved")
	}
	return nby.New(e.sites.NBy, set.APIKey), nil
}

// Check tries an NBy API key, and returns the site's name.
func (e *Engine) Check(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", problem(CodeNotConfigured, "no NBy API key")
	}
	return nby.New(e.sites.NBy, key).Check(ctx)
}

// Ref is one torrent in one client.
type Ref struct {
	InstanceID string `json:"instanceId"`
	Hash       string `json:"hash"`
}

// gathered is what Stim knows about a torrent before uploading it.
type gathered struct {
	ref      Ref
	inst     store.Instance
	t        client.Torrent
	tf       *torrentfile.File
	layout   torrentfile.Layout
	sess     *remotefiles.Session
	sshRoot  string // the top folder (or file) over SSH
	nfoPath  string
	nfo      []byte
	videoRel string
	video    string // full path on the server
}

func (g *gathered) close() {
	if g.sess != nil {
		g.sess.Close()
	}
}

// verify checks that every file of the torrent is there over SSH with its
// full size, where the site's torrent will look for it: in the client's save
// folder, under the torrent's own name. The torrent it was made from has
// checked them, so the client can then take them as they are instead of
// hashing them again.
func (g *gathered) verify() error {
	root, want := path.Clean(contentRoot(g.t, g.layout)), path.Clean(path.Join(g.t.SavePath, g.layout.Name))
	if root != want {
		return problem(CodeElsewhere, "the files are in %s, not in %s where a new torrent looks for them", root, want)
	}
	rels := g.layout.RelPaths()
	errs := make([]error, len(rels))
	// Each look is a round trip to the server: several at once.
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i, rel := range rels {
		size := g.layout.Files[i].Length
		if size == 0 {
			continue // holds no data; some clients don't make it
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p := underRoot(g.sshRoot, g.layout, rel)
			fi, err := g.sess.Stat(p)
			switch {
			case err != nil:
				errs[i] = problem(CodeMissingFiles, "%s is missing", path.Base(p))
			case !fi.Mode().IsRegular() || fi.Size() != size:
				errs[i] = problem(CodeMissingFiles, "%s is %d bytes, not %d", path.Base(p), fi.Size(), size)
			}
		}()
	}
	wg.Wait()
	var first error
	more := 0
	for _, err := range errs {
		switch {
		case err == nil:
		case first == nil:
			first = err
		default:
			more++
		}
	}
	if more > 0 {
		var p *Problem
		errors.As(first, &p)
		return problem(p.Code, "%v (and %d more)", p.Err, more)
	}
	return first
}

// nfoName is the NFO's file name, or "" when the release has none.
func (g *gathered) nfoName() string {
	if g.nfoPath == "" {
		return ""
	}
	return path.Base(g.nfoPath)
}

// noTMDB says why there is no TMDB ID to go by.
func (g *gathered) noTMDB() string {
	if g.nfo == nil {
		return "the release has no NFO"
	}
	return "the NFO has no TMDB link"
}

// gather checks that a torrent can be uploaded and reads its .torrent, NFO
// and which file the MediaInfo report is made from. The caller closes it.
func (e *Engine) gather(ctx context.Context, r Ref) (*gathered, error) {
	c, inst, ok := e.clients.Lookup(r.InstanceID)
	if !ok {
		return nil, fmt.Errorf("unknown client %s", r.InstanceID)
	}
	tr, ok := c.(client.Transferer)
	if !ok {
		return nil, problem(CodeCannotAdd, "%s can't take torrents from Stim", inst.Name)
	}
	t, found, err := tr.Torrent(ctx, r.Hash)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("%s no longer has this torrent", inst.Name)
	}
	g := &gathered{ref: r, inst: inst, t: t}
	if t.Progress < 1 {
		return nil, problem(CodeNotComplete, "the torrent is %.1f %% downloaded", t.Progress*100)
	}
	cfg := inst.SSHConfig()
	if !cfg.Configured() || cfg.HostKey == "" {
		return nil, problem(CodeNoSSH, "SSH to %s's server is not set up and tested", inst.Name)
	}

	data, err := e.torrents.TorrentFile(ctx, r.InstanceID, r.Hash)
	if err != nil {
		return nil, err
	}
	if g.tf, err = torrentfile.Parse(data); err != nil {
		return nil, err
	}
	if g.layout, err = g.tf.Layout(); err != nil {
		return nil, err
	}
	if g.sess, err = remotefiles.Open(ctx, cfg, true); err != nil {
		return nil, problem(CodeNoSSH, "SSH to %s's server: %v", inst.Name, err)
	}
	ok = false
	defer func() {
		if !ok {
			g.close()
		}
	}()

	// Where the files are over SSH: where the client says, or where Stim
	// finds them when the client sees the disk another way.
	root := contentRoot(t, g.layout)
	sshRoot := e.locate(ctx, sessionFS{g.sess}, r.InstanceID, root, g.layout.Multi)
	g.sshRoot = sshRoot
	if sshRoot == "" {
		return nil, problem(CodeNotFound, "the files are not at %s over SSH, nor anywhere Stim looked", root)
	}
	rels := g.layout.RelPaths()
	full := func(rel string) string { return underRoot(sshRoot, g.layout, rel) }

	// The NFO: the one named after the release first, as devine does. A
	// release without one goes up without, and the person gives the TMDB ID.
	var nfos []string
	for _, rel := range rels {
		if strings.EqualFold(path.Ext(rel), ".nfo") {
			nfos = append(nfos, rel)
		}
	}
	sort.SliceStable(nfos, func(a, b int) bool {
		return path.Base(nfos[a]) == g.layout.Name+".nfo" && path.Base(nfos[b]) != g.layout.Name+".nfo"
	})
	var candidates []string
	for _, rel := range nfos {
		candidates = append(candidates, full(rel))
	}
	if !g.layout.Multi {
		// A single file: its NFO may lie beside it.
		stem := strings.TrimSuffix(full(rels[0]), path.Ext(rels[0]))
		candidates = append(candidates, stem+".nfo")
	}
	for _, p := range candidates {
		if b, err := readSmall(g.sess, p, 1<<20); err == nil {
			g.nfoPath, g.nfo = p, b
			break
		}
	}

	// The first video that is there: a file left out of the download isn't.
	vids := videos(rels, g.layout.Name)
	if len(vids) == 0 {
		return nil, problem(CodeNoVideo, "the release has no video file")
	}
	for _, v := range vids {
		if isDir, err := (sessionFS{g.sess}).Stat(full(v)); err == nil && !isDir {
			g.videoRel = v
			break
		}
	}
	if g.videoRel == "" {
		return nil, problem(CodeNotFound, "none of the video files are at %s over SSH", path.Dir(full(vids[0])))
	}
	g.video = full(g.videoRel)
	if err := g.verify(); err != nil {
		return nil, err
	}
	ok = true
	return g, nil
}

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".m4v": true, ".avi": true, ".ts": true, ".m2ts": true}
var resToken = regexp.MustCompile(`\.(\d{3,4}[pi])\.`)

// videos lists the files MediaInfo can be made from, best first, as devine
// picks: sorted, those with the same resolution as the release before the
// rest, since a season pack may hold an episode that only came in a lower
// one. Samples don't count.
func videos(rels []string, name string) []string {
	var all []string
	for _, rel := range rels {
		if videoExt[strings.ToLower(path.Ext(rel))] && !strings.Contains(strings.ToLower(rel), "sample") {
			all = append(all, rel)
		}
	}
	sort.Strings(all)
	m := resToken.FindStringSubmatch(name + ".")
	if m == nil {
		return all
	}
	var same, other []string
	for _, v := range all {
		if strings.Contains(path.Base(v), "."+m[1]+".") {
			same = append(same, v)
		} else {
			other = append(other, v)
		}
	}
	return append(same, other...)
}

// mainVideo is the first of videos, or "".
func mainVideo(rels []string, name string) string {
	if v := videos(rels, name); len(v) > 0 {
		return v[0]
	}
	return ""
}

func readSmall(s *remotefiles.Session, p string, limit int64) ([]byte, error) {
	f, err := s.OpenRead(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s is too big for an NFO", p)
	}
	return b, nil
}

// isNBy tells whether a torrent's tracker is NBy's.
func isNBy(tracker string) bool { return strings.Contains(strings.ToLower(tracker), "nordicbytes") }

// report is a MediaInfo report and when it was made.
type report struct {
	text string
	at   time.Time
}

// reportFor is how long a MediaInfo report made for the preview is used
// for the upload.
const reportFor = 30 * time.Minute

// mediaInfo makes the MediaInfo report of the release's video, or hands out
// the one made for the preview a moment ago.
func (e *Engine) mediaInfo(ctx context.Context, r Ref, g *gathered) (string, error) {
	key := r.InstanceID + "|" + r.Hash + "|" + g.video
	e.mu.Lock()
	c, ok := e.reports[key]
	e.mu.Unlock()
	if ok && time.Since(c.at) < reportFor {
		return c.text, nil
	}
	f, size, err := g.sess.OpenAt(g.video)
	if err != nil {
		return "", problem(CodeMediaInfo, "opening %s: %v", g.video, err)
	}
	text, err := mediainfo.Report(ctx, f, size, path.Base(g.video))
	f.Close()
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return "", ctx.Err()
		}
		if ctx.Err() != nil {
			return "", problem(CodeMediaInfo, "reading %s took too long", path.Base(g.video))
		}
		return "", problem(CodeMediaInfo, "%v", err)
	}
	e.mu.Lock()
	for k, v := range e.reports {
		if time.Since(v.at) >= reportFor {
			delete(e.reports, k)
		}
	}
	e.reports[key] = report{text: text, at: time.Now()}
	e.mu.Unlock()
	return text, nil
}
