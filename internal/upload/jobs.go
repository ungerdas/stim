package upload

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"

	"github.com/ungerdas/stim/internal/client"
)

// Sites uploads go to.
const (
	SiteNBy = "nby"
	SiteTL  = "tl"
)

// Item states, in order.
const (
	StateQueued    = "queued"
	StateReading   = "reading"   // NFO and .torrent
	StateMediaInfo = "mediainfo" // reading the video for MediaInfo
	StateUploading = "uploading"
	StateFetching  = "fetching" // the site's copy of the torrent (NBy)
	StateChecking  = "checking" // adding it to the client, which may check the files
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// How keeping at TorrentLeech goes, after its torrent is seeding.
const (
	FollowWaiting    = "waiting"    // the client announces again every minute
	FollowRegistered = "registered" // TorrentLeech has taken the torrent
	FollowGaveUp     = "gave-up"    // still not, after followFor
)

// Changes are what the person corrected for NBy before uploading; nil
// keeps what Stim works out.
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

// RequestItem is one torrent, the sites it goes to and the corrections.
type RequestItem struct {
	Ref
	Sites      []string `json:"sites,omitempty"` // SiteNBy, SiteTL; none means NBy
	Changes    Changes  `json:"changes"`
	TLCategory *int     `json:"tlCategory,omitempty"`
}

// Item is one torrent going to one site.
type Item struct {
	Ref
	Site     string  `json:"site"`
	Source   string  `json:"source"`
	Name     string  `json:"name"` // as on the site, once known
	Client   string  `json:"client"`
	State    string  `json:"state"`
	Progress float64 `json:"progress"` // of the check
	Code     string  `json:"code,omitempty"`
	Error    string  `json:"error,omitempty"`
	NewHash  string  `json:"newHash,omitempty"`
	Page     string  `json:"page,omitempty"` // the torrent on the site
	// Follow is how keeping at TorrentLeech goes, with what its trackers
	// said last in FollowDetail.
	Follow       string `json:"follow,omitempty"`
	FollowDetail string `json:"followDetail,omitempty"`

	changes    Changes
	tlCategory *int
}

// Job is a set of uploads.
type Job struct {
	ID         string `json:"id"`
	CreatedAt  int64  `json:"createdAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Cancelling bool   `json:"cancelling,omitempty"`
	Items      []Item `json:"items"`
}

// sitesOf is the sites of a request item, each once, in a fixed order.
func sitesOf(it RequestItem) []string {
	want := map[string]bool{}
	for _, s := range it.Sites {
		want[s] = true
	}
	if len(it.Sites) == 0 {
		want[SiteNBy] = true
	}
	var out []string
	for _, s := range []string{SiteNBy, SiteTL} {
		if want[s] {
			out = append(out, s)
		}
	}
	return out
}

// Start begins uploading in the background.
func (e *Engine) Start(req Request) (Job, error) {
	id := make([]byte, 6)
	_, _ = rand.Read(id)
	job := &Job{ID: hex.EncodeToString(id), CreatedAt: time.Now().UnixMilli()}
	nbyOn, tlOn := e.settings.NBySettings().APIKey != "", e.settings.TLSettings().Passkey != ""
	for _, it := range req.Items {
		source, name := it.Hash, ""
		if c, inst, ok := e.clients.Lookup(it.InstanceID); ok {
			name = inst.Name
			if tr, ok := c.(client.Transferer); ok {
				if t, found, err := tr.Torrent(context.Background(), it.Hash); err == nil && found {
					source = t.Name
				}
			}
		}
		for _, site := range sitesOf(it) {
			switch {
			case site == SiteNBy && !nbyOn:
				return Job{}, problem(CodeNotConfigured, "no NBy API key has been saved")
			case site == SiteTL && !tlOn:
				return Job{}, problem(CodeNotConfigured, "no TorrentLeech passkey has been saved")
			}
			job.Items = append(job.Items, Item{Ref: it.Ref, Site: site, Source: source, Client: name,
				State: StateQueued, changes: it.Changes, tlCategory: it.TLCategory})
		}
	}
	if len(job.Items) == 0 {
		return Job{}, errors.New("nothing to upload")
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

// Jobs lists the jobs, newest first.
func (e *Engine) Jobs() []Job {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Job, 0, len(e.jobs))
	for i := len(e.jobs) - 1; i >= 0; i-- {
		out = append(out, copyJob(e.jobs[i]))
	}
	return out
}

// Cancel stops a job after the upload in progress. What is already on a
// site is seeded all the same.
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

// item is a copy of a job's item.
func (e *Engine) item(job *Job, i int) Item {
	e.mu.Lock()
	defer e.mu.Unlock()
	return job.Items[i]
}

func (e *Engine) run(ctx context.Context, job *Job) {
	e.mu.Lock()
	n := len(job.Items)
	e.mu.Unlock()
	for start := 0; start < n; {
		ref := e.item(job, start).Ref
		end := start + 1
		for end < n && e.item(job, end).Ref == ref {
			end++
		}
		e.runTorrent(ctx, job, start, end)
		start = end
	}
	e.mu.Lock()
	job.FinishedAt = time.Now().UnixMilli()
	delete(e.cancels, job.ID)
	e.mu.Unlock()
}

// finish records how an item went.
func (e *Engine) finish(job *Job, i int, err error) {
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

// runTorrent reads a release once, items start to end, and uploads it to
// each of their sites in turn.
func (e *Engine) runTorrent(ctx context.Context, job *Job, start, end int) {
	all := func(f func(*Item)) {
		for i := start; i < end; i++ {
			e.update(job, i, f)
		}
	}
	failAll := func(err error) {
		for i := start; i < end; i++ {
			e.finish(job, i, err)
		}
	}
	if ctx.Err() != nil {
		failAll(context.Canceled)
		return
	}
	ref := e.item(job, start).Ref
	all(func(it *Item) { it.State = StateReading })
	g, err := e.gather(ctx, ref)
	if err != nil {
		failAll(err)
		return
	}
	defer g.close()
	all(func(it *Item) { it.State = StateMediaInfo })
	mi, err := e.mediaInfo(ctx, ref, g)
	if err != nil {
		failAll(err)
		return
	}
	all(func(it *Item) { it.State = StateQueued })
	for i := start; i < end; i++ {
		if ctx.Err() != nil {
			e.finish(job, i, context.Canceled)
			continue
		}
		var err error
		switch e.item(job, i).Site {
		case SiteNBy:
			err = e.toNBy(ctx, job, i, g, mi)
		case SiteTL:
			err = e.toTL(ctx, job, i, g, mi)
		}
		e.finish(job, i, err)
	}
}
