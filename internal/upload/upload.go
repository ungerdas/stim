// Package upload puts torrents Stim's clients already seed on NBy: it
// reads the release's NFO and makes a MediaInfo report over SSH, uploads a
// copy of the .torrent made for NBy, and seeds NBy's copy in the same
// client from the same files.
package upload

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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
	"github.com/ungerdas/stim/internal/torrentfile"
	"github.com/ungerdas/stim/internal/transfer"
)

// Why an item can't be uploaded, for the web UI to explain.
const (
	CodeNotConfigured = "not-configured" // no API key
	CodeAuth          = "auth"           // NBy refused the key
	CodeCannotAdd     = "cannot-add"     // the client can't take torrents from Stim
	CodeNotComplete   = "not-complete"   // not fully downloaded
	CodeFromNBy       = "from-nby"       // already an NBy torrent
	CodeNoSSH         = "no-ssh"         // SSH to the client's server not set up and tested
	CodeNoVideo       = "no-video"
	CodeNotFound      = "not-found" // the files aren't where the client says, over SSH
	CodeNoTMDB        = "no-tmdb"   // NBy requires it for films and TV
	CodeMediaInfo     = "mediainfo"
	CodeTooBig        = "too-big"              // NBy takes .torrent files up to 1 MiB
	CodeRefused       = "refused"              // NBy turned the upload down
	CodeNotSeeding    = "uploaded-not-seeding" // on NBy, but not seeding here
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
	case errors.Is(err, nby.ErrAuth):
		return CodeAuth
	}
	var fe *nby.FieldError
	if errors.As(err, &fe) {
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

// Settings hands out the NBy settings.
type Settings interface {
	NBySettings() store.NBy
}

// Engine runs uploads, one item at a time per job.
type Engine struct {
	clients  Clients
	torrents Torrents
	settings Settings
	base     string // NBy's address; nby.BaseURL outside tests

	mu      sync.Mutex
	jobs    []*Job
	cancels map[string]context.CancelFunc
	paths   map[string]pathMap // per client, when it sees the disk differently from SSH
}

// New makes an engine.
func New(c Clients, t Torrents, s Settings, base string) *Engine {
	return &Engine{clients: c, torrents: t, settings: s, base: base,
		cancels: map[string]context.CancelFunc{}, paths: map[string]pathMap{}}
}

func (e *Engine) nby() (*nby.Client, error) {
	set := e.settings.NBySettings()
	if set.APIKey == "" {
		return nil, problem(CodeNotConfigured, "no NBy API key has been saved")
	}
	return nby.New(e.base, set.APIKey), nil
}

// Check tries an API key against the site uploads go to, and returns the
// site's name.
func (e *Engine) Check(ctx context.Context, key string) (string, error) {
	if key == "" {
		return "", problem(CodeNotConfigured, "no NBy API key")
	}
	return nby.New(e.base, key).Check(ctx)
}

// Ref is one torrent in one client.
type Ref struct {
	InstanceID string `json:"instanceId"`
	Hash       string `json:"hash"`
}

// gathered is what Stim knows about a torrent before uploading it.
type gathered struct {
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

// complete reports whether every file of the torrent is there over SSH
// with its full size, where the new torrent will look for it. The torrent
// it was made from has checked them, so the client need not hash them
// again.
func (g *gathered) complete() bool {
	// The new torrent goes in the client's save folder under its own name;
	// files that lie elsewhere (a renamed folder) are left to the check.
	if contentRoot(g.t, g.layout) != path.Join(g.t.SavePath, g.layout.Name) {
		return false
	}
	for i, rel := range g.layout.RelPaths() {
		fi, err := g.sess.Stat(underRoot(g.sshRoot, g.layout, rel))
		if err != nil || !fi.Mode().IsRegular() || fi.Size() != g.layout.Files[i].Length {
			return false
		}
	}
	return true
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

// gather checks that a torrent can go to NBy and reads its .torrent, NFO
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
	g := &gathered{inst: inst, t: t}
	if t.Progress < 1 {
		return nil, problem(CodeNotComplete, "the torrent is %.1f %% downloaded", t.Progress*100)
	}
	if strings.Contains(strings.ToLower(t.Tracker), "nordicbytes") {
		return nil, problem(CodeFromNBy, "the torrent is already from NBy")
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

// Preview is what Stim found out about a torrent, for showing before the
// upload. Problem is set when it can't be uploaded.
type Preview struct {
	Ref
	Source      string          `json:"source"` // the torrent's name in the client
	Client      string          `json:"client"`
	Description nby.Description `json:"description"`
	NFO         string          `json:"nfo,omitempty"`   // file name
	Video       string          `json:"video,omitempty"` // file the MediaInfo comes from
	Existing    *nby.Existing   `json:"existing,omitempty"`
	Problem     string          `json:"problem,omitempty"`
	Detail      string          `json:"detail,omitempty"`
}

// Previews looks at each torrent. It reads no video: the resolution comes
// from the name until the upload reads MediaInfo.
func (e *Engine) Previews(ctx context.Context, refs []Ref) ([]Preview, error) {
	api, err := e.nby()
	if err != nil {
		return nil, err
	}
	norTitle := e.settings.NBySettings().NorTitle
	out := make([]Preview, len(refs))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, r := range refs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			p := Preview{Ref: r}
			if c, inst, ok := e.clients.Lookup(r.InstanceID); ok {
				p.Client = inst.Name
				if tr, ok := c.(client.Transferer); ok {
					if t, found, err := tr.Torrent(ctx, r.Hash); err == nil && found {
						p.Source = t.Name
					}
				}
			}
			g, err := e.gather(ctx, r)
			if err != nil {
				p.Problem, p.Detail = codeOf(err), err.Error()
				if p.Source != "" {
					p.Description = nby.Describe(p.Source, "", 0, 0, false, norTitle)
				}
				out[i] = p
				return
			}
			defer g.close()
			p.Source = g.t.Name
			p.NFO = g.nfoName()
			p.Video = path.Base(g.videoRel)
			p.Description = nby.Describe(g.t.Name, string(g.nfo), 0, 0, false, norTitle)
			if p.Description.TMDB == 0 {
				p.Problem, p.Detail = CodeNoTMDB, g.noTMDB()
			}
			ex, err := api.Find(ctx, p.Description.Name)
			switch {
			case err == nil:
				p.Existing = &ex
			case errors.Is(err, nby.ErrAuth):
				// The upload would be refused too.
				p.Problem, p.Detail = CodeAuth, err.Error()
			}
			out[i] = p
		}()
	}
	wg.Wait()
	return out, nil
}

// Item states, in order.
const (
	StateQueued    = "queued"
	StateReading   = "reading"   // NFO and .torrent
	StateMediaInfo = "mediainfo" // reading the video for MediaInfo
	StateUploading = "uploading"
	StateFetching  = "fetching" // NBy's copy of the torrent
	StateChecking  = "checking" // the client checks the files
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// Changes are what the person corrected before uploading; nil keeps what
// Stim works out.
type Changes struct {
	Name         *string `json:"name,omitempty"`
	CategoryID   *int    `json:"categoryId,omitempty"`
	TypeID       *int    `json:"typeId,omitempty"`
	ResolutionID *int    `json:"resolutionId,omitempty"`
	Season       *int    `json:"season,omitempty"`
	Episode      *int    `json:"episode,omitempty"`
	TMDB         *int    `json:"tmdb,omitempty"`
	IMDB         *int    `json:"imdb,omitempty"`
}

// Request is what to upload.
type Request struct {
	Items []RequestItem `json:"items"`
}

// RequestItem is one torrent and its corrections.
type RequestItem struct {
	Ref
	Changes Changes `json:"changes"`
}

// Item is one torrent in a job.
type Item struct {
	Ref
	Source   string  `json:"source"`
	Name     string  `json:"name"` // as on NBy, once known
	Client   string  `json:"client"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"` // of the check
	Code     string  `json:"code,omitempty"`
	Error    string  `json:"error,omitempty"`
	NewHash  string  `json:"newHash,omitempty"`
	changes  Changes
}

// Job is a set of uploads.
type Job struct {
	ID         string `json:"id"`
	CreatedAt  int64  `json:"createdAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Cancelling bool   `json:"cancelling,omitempty"`
	Items      []Item `json:"items"`
}

// Start begins uploading in the background.
func (e *Engine) Start(req Request) (Job, error) {
	if len(req.Items) == 0 {
		return Job{}, errors.New("nothing to upload")
	}
	if _, err := e.nby(); err != nil {
		return Job{}, err
	}
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	job := &Job{ID: hex.EncodeToString(id), CreatedAt: time.Now().UnixMilli()}
	for _, it := range req.Items {
		name := ""
		if c, inst, ok := e.clients.Lookup(it.InstanceID); ok {
			name = inst.Name
			if tr, ok := c.(client.Transferer); ok {
				if t, found, err := tr.Torrent(context.Background(), it.Hash); err == nil && found {
					job.Items = append(job.Items, Item{Ref: it.Ref, Source: t.Name, Client: name, State: StateQueued, changes: it.Changes})
					continue
				}
			}
		}
		job.Items = append(job.Items, Item{Ref: it.Ref, Source: it.Hash, Client: name, State: StateQueued, changes: it.Changes})
	}
	ctx, cancel := context.WithCancel(context.Background())
	e.mu.Lock()
	e.jobs = append(e.jobs, job)
	e.cancels[job.ID] = cancel
	snapshot := copyJob(job)
	e.mu.Unlock()
	go e.run(ctx, job)
	return snapshot, nil
}

func copyJob(j *Job) Job {
	c := *j
	c.Items = append([]Item(nil), j.Items...)
	return c
}

// Jobs lists the jobs, newest last.
func (e *Engine) Jobs() []Job {
	e.mu.Lock()
	defer e.mu.Unlock()
	// Newest first, as moves.
	out := make([]Job, 0, len(e.jobs))
	for i := len(e.jobs) - 1; i >= 0; i-- {
		out = append(out, copyJob(e.jobs[i]))
	}
	return out
}

// Cancel stops a job after the item in progress. An item already sent to
// NBy is seeded all the same.
func (e *Engine) Cancel(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, j := range e.jobs {
		if j.ID == id && j.FinishedAt == 0 {
			j.Cancelling = true
			if c := e.cancels[id]; c != nil {
				c()
			}
			return true
		}
	}
	return false
}

// Dismiss forgets a finished job.
func (e *Engine) Dismiss(id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for i, j := range e.jobs {
		if j.ID == id && j.FinishedAt != 0 {
			e.jobs = append(e.jobs[:i], e.jobs[i+1:]...)
			return true
		}
	}
	return false
}

func (e *Engine) update(job *Job, i int, f func(*Item)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	f(&job.Items[i])
}

func (e *Engine) run(ctx context.Context, job *Job) {
	for i := range job.Items {
		if ctx.Err() != nil {
			e.update(job, i, func(it *Item) { it.State = StateCancelled })
			continue
		}
		err := e.one(ctx, job, i)
		e.update(job, i, func(it *Item) {
			switch {
			case err == nil:
				it.State, it.Progress = StateDone, 1
			case errors.Is(err, context.Canceled):
				it.State = StateCancelled
			default:
				it.State, it.Error, it.Code = StateFailed, err.Error(), codeOf(err)
			}
		})
	}
	e.mu.Lock()
	job.FinishedAt = time.Now().UnixMilli()
	delete(e.cancels, job.ID)
	e.mu.Unlock()
}

func (e *Engine) one(ctx context.Context, job *Job, i int) error {
	set := e.settings.NBySettings()
	api, err := e.nby()
	if err != nil {
		return err
	}
	e.mu.Lock()
	it := job.Items[i]
	e.mu.Unlock()
	state := func(s string) { e.update(job, i, func(it *Item) { it.State = s }) }

	state(StateReading)
	g, err := e.gather(ctx, it.Ref)
	if err != nil {
		return err
	}
	defer g.close()

	state(StateMediaInfo)
	f, size, err := g.sess.OpenAt(g.video)
	if err != nil {
		return problem(CodeMediaInfo, "opening %s: %v", g.video, err)
	}
	report, err := mediainfo.Report(ctx, f, size, path.Base(g.video))
	f.Close()
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return problem(CodeMediaInfo, "%v", err)
	}
	w, h, interlaced := mediainfo.Video(report)
	d := nby.Describe(g.t.Name, string(g.nfo), w, h, interlaced, set.NorTitle)
	apply(&d, it.changes)
	e.update(job, i, func(it *Item) { it.Name = d.Name })
	if d.TMDB == 0 && (d.CategoryID == nby.CategoryMovie || d.CategoryID == nby.CategoryTV) {
		return problem(CodeNoTMDB, "no TMDB ID: %s", g.noTMDB())
	}

	torrent, err := g.tf.ForSite("NBy", "Stim", time.Now())
	if err != nil {
		return err
	}
	if len(torrent) > maxTorrent {
		return problem(CodeTooBig, "the .torrent file is %d KiB; NBy takes up to 1 MiB", len(torrent)>>10)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// From here on the release is on NBy: seed it even if the job is
	// cancelled meanwhile.
	state(StateUploading)
	link, err := api.Upload(ctx, nby.Upload{
		Description: d,
		Anonymous:   set.Anonymous,
		MediaInfo:   report,
		Torrent:     torrent,
		TorrentName: d.Name + ".torrent",
		NFO:         g.nfo,
		NFOName:     g.nfoName(),
	})
	if err != nil {
		return err
	}
	steady := context.WithoutCancel(ctx)

	state(StateFetching)
	data, err := api.Download(steady, link)
	if err != nil {
		return problem(CodeNotSeeding, "uploaded, but %v", err)
	}
	state(StateChecking)
	hash, err := e.torrents.SeedExisting(steady, it.InstanceID, data,
		client.AddOptions{SavePath: g.t.SavePath, Label: g.t.Label, SkipCheck: g.complete()},
		func(p float64) { e.update(job, i, func(it *Item) { it.Progress = p }) })
	if hash != "" {
		e.update(job, i, func(it *Item) { it.NewHash = hash })
	}
	if err != nil {
		if errors.Is(err, transfer.ErrNotComplete) {
			return problem(CodeNotSeeding, "uploaded, but %s found the files incomplete; the torrent is stopped", g.inst.Name)
		}
		return problem(CodeNotSeeding, "uploaded, but %s: %v", g.inst.Name, err)
	}
	return nil
}

// apply puts the person's corrections over what Stim worked out.
func apply(d *nby.Description, c Changes) {
	if c.Name != nil && strings.TrimSpace(*c.Name) != "" {
		d.Name = strings.TrimSpace(*c.Name)
	}
	if c.CategoryID != nil {
		d.CategoryID = *c.CategoryID
	}
	if c.TypeID != nil {
		d.TypeID = *c.TypeID
	}
	if c.ResolutionID != nil {
		d.ResolutionID = *c.ResolutionID
	}
	if c.Season != nil {
		d.Season = c.Season
	}
	if c.Episode != nil {
		d.Episode = c.Episode
	}
	if c.TMDB != nil {
		d.TMDB = *c.TMDB
	}
	if c.IMDB != nil {
		d.IMDB = *c.IMDB
	}
	if d.CategoryID != nby.CategoryTV {
		d.Season, d.Episode = nil, nil
	}
}
