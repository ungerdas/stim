package transfer

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ungerdas/stim/internal/client"
)

// moveLeavingOld runs a same-server move to newDir where the client keeps
// what the new folder already has and leaves the old file, as Deluge does.
func moveLeavingOld(t *testing.T, newContent string, prepare func(dir, newDir string)) (Item, string) {
	t.Helper()
	e, _, _, dst, hash, dir := across(t)
	dst.moving = make(chan string, 1)
	newDir := filepath.Join(dir, "C")
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if prepare != nil {
		prepare(dir, newDir)
	}
	job, err := e.Start(request(hash, true, newDir))
	if err != nil {
		t.Fatal(err)
	}
	<-dst.moving
	if newContent != "" {
		if err := os.WriteFile(filepath.Join(newDir, "a.mkv"), []byte(newContent), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dst.finishMove(hash, newDir)
	it := wait(t, e, job.ID)
	if it.State != StateDone {
		t.Fatalf("state %s %s: %s", it.State, it.Code, it.Error)
	}
	return it, dir
}

func TestOldFilesLeftBehindAreRemoved(t *testing.T) {
	it, dir := moveLeavingOld(t, "hello", nil)
	old := filepath.Join(dir, "A", "a.mkv")
	if exists(old) {
		t.Error("the old file is still there")
	}
	if !exists(filepath.Join(dir, "C", "a.mkv")) {
		t.Fatal("the new file is gone")
	}
	if it.Note != NoteOldRemoved || it.OldPath != old {
		t.Errorf("note %q path %q, want %q %q", it.Note, it.OldPath, NoteOldRemoved, old)
	}
}

func TestOldFilesThatDifferStay(t *testing.T) {
	it, dir := moveLeavingOld(t, "hello, but longer", nil)
	if !exists(filepath.Join(dir, "A", "a.mkv")) {
		t.Error("an old file unlike the new one was removed")
	}
	if it.Note != NoteOldKept || it.OldWhy != OldDiffer {
		t.Errorf("note %q why %q", it.Note, it.OldWhy)
	}
}

func TestOldFilesWithALinkIntoThemStay(t *testing.T) {
	it, dir := moveLeavingOld(t, "hello", func(dir, newDir string) {
		xs := filepath.Join(newDir, "xs")
		_ = os.MkdirAll(xs, 0o755)
		if err := os.Symlink(filepath.Join(dir, "A", "a.mkv"), filepath.Join(xs, "a.mkv")); err != nil {
			t.Fatal(err)
		}
	})
	if !exists(filepath.Join(dir, "A", "a.mkv")) {
		t.Error("removed although a link points at it")
	}
	if it.Note != NoteOldKept || it.OldWhy != OldLinked {
		t.Errorf("note %q why %q", it.Note, it.OldWhy)
	}
}

// The new folder is the old one under another name: nothing is left behind,
// and nothing may be removed.
func TestNewFolderThroughALinkIsTheSameFiles(t *testing.T) {
	e, _, _, dst, hash, dir := across(t)
	dst.moving = make(chan string, 1)
	newDir := filepath.Join(dir, "C")
	if err := os.Symlink(filepath.Join(dir, "A"), newDir); err != nil {
		t.Fatal(err)
	}
	job, err := e.Start(request(hash, true, newDir))
	if err != nil {
		t.Fatal(err)
	}
	<-dst.moving
	dst.finishMove(hash, newDir)
	it := wait(t, e, job.ID)
	if it.State != StateDone {
		t.Fatalf("state %s %s: %s", it.State, it.Code, it.Error)
	}
	if !exists(filepath.Join(dir, "A", "a.mkv")) {
		t.Fatal("the torrent's only copy was removed")
	}
	if it.Note != "" {
		t.Errorf("note %q for files that were never left behind", it.Note)
	}
}

// A torrent saved in the old place keeps the old files, also one that came
// along after the move started, and also in the target client.
func TestOldFilesStayWhileATorrentUsesThem(t *testing.T) {
	e, _, _, dst, hash, dir := across(t)
	dst.moving = make(chan string, 1)
	newDir := filepath.Join(dir, "C")
	_ = os.MkdirAll(newDir, 0o755)
	job, err := e.Start(request(hash, true, newDir))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-dst.moving:
	case <-time.After(3 * time.Second):
		t.Fatalf("never moved: %+v", wait(t, e, job.ID))
	}
	// Added to the old place while the files were moving.
	dst.mu.Lock()
	dst.torrents["x"] = client.Torrent{Hash: "x", Name: "a.mkv", SavePath: filepath.Join(dir, "A")}
	dst.mu.Unlock()
	_ = os.WriteFile(filepath.Join(newDir, "a.mkv"), []byte("hello"), 0o644)
	dst.finishMove(hash, newDir)
	it := wait(t, e, job.ID)
	if it.State != StateDone {
		t.Fatalf("state %s %s: %s", it.State, it.Code, it.Error)
	}
	if !exists(filepath.Join(dir, "A", "a.mkv")) {
		t.Error("removed although a torrent in the target is saved there")
	}
	if it.Note != NoteOldKept || it.OldWhy != OldShared || it.Shared != 1 {
		t.Errorf("note %q why %q shared %d", it.Note, it.OldWhy, it.Shared)
	}
}
