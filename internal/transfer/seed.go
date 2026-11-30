package transfer

import (
	"context"
	"errors"
	"fmt"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// What other features (uploading to a tracker) borrow from moving: the
// .torrent of a torrent in a client, and seeding a new .torrent from files
// that are already on disk.

// TorrentFile returns the .torrent for a torrent in a client, through the
// client's API or over SSH, checked to be that torrent.
func (e *Engine) TorrentFile(ctx context.Context, instanceID, hash string) ([]byte, error) {
	c, inst, ok := e.clients.Lookup(instanceID)
	if !ok {
		return nil, fmt.Errorf("unknown client %s", instanceID)
	}
	return e.torrentFile(ctx, c, inst, hash)
}

// ErrNotComplete means the client checked the files and found them
// incomplete; the torrent is left stopped.
var ErrNotComplete = errors.New("the files are not complete")

// SeedExisting adds a .torrent to a client, stopped, where its files already
// are; has the client check them; and starts it once they are complete. An
// incomplete torrent is left stopped and ErrNotComplete returned, so nothing
// is ever downloaded into place. progress gets the check's progress.
//
// With opts.SkipCheck, a client that can (client.SeedAdder) is asked to take
// the files as complete and seed at once, without hashing them. If it
// doesn't, the torrent is stopped and checked as above.
func (e *Engine) SeedExisting(ctx context.Context, instanceID string, data []byte, opts client.AddOptions, progress func(float64)) (string, error) {
	c, _, ok := e.clients.Lookup(instanceID)
	if !ok {
		return "", fmt.Errorf("unknown client %s", instanceID)
	}
	dst, ok := c.(client.Transferer)
	if !ok {
		return "", errors.New("this client can't add torrents from Stim")
	}
	tf, err := torrentfile.Parse(data)
	if err != nil {
		return "", err
	}
	hashes := tf.InfoHashes()
	seeder, canSkip := dst.(client.SeedAdder)
	skip := opts.SkipCheck && canSkip
	add := func(ctx context.Context) error {
		if skip {
			return seeder.AddSeeding(ctx, data, opts)
		}
		return dst.AddStopped(ctx, data, opts)
	}
	if err := e.call(ctx, add); err != nil {
		return "", err
	}
	// It shows up under its v1 hash, or its v2 hash for some hybrids.
	hash, err := e.appear(ctx, dst, hashes)
	if err != nil {
		return "", err
	}
	if skip {
		if e.seedingAsIs(ctx, dst, hash) {
			progress(1)
			return hash, nil
		}
		// The client didn't take the files as complete after all: stop it,
		// so nothing is downloaded into place, and have them checked.
		if err := e.call(ctx, func(ctx context.Context) error { return c.Pause(ctx, []string{hash}) }); err != nil {
			return hash, fmt.Errorf("the client did not take the files as complete and would not stop the torrent: %w", err)
		}
	}
	t, err := e.checkFiles(ctx, dst, hash, progress)
	if err != nil {
		return hash, err
	}
	if t.Progress < 1 {
		return hash, fmt.Errorf("%w: the client found %.1f %%", ErrNotComplete, t.Progress*100)
	}
	if err := e.call(ctx, func(ctx context.Context) error { return c.Resume(ctx, []string{hash}) }); err != nil {
		return hash, fmt.Errorf("checked, but the client would not start it: %w", err)
	}
	return hash, nil
}

// seedAsIsPolls is how long a client gets to take a torrent's files as
// complete: it looks over them (qBittorrent's "checking resume data") but
// doesn't hash them.
const seedAsIsPolls = 20

// seedingAsIs reports whether a torrent added with AddSeeding shows up as
// complete and running.
func (e *Engine) seedingAsIs(ctx context.Context, dst client.Transferer, hash string) bool {
	for i := 0; i < seedAsIsPolls; i++ {
		t, found, err := e.lookupTorrent(ctx, dst, hash)
		if err == nil && found {
			switch {
			case t.State == client.StateError:
				return false
			case t.Progress >= 1 && t.State != client.StateChecking && t.State != client.StatePaused:
				return true
			}
		}
		if e.sleep(ctx) != nil {
			return false
		}
	}
	return false
}
