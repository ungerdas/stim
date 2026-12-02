package transfer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/torrentfile"
)

const fileData = "d8:announce18:http://t.example/a4:infod6:lengthi5e4:name5:a.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaa7:privatei1eee"

// fileData2 is the same files as another torrent, as a tracker's own
// "source" tag makes it: a cross-seed.
const fileData2 = "d8:announce18:http://u.example/a4:infod6:lengthi5e4:name5:a.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaa7:privatei1e6:source2:NBee"

func hashOf(t *testing.T, data string) string {
	t.Helper()
	f, err := torrentfile.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	return f.InfoHashes()[0]
}

func testHash(t *testing.T) string {
	t.Helper()
	f, err := torrentfile.Parse([]byte(fileData))
	if err != nil {
		t.Fatal(err)
	}
	return f.InfoHashes()[0]
}

// fake is an in-memory client. dataFound is what a recheck finds.
type fake struct {
	idIndex   int // which of the file's info hashes this client uses as ID
	mu        sync.Mutex
	torrents  map[string]client.Torrent
	dataFound float64
	checkFor  int // polls a recheck stays in "checking"
	checking  int
	removeErr error
	// removeFails makes that many removals fail; with removesAnyway, the
	// torrent is removed all the same (an answer that timed out).
	removeFails   int
	removesAnyway bool
	removeCalls   int
	removed       []string // hashes removed, always without data
	inst          store.Instance
	// onDisk makes a recheck look for the file on the local disk (which the
	// test SSH server serves) instead of reporting dataFound.
	onDisk      bool
	removedData []string // hashes removed together with their files
	cross       string   // the hash whose .torrent is fileData2
	moves       []string // hashes asked to move
	// moving, when set, makes Move only start a move: the torrent stays in
	// "moving" until the test calls finishMove.
	moving chan string
	// canSkip makes AddSeeding take the files as complete, as qBittorrent
	// does; stopsChecked makes it then stop the torrent, as qBittorrent
	// does with the stop condition "Files checked".
	canSkip      bool
	stopsChecked bool
	seededAsIs   bool
	rechecks     int
	adds         int                // torrents added with AddStopped
	findFor      map[string]float64 // what a recheck finds, per hash, over dataFound
}

func (f *fake) finishMove(hash, p string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.torrents[hash]
	t.SavePath, t.State = p, client.StatePaused
	f.torrents[hash] = t
}

func newFake() *fake { return &fake{torrents: map[string]client.Torrent{}, dataFound: 1, checkFor: 2} }

func (f *fake) Kind() client.Kind                       { return "fake" }
func (f *fake) Capabilities() client.Capabilities       { return client.Capabilities{} }
func (f *fake) Version(context.Context) (string, error) { return "1", nil }

func (f *fake) Pause(_ context.Context, hashes []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, h := range hashes {
		if t, ok := f.torrents[h]; ok {
			t.State = client.StatePaused
			f.torrents[h] = t
		}
	}
	return nil
}

func (f *fake) Torrents(context.Context) ([]client.Torrent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []client.Torrent
	for _, t := range f.torrents {
		out = append(out, t)
	}
	return out, nil
}

func (f *fake) Remove(_ context.Context, hashes []string, deleteData bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, h := range hashes {
		t := f.torrents[h]
		delete(f.torrents, h)
		if deleteData {
			f.removedData = append(f.removedData, h)
			_ = os.RemoveAll(filepath.Join(t.SavePath, t.Name))
		}
	}
	return nil
}

func (f *fake) Resume(_ context.Context, hashes []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, h := range hashes {
		t := f.torrents[h]
		t.State = client.StateSeeding
		f.torrents[h] = t
	}
	return nil
}

func (f *fake) Torrent(_ context.Context, hash string) (client.Torrent, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	t, ok := f.torrents[hash]
	if ok && t.State == client.StateChecking {
		f.checking--
		if f.checking <= 0 {
			t.State, t.Progress = client.StatePaused, f.dataFound
			if p, ok := f.findFor[hash]; ok {
				t.Progress = p
			}
			if f.onDisk {
				t.Progress = 0
				if b, err := os.ReadFile(filepath.Join(t.SavePath, t.Name)); err == nil && string(b) == "hello" {
					t.Progress = 1
				}
			}
			f.torrents[hash] = t
		}
	}
	return t, ok, nil
}

func (f *fake) ExportTorrent(_ context.Context, hash string) ([]byte, error) {
	if hash == f.cross {
		return []byte(fileData2), nil
	}
	return []byte(fileData), nil
}

func (f *fake) AddStopped(_ context.Context, data []byte, opts client.AddOptions) error {
	tf, err := torrentfile.Parse(data)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := tf.InfoHashes()[f.idIndex]
	f.torrents[h] = client.Torrent{Hash: h, Name: "a.mkv", State: client.StatePaused, SavePath: opts.SavePath, Label: opts.Label}
	f.adds++
	return nil
}

// AddSeeding takes the files as complete when canSkip is set; otherwise it
// behaves like a client that adds the torrent but doesn't take them so.
func (f *fake) AddSeeding(_ context.Context, data []byte, opts client.AddOptions) error {
	tf, err := torrentfile.Parse(data)
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	h := tf.InfoHashes()[f.idIndex]
	t := client.Torrent{Hash: h, Name: "a.mkv", State: client.StateDownloading, SavePath: opts.SavePath, Label: opts.Label}
	if f.canSkip {
		t.State, t.Progress = client.StateSeeding, 1
		if f.stopsChecked {
			t.State = client.StatePaused
		}
	}
	f.seededAsIs = f.canSkip
	f.torrents[h] = t
	return nil
}

func (f *fake) Recheck(_ context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	t := f.torrents[hash]
	t.State, t.Progress = client.StateChecking, 0
	f.torrents[hash] = t
	f.checking = f.checkFor
	f.rechecks++
	return nil
}

func (f *fake) RemoveKeepData(_ context.Context, hash string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removeCalls++
	if f.removeErr != nil {
		return f.removeErr
	}
	if f.removeFails > 0 {
		f.removeFails--
		if f.removesAnyway {
			delete(f.torrents, hash)
		}
		return errors.New("context deadline exceeded")
	}
	delete(f.torrents, hash)
	f.removed = append(f.removed, hash)
	return nil
}

func (f *fake) Move(_ context.Context, hash, p string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.moves = append(f.moves, hash)
	t := f.torrents[hash]
	if f.moving != nil {
		t.State = client.StateMoving
		f.torrents[hash] = t
		f.moving <- p
		return nil
	}
	t.SavePath = p
	f.torrents[hash] = t
	return nil
}

func (f *fake) has(hash string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.torrents[hash]
	return ok
}

type fakeClients map[string]*fake

func (c fakeClients) Lookup(id string) (client.Client, store.Instance, bool) {
	f, ok := c[id]
	if !ok {
		return nil, store.Instance{}, false
	}
	inst := f.inst
	inst.ID = id
	if inst.Name == "" {
		inst.Name = id
	}
	return f, inst, true
}

func (c fakeClients) Instances() []store.Instance {
	var out []store.Instance
	for id := range c {
		_, inst, _ := c.Lookup(id)
		out = append(out, inst)
	}
	return out
}
func (fakeClients) Invalidate(...string) {}

type noKeys struct{}

func (noKeys) SetHostKey(string, string) error { return nil }

var fast = Timing{Poll: time.Millisecond, CallTimeout: time.Second, AppearWithin: 50 * time.Millisecond, SettleFor: 3 * time.Millisecond, Overall: 5 * time.Second}

func setup(t *testing.T) (*Engine, *fake, *fake, string) {
	t.Helper()
	hash := testHash(t)
	src, dst := newFake(), newFake()
	src.torrents[hash] = client.Torrent{Hash: hash, Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: "/data", Label: "tv"}
	return New(fakeClients{"src": src, "dst": dst}, noKeys{}, fast), src, dst, hash
}

func request(hash string, remove bool, newPath string) Request {
	r := Request{TargetID: "dst", RemoveFromSource: remove, NewPath: newPath}
	r.Items = append(r.Items, struct {
		InstanceID string `json:"instanceId"`
		Hash       string `json:"hash"`
		Name       string `json:"name"`
	}{"src", hash, "a.mkv"})
	return r
}

func wait(t *testing.T, e *Engine, id string) Item {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		for _, j := range e.Jobs() {
			if j.ID == id && j.FinishedAt != 0 {
				return j.Items[0]
			}
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return Item{}
}

func TestMoveRemovesFromSourceAndKeepsData(t *testing.T) {
	e, src, dst, hash := setup(t)
	job, err := e.Start(request(hash, true, "/ssd"))
	if err != nil {
		t.Fatal(err)
	}
	it := wait(t, e, job.ID)
	if it.State != StateDone {
		t.Fatalf("state %s: %s", it.State, it.Error)
	}
	if src.has(hash) || !dst.has(hash) {
		t.Error("torrent should now be only in the target")
	}
	got, _, _ := dst.Torrent(context.Background(), hash)
	if got.SavePath != "/ssd" || got.State != client.StateSeeding || got.Label != "tv" {
		t.Errorf("target torrent = %+v", got)
	}
}

func TestMissingDataRollsBack(t *testing.T) {
	e, src, dst, hash := setup(t)
	dst.dataFound = 0.4
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateFailed || it.Code != CodeDataNotFound || it.InTarget {
		t.Fatalf("got %+v", it)
	}
	if !src.has(hash) || dst.has(hash) {
		t.Error("source must keep the torrent and the target copy must be removed")
	}
	if len(src.removed) != 0 {
		t.Error("nothing may be removed from the source")
	}
}

func TestCancelDuringCheckRollsBack(t *testing.T) {
	e, src, dst, hash := setup(t)
	dst.checkFor = 1 << 30 // never finishes
	job, _ := e.Start(request(hash, true, ""))
	for {
		j := e.Jobs()[0]
		if j.Items[0].State == StateChecking {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if !e.Cancel(job.ID) {
		t.Fatal("cancel refused")
	}
	it := wait(t, e, job.ID)
	if it.State != StateCancelled || !src.has(hash) || dst.has(hash) {
		t.Fatalf("got %+v, src=%v dst=%v", it, src.has(hash), dst.has(hash))
	}
}

func TestSourceRemoveFailureIsReported(t *testing.T) {
	e, src, dst, hash := setup(t)
	src.removeErr = errors.New("boom")
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateFailed || it.Code != CodeSourceKept || !it.InTarget {
		t.Fatalf("got %+v", it)
	}
	if !dst.has(hash) {
		t.Error("the target keeps the torrent once it has taken over")
	}
}

func TestCopyKeepsSource(t *testing.T) {
	e, src, dst, hash := setup(t)
	job, _ := e.Start(request(hash, false, ""))
	if it := wait(t, e, job.ID); it.State != StateDone {
		t.Fatalf("got %+v", it)
	}
	if !src.has(hash) || !dst.has(hash) {
		t.Error("both clients should have the torrent")
	}
	job, _ = e.Start(request(hash, false, ""))
	if it := wait(t, e, job.ID); it.Code != CodeDuplicate {
		t.Errorf("second copy should be refused as a duplicate, got %+v", it)
	}
}

func TestStartValidation(t *testing.T) {
	e, _, _, hash := setup(t)
	if _, err := e.Start(request(hash, false, "/x")); err == nil {
		t.Error("a new folder without removing from the source must be refused")
	}
	if _, err := e.Start(request(hash, true, "relative")); err == nil {
		t.Error("a relative folder must be refused")
	}
	r := request(hash, true, "")
	r.TargetID = "src"
	if _, err := e.Start(r); err == nil {
		t.Error("moving to the same client must be refused")
	}
}

func TestBusyCoversRunningItems(t *testing.T) {
	e, _, dst, hash := setup(t)
	dst.checkFor = 1 << 30 // never finishes
	job, _ := e.Start(request(hash, true, ""))
	for e.Jobs()[0].Items[0].State != StateChecking {
		time.Sleep(time.Millisecond)
	}
	busy := e.Busy()
	if !busy["src:"+hash] || !busy["dst:"+hash] {
		t.Fatalf("busy = %v, want source and target", busy)
	}
	e.Cancel(job.ID)
	wait(t, e, job.ID)
	if len(e.Busy()) != 0 {
		t.Errorf("nothing should be busy after the job ended, got %v", e.Busy())
	}
}

// A hybrid torrent is known by its v1 hash in one client and by its
// truncated v2 hash in another; the move must still find and verify it.
func TestTargetUsesOtherID(t *testing.T) {
	e, src, dst, hash := setup(t)
	dst.idIndex = 1
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	if it.State != StateDone {
		t.Fatalf("got %+v", it)
	}
	tf, _ := torrentfile.Parse([]byte(fileData))
	other := tf.InfoHashes()[1]
	if it.TargetHash != other || !dst.has(other) || src.has(hash) {
		t.Errorf("target hash %q, dst has %v, src has %v", it.TargetHash, dst.has(other), src.has(hash))
	}

	// A copy under the other ID counts as a duplicate (one in another
	// folder: a stopped one on the same files is taken over, see
	// TestAdoptsStoppedCopy).
	e2, _, dst2, _ := setup(t)
	dst2.idIndex = 1
	_ = dst2.AddStopped(context.Background(), []byte(fileData), client.AddOptions{SavePath: "/elsewhere"})
	job, _ = e2.Start(request(hash, false, ""))
	if it := wait(t, e2, job.ID); it.Code != CodeDuplicate {
		t.Errorf("want a duplicate, got %+v", it)
	}
}

// When the data is missing, the rollback must remove the copy under the ID
// the target actually uses.
func TestRollbackUsesTargetID(t *testing.T) {
	e, src, dst, hash := setup(t)
	dst.idIndex = 1
	dst.dataFound = 0.2
	job, _ := e.Start(request(hash, true, ""))
	it := wait(t, e, job.ID)
	tf, _ := torrentfile.Parse([]byte(fileData))
	if it.Code != CodeDataNotFound || dst.has(tf.InfoHashes()[1]) || !src.has(hash) {
		t.Errorf("got %+v; target still has copy: %v", it, dst.has(tf.InfoHashes()[1]))
	}
}

func TestNewFolderLeavesCrossSeededFiles(t *testing.T) {
	e, src, dst, hash := setup(t)
	// The same files on another tracker: another torrent, same folder and name.
	src.torrents["other"] = client.Torrent{Hash: "other", Name: "a.mkv", SavePath: "/data"}
	job, err := e.Start(request(hash, true, "/ssd"))
	if err != nil {
		t.Fatal(err)
	}
	it := wait(t, e, job.ID)
	if it.State != StateDone || it.Note != NoteNotMovedShared || it.Shared != 1 {
		t.Fatalf("got %+v", it)
	}
	got, _, _ := dst.Torrent(context.Background(), hash)
	if got.SavePath != "/data" || got.State != client.StateSeeding {
		t.Errorf("target torrent should seed from the old folder, got %+v", got)
	}
	if src.has(hash) || !src.has("other") {
		t.Error("only the moved torrent should leave the source")
	}
}

// crossSeed adds a second torrent of the same files to the source.
func crossSeed(t *testing.T, src *fake, dir string) (string, Request) {
	t.Helper()
	h2 := hashOf(t, fileData2)
	src.cross = h2
	src.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", State: client.StateSeeding, Progress: 1, SavePath: dir}
	return h2, Request{}
}

func addItem(r *Request, hash string) {
	r.Items = append(r.Items, struct {
		InstanceID string `json:"instanceId"`
		Hash       string `json:"hash"`
		Name       string `json:"name"`
	}{"src", hash, "a.mkv"})
}

func waitJob(t *testing.T, e *Engine, id string) Job {
	t.Helper()
	wait(t, e, id)
	for _, j := range e.Jobs() {
		if j.ID == id {
			return j
		}
	}
	return Job{}
}

func TestCrossSeedsMoveToNewFolderTogether(t *testing.T) {
	e, src, dst, hash := setup(t)
	h2, _ := crossSeed(t, src, "/data")
	r := request(hash, true, "/ssd")
	addItem(&r, h2)
	job, err := e.Start(r)
	if err != nil {
		t.Fatal(err)
	}
	j := waitJob(t, e, job.ID)
	for _, it := range j.Items {
		if it.State != StateDone || it.Note != "" {
			t.Errorf("item %+v", it)
		}
	}
	for _, h := range []string{hash, h2} {
		got, _, _ := dst.Torrent(context.Background(), h)
		if got.SavePath != "/ssd" || got.State != client.StateSeeding {
			t.Errorf("%s in target = %+v", h, got)
		}
	}
	if len(src.torrents) != 0 {
		t.Error("both should have left the source")
	}
	// The last one moves the files; the first is pointed at them afterwards.
	if len(dst.moves) != 2 || dst.moves[0] != h2 || dst.moves[1] != hash {
		t.Errorf("moves = %v", dst.moves)
	}
}

func TestCrossSeedGroupStaysWhenOneFails(t *testing.T) {
	e, src, dst, hash := setup(t)
	h2, _ := crossSeed(t, src, "/data")
	dst.torrents[h2] = client.Torrent{Hash: h2, Name: "a.mkv", SavePath: "/data"} // already there: a duplicate
	r := request(hash, true, "/ssd")
	addItem(&r, h2)
	job, _ := e.Start(r)
	j := waitJob(t, e, job.ID)
	if j.Items[0].State != StateDone || j.Items[0].Note != NoteNotMovedGroup {
		t.Errorf("first = %+v", j.Items[0])
	}
	if j.Items[1].State != StateFailed || j.Items[1].Code != CodeDuplicate {
		t.Errorf("second = %+v", j.Items[1])
	}
	got, _, _ := dst.Torrent(context.Background(), hash)
	if got.SavePath != "/data" || len(dst.moves) != 0 {
		t.Errorf("files must stay for the torrent left in the source: %+v, moves %v", got, dst.moves)
	}
}

// A busy source that doesn't answer in time is asked again; one that
// removed the torrent although its answer was lost counts as done.
func TestRemovingFromABusySource(t *testing.T) {
	for _, tc := range []struct {
		name         string
		fails        int
		anyway       bool
		wantState    State
		wantCalls    int
		wantInSource bool
	}{
		{"answers the second time", 1, false, StateDone, 2, false},
		{"removed it without answering", 1, true, StateDone, 1, false},
		{"never manages", removeAttempts, false, StateFailed, removeAttempts, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, src, dst, hash := setup(t)
			src.removeFails, src.removesAnyway = tc.fails, tc.anyway
			job, err := e.Start(request(hash, true, ""))
			if err != nil {
				t.Fatal(err)
			}
			it := wait(t, e, job.ID)
			if it.State != tc.wantState {
				t.Fatalf("state %s %s: %s", it.State, it.Code, it.Error)
			}
			if tc.wantState == StateFailed && it.Code != CodeSourceKept {
				t.Errorf("code = %s, want %s", it.Code, CodeSourceKept)
			}
			if src.removeCalls != tc.wantCalls {
				t.Errorf("asked %d times, want %d", src.removeCalls, tc.wantCalls)
			}
			if src.has(hash) != tc.wantInSource || !dst.has(hash) {
				t.Errorf("in source %v (want %v), in target %v", src.has(hash), tc.wantInSource, dst.has(hash))
			}
		})
	}
}
