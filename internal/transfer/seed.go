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
	if err := e.call(ctx, func(ctx context.Context) error { return dst.AddStopped(ctx, data, opts) }); err != nil {
		return "", err
	}
	// It shows up under its v1 hash, or its v2 hash for some hybrids.
	hash, err := e.appear(ctx, dst, hashes)
	if err != nil {
		return "", err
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
