// Package mediainfo makes MediaInfo reports of files on another server.
//
// MediaInfo reads only the parts of a file it needs (the start, and the end
// of a Matroska file), but it wants a file or a URL. Stim gives it a URL on
// a web server of its own, on the loopback interface, that answers each
// range by reading that range over SFTP. The report is the same as running
// MediaInfo on the server, and works with SFTP-only accounts.
package mediainfo

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Binary is the mediainfo command.
var Binary = "mediainfo"

// timeout is how long MediaInfo may take, reading over SFTP.
const timeout = 5 * time.Minute

// ErrMissing means the mediainfo command isn't installed.
var ErrMissing = errors.New("the mediainfo command is not installed")

// Report runs MediaInfo on a file read through r (size bytes long) and
// returns its text report with "Complete name" set to name alone, as
// devine does: no path or URL.
func Report(ctx context.Context, r io.ReaderAt, size int64, name string) (string, error) {
	bin, err := exec.LookPath(Binary)
	if err != nil {
		return "", ErrMissing
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	tok := make([]byte, 16)
	_, _ = rand.Read(tok)
	p := "/" + hex.EncodeToString(tok) + "/" + url.PathEscape(name)
	srv := &http.Server{
		Handler:           rangeHandler(p, r, size),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, bin, "http://"+ln.Addr().String()+p)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return "", fmt.Errorf("mediainfo took too long: %w", ctx.Err())
		}
		return "", fmt.Errorf("mediainfo failed: %v %s", err, strings.TrimSpace(stderr.String()))
	}
	report := strings.TrimRight(string(out), "\r\n")
	if !strings.Contains(report, "General") {
		return "", errors.New("mediainfo could not read the file")
	}
	return completeName.ReplaceAllString(report, "${1}"+strings.ReplaceAll(name, "$", "$$")), nil
}

var completeName = regexp.MustCompile(`(?m)^(Complete name\s*:\s*).*$`)

// rangeHandler serves one file, by ranges.
func rangeHandler(path string, r io.ReaderAt, size int64) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.EscapedPath() != path && req.URL.Path != mustUnescape(path) {
			http.NotFound(w, req)
			return
		}
		start, end := int64(0), size-1
		status := http.StatusOK
		if h := req.Header.Get("Range"); h != "" {
			s, e, ok := parseRange(h, size)
			if !ok {
				w.Header().Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
				http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
				return
			}
			start, end, status = s, e, http.StatusPartialContent
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(status)
		if req.Method == http.MethodHead || size == 0 {
			return
		}
		serve(req.Context(), w, r, start, end)
	})
}

// chunk is how much of the file is read at a time. Over SFTP every read is
// a round trip to the server, and a big one goes out as many requests at
// once; MediaInfo may want a few hundred MB of a big film.
const chunk = 4 << 20

// serve writes bytes start to end of r to w, reading the next chunks while
// writing. It stops when MediaInfo hangs up, which it does once it has what
// it wants.
func serve(ctx context.Context, w io.Writer, r io.ReaderAt, start, end int64) {
	type piece struct {
		b   []byte
		err error
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	pieces := make(chan piece, 2)
	go func() {
		defer close(pieces)
		for off := start; off <= end; {
			b := make([]byte, min(int64(chunk), end-off+1))
			n, err := r.ReadAt(b, off)
			if err == io.EOF && n == len(b) {
				err = nil
			}
			select {
			case pieces <- piece{b[:n], err}:
			case <-ctx.Done():
				return
			}
			if err != nil || n == 0 {
				return
			}
			off += int64(n)
		}
	}()
	for p := range pieces {
		if len(p.b) > 0 {
			if _, err := w.Write(p.b); err != nil {
				return
			}
		}
		if p.err != nil {
			return
		}
	}
}

func mustUnescape(p string) string {
	s, err := url.PathUnescape(p)
	if err != nil {
		return p
	}
	return s
}

// parseRange reads one "bytes=" range.
func parseRange(h string, size int64) (int64, int64, bool) {
	spec, ok := strings.CutPrefix(strings.TrimSpace(h), "bytes=")
	if !ok || strings.Contains(spec, ",") {
		return 0, 0, false
	}
	a, b, ok := strings.Cut(spec, "-")
	if !ok {
		return 0, 0, false
	}
	if a == "" { // the last b bytes
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false
		}
		return max(0, size-n), size - 1, true
	}
	start, err := strconv.ParseInt(a, 10, 64)
	if err != nil || start < 0 || start >= size {
		return 0, 0, false
	}
	end := size - 1
	if b != "" {
		e, err := strconv.ParseInt(b, 10, 64)
		if err != nil || e < start {
			return 0, 0, false
		}
		end = min(e, size-1)
	}
	return start, end, true
}

var (
	sectionRe = regexp.MustCompile(`(?m)^(General|Video|Audio|Text|Menu|Image|Other)(?: #\d+)?\s*$`)
	widthRe   = regexp.MustCompile(`(?m)^Width\s*:\s*([\d ]+)pixels`)
	heightRe  = regexp.MustCompile(`(?m)^Height\s*:\s*([\d ]+)pixels`)
	scanRe    = regexp.MustCompile(`(?m)^Scan type\s*:\s*(.+)$`)
)

// Video reads the first video track's size from a report, and whether it
// is interlaced; zeros when there is no video.
func Video(report string) (width, height int, interlaced bool) {
	idx := sectionRe.FindAllStringSubmatchIndex(report, -1)
	for k, m := range idx {
		if report[m[2]:m[3]] != "Video" {
			continue
		}
		end := len(report)
		if k+1 < len(idx) {
			end = idx[k+1][0]
		}
		sec := report[m[1]:end]
		num := func(re *regexp.Regexp) int {
			if mm := re.FindStringSubmatch(sec); mm != nil {
				n, _ := strconv.Atoi(strings.ReplaceAll(strings.TrimSpace(mm[1]), " ", ""))
				return n
			}
			return 0
		}
		width, height = num(widthRe), num(heightRe)
		if mm := scanRe.FindStringSubmatch(sec); mm != nil {
			interlaced = strings.Contains(strings.ToLower(mm[1]), "interlaced")
		}
		return width, height, interlaced
	}
	return 0, 0, false
}

// AudioLanguage is the language of the first audio track in a report, as
// MediaInfo writes it ("English", "Norwegian"), or "" when the track has
// none or there is no audio.
func AudioLanguage(report string) string {
	inAudio := false
	for _, line := range strings.Split(report, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			if inAudio {
				return "" // the first audio section ended
			}
			continue
		}
		key, value, isField := strings.Cut(line, ":")
		if !isField {
			// A section heading: "Audio", "Audio #1", "Text #2" …
			if inAudio {
				return ""
			}
			h := strings.TrimSpace(line)
			inAudio = h == "Audio" || strings.HasPrefix(h, "Audio #")
			continue
		}
		if inAudio && strings.TrimSpace(key) == "Language" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// English tells whether a language MediaInfo gave is English.
func English(lang string) bool { return strings.HasPrefix(strings.ToLower(lang), "en") }
