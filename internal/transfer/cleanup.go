package transfer

import (
	"context"
	"fmt"
	"path"
	"slices"
	"sort"
	"strings"

	"github.com/ungerdas/stim/internal/client"
	"github.com/ungerdas/stim/internal/remotefiles"
	"github.com/ungerdas/stim/internal/store"
	"github.com/ungerdas/stim/internal/torrentfile"
)

// Why old files left behind by a move to a new folder were not removed.
const (
	OldDiffer    = "differ"    // not the same size as the new files
	OldShared    = "shared"    // other torrents use them
	OldLinked    = "linked"    // a symbolic link on the server points into them
	OldUnchecked = "unchecked" // Stim could not check (see NoteDetail)
)

// leftBehind tidies up after the target client moved a torrent's files from
// oldSave to newPath on the same server. A client that finds a file already
// in the new folder keeps that one and leaves the old file where it was
// (Deluge, through libtorrent): with the same release on several trackers
// moved one by one, each later copy stays behind. Stim removes such old
// files when it can vouch that nothing needs them: each is as big as its new
// counterpart, no torrent in any client on the server is saved there, and no
// symbolic link on the server points into them. Otherwise it says why they
// stay. Without SSH to the server it can't look, and says nothing.
func (e *Engine) leftBehind(ctx context.Context, job *Job, i int, srcInst store.Instance, oldSave string, layout *torrentfile.Layout, newPath string) {
	if layout == nil || len(layout.Files) == 0 || oldSave == "" || path.Clean(oldSave) == path.Clean(newPath) {
		return
	}
	_, inst, ok := e.clients.Lookup(job.TargetID)
	if !ok || sshReady(inst, true) != nil {
		return
	}
	s, err := remotefiles.Open(ctx, inst.SSHConfig(), true)
	if err != nil {
		return
	}
	defer s.Close()

	oldRoot := path.Join(oldSave, layout.Name)
	var left, counterparts []string
	differ := false
	for k, rel := range layout.RelPaths() {
		oldp := path.Join(oldSave, rel)
		n, err := s.Size(oldp)
		if err != nil {
			if !remotefiles.IsNotExist(err) {
				differ = true // something else than the file is there
			}
			continue
		}
		newp := path.Join(newPath, rel)
		left, counterparts = append(left, oldp), append(counterparts, newp)
		if m, err := s.Size(newp); err != nil || m != n || n != layout.Files[k].Length {
			differ = true
		}
	}
	if len(left) == 0 {
		return // the client moved everything
	}
	kept := func(why string, shared int, detail string) {
		e.update(job, i, func(it *Item) {
			it.Note, it.OldPath, it.OldWhy, it.Shared, it.NoteDetail = NoteOldKept, oldRoot, why, shared, detail
		})
	}
	if differ {
		kept(OldDiffer, 0, "")
		return
	}
	// An old path and its new one may be the very same file: the new folder
	// reached through a link or a bind mount. Then nothing is left behind,
	// and removing "the old one" would remove the torrent's data.
	ids, err := s.Identities(ctx, append(append([]string{}, left...), counterparts...))
	if err != nil {
		kept(OldUnchecked, 0, err.Error())
		return
	}
	for k := range left {
		if ids[k] == "" || ids[k] == ids[len(left)+k] {
			return
		}
	}

	// Who else is on the server: a torrent saved there keeps the files, and
	// the folders torrents are saved in are where to look for links.
	all, err := e.serverTorrents(ctx, srcInst, job.TargetID)
	if err != nil {
		kept(OldUnchecked, 0, err.Error())
		return
	}
	users := 0
	var dirs []string
	for _, t := range all {
		if t.SavePath == "" {
			continue
		}
		dirs = append(dirs, t.SavePath)
		if overlaps(path.Join(t.SavePath, t.Name), oldRoot) {
			users++
		}
	}
	if users > 0 {
		kept(OldShared, users, "")
		return
	}
	home, _ := s.Home()
	links, err := s.Symlinks(ctx, remotefiles.LinkDirs(home, dirs))
	if err != nil {
		kept(OldUnchecked, 0, err.Error())
		return
	}
	inUse := func(alias string) bool {
		for _, t := range all {
			if t.SavePath != "" && overlaps(path.Join(t.SavePath, t.Name), alias) {
				return true
			}
		}
		return false
	}
	if remotefiles.LinkedInto(oldRoot, links, inUse) {
		kept(OldLinked, 0, "")
		return
	}

	for _, p := range left {
		if err := s.Remove(p); err != nil && !remotefiles.IsNotExist(err) {
			kept(OldUnchecked, 0, fmt.Sprintf("removing %s: %v", p, err))
			return
		}
	}
	// Then the folders the torrent's files were in, deepest first, as long
	// as they are empty: anything else in them stays.
	dirSet := map[string]bool{}
	for _, rel := range layout.RelPaths() {
		for d := path.Dir(path.Join(oldSave, rel)); d != path.Clean(oldSave) && strings.HasPrefix(d, oldSave+"/"); d = path.Dir(d) {
			dirSet[d] = true
		}
	}
	emptied := make([]string, 0, len(dirSet))
	for d := range dirSet {
		emptied = append(emptied, d)
	}
	sort.Slice(emptied, func(a, b int) bool { return strings.Count(emptied[a], "/") > strings.Count(emptied[b], "/") })
	for _, d := range emptied {
		_ = s.RemoveDir(d)
	}
	stays, _ := s.Exists(oldRoot)
	e.update(job, i, func(it *Item) {
		it.Note, it.OldPath, it.OldWhy = NoteOldRemoved, oldRoot, ""
		if stays {
			it.OldWhy = "folder-stays" // the folder holds files that aren't the torrent's
		}
	})
}

// serverTorrents lists the torrents of every client on srcInst's server,
// and of the clients named in also whatever server they report.
func (e *Engine) serverTorrents(ctx context.Context, srcInst store.Instance, also ...string) ([]client.Torrent, error) {
	ids := append([]string{srcInst.ID}, also...)
	if l, ok := e.clients.(lister); ok {
		server := srcInst.Server()
		for _, in := range l.Instances() {
			if server != "" && in.Server() == server && !slices.Contains(ids, in.ID) {
				ids = append(ids, in.ID)
			}
		}
	}
	var all []client.Torrent
	for _, id := range ids {
		c, inst, ok := e.clients.Lookup(id)
		if !ok {
			continue
		}
		var list []client.Torrent
		err := e.call(ctx, func(ctx context.Context) error {
			var err error
			list, err = c.Torrents(ctx)
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("%s: %w", inst.Name, err)
		}
		all = append(all, list...)
	}
	return all, nil
}
