package remotefiles

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// Stat describes p, following links.
func (s *Session) Stat(p string) (os.FileInfo, error) { return s.s.sftp.Stat(p) }

// findOutputLimit caps what FindNamed reads.
const findOutputLimit = 1 << 20

// FindNamed looks under dir, at most maxDepth levels down, for files and
// folders called name, and returns up to limit of them. It runs find over
// SSH; a server that allows no commands gives an error. Folders that can't
// be read are passed over.
func (s *Session) FindNamed(ctx context.Context, dir, name string, maxDepth, limit int) ([]string, error) {
	sess, err := s.s.ssh.NewSession()
	if err != nil {
		return nil, fmt.Errorf("the server allows no commands: %w", err)
	}
	cmd := fmt.Sprintf("find %s -maxdepth %d -name %s -print0 2>/dev/null; exit 0",
		shellQuote(dir), maxDepth, shellQuote(globEscape(name)))
	data, err := runCtx(ctx, sess, cmd)
	if err != nil {
		return nil, err
	}
	if len(data) > findOutputLimit {
		data = data[:findOutputLimit]
	}
	var out []string
	for _, p := range strings.Split(string(data), "\x00") {
		if p != "" && len(out) < limit {
			out = append(out, p)
		}
	}
	return out, nil
}

// globEscape makes name match only itself as a find -name pattern.
func globEscape(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch r {
		case '\\', '*', '?', '[', ']':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
