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

// With SkipCheck a client that can skip the hash check starts the torrent
// at once; one that can't checks as usual.
func TestSeedExistingSkipCheck(t *testing.T) {
	ctx := context.Background()
	for _, canSkip := range []bool{true, false} {
		e, _, dst, hash := setup(t)
		dst.canSkip = canSkip
		data, _ := e.TorrentFile(ctx, "src", hash)
		tf, _ := torrentfile.Parse(data)
		copyFor, _ := tf.ForSite("NBy", "Stim", time.Now())
		var last float64
		got, err := e.SeedExisting(ctx, "dst", copyFor, client.AddOptions{SavePath: "/data", SkipCheck: true}, func(p float64) { last = p })
		if err != nil {
			t.Fatalf("canSkip %v: %v", canSkip, err)
		}
		added, _, _ := dst.Torrent(ctx, got)
		dst.mu.Lock()
		rechecks := dst.rechecks
		dst.mu.Unlock()
		if added.State != client.StateSeeding || last != 1 {
			t.Errorf("canSkip %v: %+v, progress %v", canSkip, added, last)
		}
		if want := map[bool]int{true: 0, false: 1}[canSkip]; rechecks != want {
			t.Errorf("canSkip %v: %d checks, want %d", canSkip, rechecks, want)
		}
		// Without SkipCheck, never added as complete.
		if !canSkip {
			continue
		}
		e2, _, dst2, _ := setup(t)
		dst2.canSkip = true
		if _, err := e2.SeedExisting(ctx, "dst", copyFor, client.AddOptions{SavePath: "/data"}, func(float64) {}); err != nil || dst2.seededAsIs || dst2.rechecks != 1 {
			t.Errorf("without SkipCheck: err %v, as is %v, %d checks", err, dst2.seededAsIs, dst2.rechecks)
		}
	}
}

// A client set to stop torrents once their files are checked takes them as
// complete and stops the torrent: Stim starts it, and checks nothing.
func TestSeedExistingStopCondition(t *testing.T) {
	ctx := context.Background()
	e, _, dst, hash := setup(t)
	dst.canSkip, dst.stopsChecked = true, true
	data, _ := e.TorrentFile(ctx, "src", hash)
	tf, _ := torrentfile.Parse(data)
	copyFor, _ := tf.ForSite("TorrentLeech.org", "Stim", time.Now())
	got, err := e.SeedExisting(ctx, "dst", copyFor, client.AddOptions{SavePath: "/data", SkipCheck: true}, func(float64) {})
	if err != nil {
		t.Fatal(err)
	}
	added, _, _ := dst.Torrent(ctx, got)
	dst.mu.Lock()
	defer dst.mu.Unlock()
	if added.State != client.StateSeeding || dst.rechecks != 0 {
		t.Errorf("%+v after %d checks", added, dst.rechecks)
	}
}
