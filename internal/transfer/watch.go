package transfer

import (
	"context"
	"path"
	"time"

	"github.com/ungerdas/stim/internal/remotefiles"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// watchMove follows a client moving a torrent's files to newPath, for the
// progress in the panel: no client reports how far a move has come, so Stim
// measures the files arriving in the new folder over SSH. It uses the Copy*
// fields of the item, as a copy between servers does.
//
// It is best effort and only looks. Without SSH to the target's server, or
// when the server sees the folder under another path than the client (a
// client in a container), nothing arrives and nothing is shown. The returned
// function stops it and waits until it has.
func (e *Engine) watchMove(ctx context.Context, job *Job, i int, layout *torrentfile.Layout, newPath string) (stop func()) {
	_, inst, ok := e.clients.Lookup(job.TargetID)
	if layout == nil || len(layout.Files) == 0 || !ok || sshReady(inst, true) != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(ctx)
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		s, err := remotefiles.Open(ctx, inst.SSHConfig(), true)
		if err != nil {
			return
		}
		defer s.Close()

		rels := layout.RelPaths()
		var total int64
		for _, f := range layout.Files {
			total += f.Length
		}
		// One request per file and round: torrents with many files are
		// measured less often.
		every := e.timing.Poll
		if n := len(rels); n > 200 {
			every = time.Duration(n/200+1) * e.timing.Poll
		}

		var (
			started, lastAt time.Time
			lastBytes       int64
			rate            float64
		)
		for {
			var have int64
			for k, rel := range rels {
				if ctx.Err() != nil {
					return
				}
				if n, err := s.Size(path.Join(newPath, rel)); err == nil {
					have += min(n, layout.Files[k].Length)
				}
			}
			now := time.Now()
			switch {
			case have == 0:
				// Not started, or not visible from here.
			case started.IsZero():
				started, lastAt, lastBytes = now, now, have
				e.update(job, i, func(it *Item) {
					it.CopyTotal, it.CopyDone, it.CopyStartedAt, it.CopyRate = total, have, now.UnixMilli(), 0
				})
			default:
				if el := now.Sub(lastAt).Seconds(); el > 0 {
					r := float64(have-lastBytes) / el
					if rate == 0 {
						rate = r
					} else {
						rate = 0.6*rate + 0.4*r // steadier than one round
					}
				}
				lastAt, lastBytes = now, have
				e.update(job, i, func(it *Item) { it.CopyDone, it.CopyRate = have, int64(rate) })
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(every):
			}
		}
	}()
	return func() {
		cancel()
		<-finished
	}
}
