package transfer

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/torrentfile"
)

func TestSeedExisting(t *testing.T) {
	e, src, dst, hash := setup(t)
	ctx := context.Background()
	data, err := e.TorrentFile(ctx, "src", hash)
	if err != nil {
		t.Fatal(err)
	}
	tf, _ := torrentfile.Parse(data)
	copyFor, _ := tf.ForSite("NBy", "Stim", time.Now())
	nf, _ := torrentfile.Parse(copyFor)

	var seen []float64
	got, err := e.SeedExisting(ctx, "dst", copyFor, client.AddOptions{SavePath: "/data", Label: "tv"}, func(p float64) { seen = append(seen, p) })
	if err != nil {
		t.Fatal(err)
	}
	if got != nf.InfoHashes()[0] {
		t.Errorf("hash %s, want %s", got, nf.InfoHashes()[0])
	}
	added, ok, _ := dst.Torrent(ctx, got)
	if !ok || added.State != client.StateSeeding || added.SavePath != "/data" || added.Label != "tv" {
		t.Errorf("added %+v", added)
	}
	if len(seen) == 0 {
		t.Error("no progress reported")
	}
	_ = src

	// Files that aren't all there: left stopped, never downloaded into place.
	e2, _, dst2, _ := setup(t)
	dst2.dataFound = 0.5
	_, err = e2.SeedExisting(ctx, "dst", copyFor, client.AddOptions{SavePath: "/data"}, func(float64) {})
	if !errors.Is(err, ErrNotComplete) {
		t.Fatalf("err = %v, want ErrNotComplete", err)
	}
	if t2, _, _ := dst2.Torrent(ctx, nf.InfoHashes()[0]); t2.State == client.StateSeeding || t2.State == client.StateDownloading {
		t.Errorf("an incomplete torrent was started: %+v", t2)
	}
}
