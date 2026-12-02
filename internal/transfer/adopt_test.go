package transfer

import (
	"context"
	"slices"
	"testing"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// leftover puts in the target the stopped copy an interrupted move leaves:
// the same torrent, on the same files, checked.
func leftover(dst *fake, hash, dir string) {
	dst.torrents[hash] = client.Torrent{Hash: hash, Name: "a.mkv", State: client.StatePaused, Progress: 1, SavePath: dir}
}

// sameServer puts both clients on one machine, so Stim looks at the
// target's torrents too when files move.
func sameServer(src, dst *fake) {
	src.inst.URL, dst.inst.URL = "http://box:8080", "http://box:8112"
}

func TestAdoptsStoppedCopy(t *testing.T) {
	e, src, dst, hash := setup(t)
	leftover(dst, hash, "/data")
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateDone || !it.Adopted {
		t.Fatalf("got %+v", it)
	}
	if dst.adds != 0 {
		t.Error("the copy already there must be used, not added again")
	}
	if dst.rechecks != 1 {
		t.Errorf("the copy must be checked before the source lets go, rechecks = %d", dst.rechecks)
	}
	if src.has(hash) {
		t.Error("the source should have let go")
	}
	if got, _, _ := dst.Torrent(context.Background(), hash); got.State != client.StateSeeding || got.SavePath != "/data" {
		t.Errorf("target = %+v", got)
	}
}

// A stopped copy is found under the ID the target uses for it.
func TestAdoptsStoppedCopyUnderOtherID(t *testing.T) {
	e, src, dst, hash := setup(t)
	dst.idIndex = 1
	tf, _ := torrentfile.Parse([]byte(fileData))
	other := tf.InfoHashes()[1]
	leftover(dst, other, "/data")
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateDone || !it.Adopted || it.TargetHash != other || src.has(hash) {
		t.Fatalf("got %+v", it)
	}
}

// A copy Stim did not add is never removed: when the check fails, it stays
// as it was, and so does the source.
func TestAdoptedCopyStaysWhenTheCheckFails(t *testing.T) {
	e, src, dst, hash := setup(t)
	leftover(dst, hash, "/data")
	dst.dataFound = 0.4
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateFailed || it.Code != CodeDataNotFound {
		t.Fatalf("got %+v", it)
	}
	if !src.has(hash) || len(src.removed) != 0 {
		t.Error("the source must keep the torrent")
	}
	got, ok, _ := dst.Torrent(context.Background(), hash)
	if !ok || dst.removeCalls != 0 || got.State != client.StatePaused {
		t.Errorf("the target's own copy must stay, stopped: %+v (there %v, removals %d)", got, ok, dst.removeCalls)
	}
}

func TestDuplicatesThatAreNotLeftovers(t *testing.T) {
	for _, tc := range []struct {
		name  string
		there client.Torrent
	}{
		{"running", client.Torrent{Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}},
		{"in another folder", client.Torrent{Name: "a.mkv", State: client.StatePaused, Progress: 1, SavePath: "/other"}},
		{"under another name", client.Torrent{Name: "b.mkv", State: client.StatePaused, Progress: 1, SavePath: "/data"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, src, dst, hash := setup(t)
			tc.there.Hash = hash
			dst.torrents[hash] = tc.there
			job, _ := e.Start(request(hash, true, ""))
			it := wait(t, e, job.ID)
			if it.Code != CodeDuplicate || it.Adopted {
				t.Fatalf("want a duplicate, got %+v", it)
			}
			if !src.has(hash) || dst.rechecks != 0 {
				t.Error("nothing may change")
			}
		})
	}
}

func TestAdoptableNeedsTheSameServer(t *testing.T) {
	src := client.Torrent{Name: "a.mkv", SavePath: "/data", State: client.StateSeeding}
	there := client.Torrent{Name: "a.mkv", SavePath: "/data/", State: client.StatePaused}
	box := func(url string) store.Instance { return store.Instance{URL: url} }
	if !adoptable(&Job{}, box("http://box:1"), box("http://box:2"), src, there) {
		t.Error("a stopped copy on the same files, same server, is adoptable")
	}
	if adoptable(&Job{}, box("http://box:1"), box("http://other:2"), src, there) {
		t.Error("the same folder on another server is other files")
	}
	if adoptable(&Job{CopyFiles: true}, box("http://box:1"), box("http://box:2"), src, there) {
		t.Error("a copy to another server has its own files")
	}
}

// The case that started it: the PolarSwarm copy of a release was moved to
// the target earlier and kept the old folder, because the NorBits copy was
// still in the source; an interrupted move left the NorBits copy stopped in
// the target. Moving the NorBits copy now takes over the stopped one and
// brings the PolarSwarm copy along to the new folder.
func TestAdoptedCopyAndTargetCrossSeedMoveTogether(t *testing.T) {
	e, src, dst, hash := setup(t)
	sameServer(src, dst)
	leftover(dst, hash, "/data")
	h2 := hashOf(t, fileData2)
	dst.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}

	job, _ := e.Start(request(hash, true, "/ssd"))
	it := wait(t, e, job.ID)
	if it.State != StateDone || !it.Adopted || it.Followed != 1 || it.Note != "" {
		t.Fatalf("got %+v", it)
	}
	for _, h := range []string{hash, h2} {
		got, _, _ := dst.Torrent(context.Background(), h)
		if got.SavePath != "/ssd" || got.State != client.StateSeeding {
			t.Errorf("%s in target = %+v", h[:6], got)
		}
	}
	if src.has(hash) {
		t.Error("the source should have let go")
	}
	// The moved torrent takes the files; the other is pointed at them after.
	if !slices.Equal(dst.moves, []string{hash, h2}) {
		t.Errorf("moves = %v", dst.moves)
	}
}

func TestTargetCrossSeedFollowsToNewFolder(t *testing.T) {
	e, src, dst, hash := setup(t)
	sameServer(src, dst)
	h2 := hashOf(t, fileData2)
	dst.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}

	job, _ := e.Start(request(hash, true, "/ssd"))
	it := wait(t, e, job.ID)
	if it.State != StateDone || it.Adopted || it.Followed != 1 {
		t.Fatalf("got %+v", it)
	}
	if got, _, _ := dst.Torrent(context.Background(), h2); got.SavePath != "/ssd" || got.State != client.StateSeeding {
		t.Errorf("cross-seed in target = %+v", got)
	}
}

// A torrent that was stopped stays stopped once it has followed.
func TestStoppedTargetCrossSeedStaysStopped(t *testing.T) {
	e, src, dst, hash := setup(t)
	sameServer(src, dst)
	h2 := hashOf(t, fileData2)
	dst.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", State: client.StatePaused, Progress: 1, SavePath: "/data"}

	job, _ := e.Start(request(hash, true, "/ssd"))
	it := wait(t, e, job.ID)
	if it.State != StateDone || it.Followed != 1 {
		t.Fatalf("got %+v", it)
	}
	if got, _, _ := dst.Torrent(context.Background(), h2); got.SavePath != "/ssd" || got.State != client.StatePaused {
		t.Errorf("cross-seed in target = %+v", got)
	}
}

// Torrents that can't follow keep the files where they are: incomplete,
// busy, or in another client.
func TestFilesStayForTorrentsThatCannotFollow(t *testing.T) {
	for _, tc := range []struct {
		name  string
		other client.Torrent
		inSrc bool
	}{
		{"incomplete in the target", client.Torrent{Name: "a.mkv", State: client.StateDownloading, Progress: 0.5, SavePath: "/data"}, false},
		{"checking in the target", client.Torrent{Name: "a.mkv", State: client.StateChecking, Progress: 1, SavePath: "/data"}, false},
		{"in the source, not moved", client.Torrent{Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, src, dst, hash := setup(t)
			sameServer(src, dst)
			tc.other.Hash = "other"
			if tc.inSrc {
				src.torrents["other"] = tc.other
			} else {
				dst.torrents["other"] = tc.other
			}
			job, _ := e.Start(request(hash, true, "/ssd"))
			it := wait(t, e, job.ID)
			if it.State != StateDone || it.Note != NoteNotMovedShared || it.Shared != 1 || it.Followed != 0 {
				t.Fatalf("got %+v", it)
			}
			if got, _, _ := dst.Torrent(context.Background(), hash); got.SavePath != "/data" || len(dst.moves) != 0 {
				t.Errorf("files must stay: %+v, moves %v", got, dst.moves)
			}
		})
	}
}

// A torrent that cannot follow is reported, stopped, rather than left
// seeding from files that are gone.
func TestFollowFailureIsReported(t *testing.T) {
	e, src, dst, hash := setup(t)
	sameServer(src, dst)
	h2 := hashOf(t, fileData2)
	dst.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}
	dst.findFor = map[string]float64{h2: 0.5}

	job, _ := e.Start(request(hash, true, "/ssd"))
	it := wait(t, e, job.ID)
	if it.State != StateFailed || it.Code != CodeFollowFailed || it.Followed != 0 {
		t.Fatalf("got %+v", it)
	}
	if got, _, _ := dst.Torrent(context.Background(), hash); got.SavePath != "/ssd" || got.State != client.StateSeeding {
		t.Errorf("the moved torrent = %+v", got)
	}
	if got, _, _ := dst.Torrent(context.Background(), h2); got.State == client.StateSeeding {
		t.Errorf("the one that could not follow must not be started: %+v", got)
	}
}

// Members of a cross-seed group and a torrent the target had already all
// end up in the new folder, the files moved once.
func TestGroupAndTargetCrossSeedMoveTogether(t *testing.T) {
	e, src, dst, hash := setup(t)
	sameServer(src, dst)
	h2, _ := crossSeed(t, src, "/data")
	dst.torrents["third"] = client.Torrent{Hash: "third", Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data"}
	r := request(hash, true, "/ssd")
	addItem(&r, h2)
	job, _ := e.Start(r)
	j := waitJob(t, e, job.ID)
	for _, it := range j.Items {
		if it.State != StateDone || it.Note != "" {
			t.Errorf("item %+v", it)
		}
	}
	if j.Items[1].Followed != 1 {
		t.Errorf("the last of the group brings the third along: %+v", j.Items[1])
	}
	for _, h := range []string{hash, h2, "third"} {
		if got, _, _ := dst.Torrent(context.Background(), h); got.SavePath != "/ssd" || got.State != client.StateSeeding {
			t.Errorf("%s in target = %+v", h, got)
		}
	}
	if len(dst.moves) != 3 || dst.moves[0] != h2 {
		t.Errorf("the files move once, with the last of the group: %v", dst.moves)
	}
}
