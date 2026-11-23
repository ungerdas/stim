package remotefiles

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sort"
	"strings"
)

// symlinksOutputLimit caps what Symlinks reads: far more than any seedbox
// has, small enough to never exhaust memory.
const symlinksOutputLimit = 256 << 20

// Symlinks lists the symbolic links under dirs on the server, each with
// where it points, made absolute and cleaned. It runs GNU find over SSH: one
// command, where walking every folder over SFTP would take thousands of
// requests. A server that allows no commands, or whose find can't print link
// targets, gives an error rather than an empty answer, so a caller never
// mistakes "could not look" for "no links". Folders that don't exist or
// can't be read are passed over.
func (s *Session) Symlinks(ctx context.Context, dirs []string) (map[string]string, error) {
	links := map[string]string{}
	if len(dirs) == 0 {
		return links, nil
	}
	sess, err := s.s.ssh.NewSession()
	if err != nil {
		return nil, fmt.Errorf("the server allows no commands: %w", err)
	}
	defer sess.Close()

	var cmd strings.Builder
	// The first find proves that -printf works before its silence is trusted.
	cmd.WriteString(`find -P / -maxdepth 0 -printf 'stim-ok\0' && find -P`)
	for _, d := range dirs {
		cmd.WriteString(" " + shellQuote(d))
	}
	cmd.WriteString(` -type l -printf '%p\0%l\0' 2>/dev/null; exit 0`)

	out, err := sess.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := sess.Start(cmd.String()); err != nil {
		return nil, fmt.Errorf("the server allows no commands: %w", err)
	}
	finished := make(chan struct{})
	defer close(finished)
	go func() {
		select {
		case <-ctx.Done():
			sess.Close()
		case <-finished:
		}
	}()
	data, err := io.ReadAll(io.LimitReader(out, symlinksOutputLimit+1))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err != nil {
		return nil, err
	}
	if len(data) > symlinksOutputLimit {
		return nil, errors.New("too many symbolic links to list")
	}
	_ = sess.Wait()

	fields := strings.Split(string(data), "\x00")
	if fields[0] != "stim-ok" {
		return nil, errors.New("find on the server cannot list link targets (GNU find is needed)")
	}
	fields = fields[1:]
	for i := 0; i+1 < len(fields); i += 2 {
		link, target := fields[i], fields[i+1]
		if link == "" {
			continue
		}
		if !path.IsAbs(target) {
			target = path.Join(path.Dir(link), target)
		}
		links[path.Clean(link)] = path.Clean(target)
	}
	return links, nil
}

// shellQuote quotes s for a POSIX shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// LinkedInto reports whether anything in links reaches p: a link pointing at
// p or into it, or a link to a folder above p through which p has another
// name that inUse says is in use. Links inside p itself don't count; they go
// with it.
func LinkedInto(p string, links map[string]string, inUse func(alias string) bool) bool {
	for link, target := range links {
		if link == p || strings.HasPrefix(link, p+"/") {
			continue
		}
		switch {
		case target == p || strings.HasPrefix(target, p+"/"):
			return true
		case strings.HasPrefix(p, target+"/"):
			if inUse != nil && inUse(link+strings.TrimPrefix(p, target)) {
				return true
			}
		}
	}
	return false
}

// LinkDirs picks the folders to look for symbolic links in: the home folder
// and the given folders (where torrents are saved), without any inside
// another and without "/" or a top-level folder such as "/home", which would
// mean walking far more than the downloads.
func LinkDirs(home string, dirs []string) []string {
	all := make([]string, 0, len(dirs)+1)
	if home != "" {
		all = append(all, path.Clean(home))
	}
	for _, d := range dirs {
		if path.IsAbs(d) {
			all = append(all, path.Clean(d))
		}
	}
	sort.Strings(all)
	var out []string
	for _, d := range all {
		if strings.Count(d, "/") < 2 {
			continue
		}
		if n := len(out); n > 0 && (d == out[n-1] || strings.HasPrefix(d, out[n-1]+"/")) {
			continue
		}
		out = append(out, d)
	}
	return out
}

// identityBatch is how many paths one stat command gets.
const identityBatch = 200

// Identities tells, for each path, which file it is on the server: device and
// inode as "dev:ino", following links, or "" when it isn't there. Two paths
// with the same identity are one file, also through a linked folder or a
// bind mount, which comparing paths can't see. It runs stat over SSH, so a
// server that allows no commands gives an error.
func (s *Session) Identities(ctx context.Context, paths []string) ([]string, error) {
	out := make([]string, 0, len(paths))
	for start := 0; start < len(paths); start += identityBatch {
		end := min(start+identityBatch, len(paths))
		batch := paths[start:end]
		var cmd strings.Builder
		cmd.WriteString("for f in")
		for _, p := range batch {
			cmd.WriteString(" " + shellQuote(p))
		}
		cmd.WriteString(`; do stat -L -c 'id:%d:%i' -- "$f" 2>/dev/null || echo none; done`)
		sess, err := s.s.ssh.NewSession()
		if err != nil {
			return nil, fmt.Errorf("the server allows no commands: %w", err)
		}
		data, err := runCtx(ctx, sess, cmd.String())
		sess.Close()
		if err != nil {
			return nil, err
		}
		lines := strings.Split(strings.TrimRight(string(data), "\n"), "\n")
		if len(lines) != len(batch) {
			return nil, fmt.Errorf("stat on the server answered %d lines for %d paths", len(lines), len(batch))
		}
		for _, l := range lines {
			switch {
			case l == "none":
				out = append(out, "")
			case strings.HasPrefix(l, "id:"):
				out = append(out, strings.TrimPrefix(l, "id:"))
			default:
				return nil, fmt.Errorf("unexpected answer from stat on the server: %q", l)
			}
		}
	}
	return out, nil
}

// runCtx runs cmd in sess and returns its output, giving up when ctx ends.
func runCtx(ctx context.Context, sess interface {
	Output(string) ([]byte, error)
	Close() error
}, cmd string) ([]byte, error) {
	type result struct {
		data []byte
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		data, err := sess.Output(cmd)
		ch <- result{data, err}
	}()
	select {
	case <-ctx.Done():
		sess.Close()
		return nil, ctx.Err()
	case r := <-ch:
		if r.err != nil {
			return nil, fmt.Errorf("the command failed on the server: %w", r.err)
		}
		return r.data, nil
	}
}
