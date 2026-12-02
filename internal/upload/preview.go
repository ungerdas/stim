package upload

import (
	"context"
	"errors"
	"path"
	"sync"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/mediainfo"
	"github.com/ungerdas/stim/internal/nby"
	"github.com/ungerdas/stim/internal/tl"
)

// Preview is what Stim found out about a torrent, for showing before the
// upload: what goes to each site that is set up. Problem is set when the
// torrent can go nowhere; a site's own Problem when it can't go there.
type Preview struct {
	Ref
	Source  string      `json:"source"` // the torrent's name in the client
	Client  string      `json:"client"`
	NFO     string      `json:"nfo,omitempty"`   // file name
	Video   string      `json:"video,omitempty"` // file the MediaInfo comes from
	Problem string      `json:"problem,omitempty"`
	Detail  string      `json:"detail,omitempty"`
	NBy     *NByPreview `json:"nby,omitempty"` // when an NBy API key is saved
	TL      *TLPreview  `json:"tl,omitempty"`  // when a TorrentLeech passkey is saved
}

// NByPreview is what goes to NBy, and what NBy has already.
type NByPreview struct {
	Description nby.Description `json:"description"`
	Existing    *nby.Existing   `json:"existing,omitempty"`
	Problem     string          `json:"problem,omitempty"`
	Detail      string          `json:"detail,omitempty"`
}

// TLPreview is what goes to TorrentLeech.
type TLPreview struct {
	tl.Description
	Problem string `json:"problem,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

// tlDescription works out what goes to TorrentLeech, as devine does: TV or
// film and a single episode or not as for NBy, the category from the first
// audio track's language and the picture.
func tlDescription(g *gathered, mi string, nd nby.Description) tl.Description {
	w, h, _ := mediainfo.Video(mi)
	tv := nd.CategoryID == nby.CategoryTV
	episode := nd.Episode != nil && *nd.Episode > 0
	return tl.Describe(g.t.Name, string(g.nfo), tv, episode, mediainfo.English(mediainfo.AudioLanguage(mi)), w, h)
}

// Previews looks at each torrent: it reads the NFO and makes the MediaInfo
// report, which the upload then uses again.
func (e *Engine) Previews(ctx context.Context, refs []Ref) ([]Preview, error) {
	nset, tset := e.settings.NBySettings(), e.settings.TLSettings()
	if nset.APIKey == "" && tset.Passkey == "" {
		return nil, problem(CodeNotConfigured, "no site to upload to has been set up")
	}
	var api *nby.Client
	if nset.APIKey != "" {
		api = nby.New(e.sites.NBy, nset.APIKey)
	}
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
			defer func() { out[i] = p }()
			g, err := e.gather(ctx, r)
			if err != nil {
				p.Problem, p.Detail = codeOf(err), err.Error()
				return
			}
			defer g.close()
			p.Source = g.t.Name
			p.NFO = g.nfoName()
			p.Video = path.Base(g.videoRel)
			mi, err := e.mediaInfo(ctx, r, g)
			if err != nil {
				p.Problem, p.Detail = codeOf(err), err.Error()
				return
			}
			w, h, interlaced := mediainfo.Video(mi)
			nd := nby.Describe(g.t.Name, string(g.nfo), w, h, interlaced, nset.NorTitle)

			if api != nil {
				np := &NByPreview{Description: nd}
				if isNBy(g.t.Tracker) {
					np.Problem, np.Detail = CodeFromNBy, "the torrent is already from NBy"
				} else {
					if nd.TMDB == 0 {
						np.Problem, np.Detail = CodeNoTMDB, g.noTMDB()
					}
					ex, err := api.Find(ctx, nd.Name)
					switch {
					case err == nil:
						np.Existing = &ex
					case errors.Is(err, nby.ErrAuth):
						// The upload would be refused too.
						np.Problem, np.Detail = CodeAuth, err.Error()
					}
				}
				p.NBy = np
			}
			if tset.Passkey != "" {
				tp := &TLPreview{Description: tlDescription(g, mi, nd)}
				if tl.IsTracker(g.t.Tracker) {
					tp.Problem, tp.Detail = CodeFromTL, "the torrent is already from TorrentLeech"
				}
				p.TL = tp
			}
		}()
	}
	wg.Wait()
	return out, nil
}
