package upload

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/mediainfo"
	"github.com/ungerdas/stim/internal/nby"
	"github.com/ungerdas/stim/internal/tl"
	"github.com/ungerdas/stim/internal/torrentfile"
	"github.com/ungerdas/stim/internal/transfer"
)

// siteNames are how the sites are named in messages.
var siteNames = map[string]string{SiteNBy: "NBy", SiteTL: "TorrentLeech"}

// seed adds a site's torrent to the client the release is in, on the same
// files, and starts it; without hashing them when they are all there.
func (e *Engine) seed(ctx context.Context, job *Job, i int, g *gathered, data []byte, site string) error {
	name := siteNames[site]
	e.update(job, i, func(it *Item) { it.State = StateChecking })
	hash, err := e.torrents.SeedExisting(ctx, g.ref.InstanceID, data,
		// gather has seen every file there in full.
		client.AddOptions{SavePath: g.t.SavePath, Label: g.t.Label, SkipCheck: true},
		func(p float64) { e.update(job, i, func(it *Item) { it.Progress = p }) })
	if hash != "" {
		e.update(job, i, func(it *Item) { it.NewHash = hash })
	}
	if err != nil {
		if errors.Is(err, transfer.ErrNotComplete) {
			return problem(CodeNotSeeding, "uploaded to %s, but %s found the files incomplete; the torrent is stopped", name, g.inst.Name)
		}
		return problem(CodeNotSeeding, "uploaded to %s, but %s: %v", name, g.inst.Name, err)
	}
	if site == SiteTL {
		go e.followTL(job, i, g.ref.InstanceID, hash)
	}
	return nil
}

// toNBy uploads a release to NBy, fetches NBy's copy of the torrent and
// seeds it.
func (e *Engine) toNBy(ctx context.Context, job *Job, i int, g *gathered, mi string) error {
	set := e.settings.NBySettings()
	api, err := e.nby()
	if err != nil {
		return err
	}
	if isNBy(g.t.Tracker) {
		return problem(CodeFromNBy, "the torrent is already from NBy")
	}
	it := e.item(job, i)
	w, h, interlaced := mediainfo.Video(mi)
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
	e.update(job, i, func(it *Item) { it.State = StateUploading })
	link, err := api.Upload(ctx, nby.Upload{
		Description: d,
		Anonymous:   set.Anonymous,
		MediaInfo:   mi,
		Torrent:     torrent,
		TorrentName: d.Name + ".torrent",
		NFO:         g.nfo,
		NFOName:     g.nfoName(),
	})
	if err != nil {
		return err
	}
	e.update(job, i, func(it *Item) { it.Page = nby.Page(e.sites.NBy, link) })
	steady := context.WithoutCancel(ctx)

	e.update(job, i, func(it *Item) { it.State = StateFetching })
	data, err := api.Download(steady, link)
	if err != nil {
		return problem(CodeNotSeeding, "uploaded to NBy, but %v", err)
	}
	return e.seed(steady, job, i, g, data, SiteNBy)
}

// toTL uploads a release to TorrentLeech, as devine does, and seeds the
// torrent it sent: TorrentLeech doesn't change it.
func (e *Engine) toTL(ctx context.Context, job *Job, i int, g *gathered, mi string) error {
	set := e.settings.TLSettings()
	if set.Passkey == "" {
		return problem(CodeNotConfigured, "no TorrentLeech passkey has been saved")
	}
	if tl.IsTracker(g.t.Tracker) {
		return problem(CodeFromTL, "the torrent is already from TorrentLeech")
	}
	it := e.item(job, i)
	w, h, interlaced := mediainfo.Video(mi)
	d := tlDescription(g, mi, nby.Describe(g.t.Name, string(g.nfo), w, h, interlaced, false))
	if it.tlCategory != nil && tl.Known(*it.tlCategory) {
		d.Category = *it.tlCategory
	}
	e.update(job, i, func(it *Item) { it.Name = g.layout.Name })
	forTL, err := g.tf.ForSite(tl.Source, "Stim", time.Now())
	if err != nil {
		return err
	}
	tf, err := torrentfile.Parse(forTL)
	if err != nil {
		return err
	}
	torrent := tf.WithTrackers(tl.Trackers(set.Passkey))
	// TorrentLeech shows the NFO; a release without one gets its MediaInfo
	// there instead.
	nfo, nfoName := g.nfo, g.nfoName()
	if len(nfo) == 0 {
		nfo, nfoName = []byte(strings.TrimSpace(mi)+"\n"), g.layout.Name+".nfo"
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	e.update(job, i, func(it *Item) { it.State = StateUploading })
	id, err := tl.New(e.sites.TL, set.Passkey).Upload(ctx, tl.Upload{
		Category:    d.Category,
		IMDB:        d.IMDB,
		Torrent:     torrent,
		TorrentName: g.layout.Name + ".torrent",
		NFO:         nfo,
		NFOName:     nfoName,
	})
	if err != nil {
		return err
	}
	e.update(job, i, func(it *Item) { it.Page = tl.Page(id) })
	return e.seed(context.WithoutCancel(ctx), job, i, g, torrent, SiteTL)
}

// How Stim keeps at TorrentLeech after adding its torrent: TorrentLeech
// doesn't know a torrent for the first minutes after the upload, and a
// client that hears so waits half an hour before asking again. devine
// does the same.
const (
	followEvery = time.Minute
	followFor   = 20 * time.Minute
)

// followTL has the client announce the torrent again every minute until
// TorrentLeech has taken it, or followFor has passed.
func (e *Engine) followTL(job *Job, i int, instanceID, hash string) {
	c, _, ok := e.clients.Lookup(instanceID)
	if !ok {
		return
	}
	a, ok := c.(client.Announcer)
	if !ok {
		return // Transmission and rTorrent ask again soon on their own
	}
	note := func(state, detail string) {
		e.update(job, i, func(it *Item) { it.Follow, it.FollowDetail = state, detail })
	}
	note(FollowWaiting, "")
	deadline := time.Now().Add(e.followFor)
	last := ""
	for {
		time.Sleep(e.followEvery)
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		taken, msg, err := a.Announced(ctx, hash, tl.IsTracker)
		cancel()
		switch {
		case err == nil && taken:
			note(FollowRegistered, "")
			return
		case err == nil && msg != "":
			last = msg
		}
		if !time.Now().Before(deadline) {
			note(FollowGaveUp, last)
			return
		}
		ctx, cancel = context.WithTimeout(context.Background(), 30*time.Second)
		_ = a.Reannounce(ctx, []string{hash})
		cancel()
	}
}

// apply puts the person's corrections over what Stim worked out for NBy.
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
