package mediainfo

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// countingReader counts how much MediaInfo asked for, and in how many
// reads; each read can take as long as a round trip to a server.
type countingReader struct {
	r     *os.File
	read  atomic.Int64
	calls atomic.Int64
	delay time.Duration
}

func (c *countingReader) ReadAt(p []byte, off int64) (int, error) {
	time.Sleep(c.delay)
	n, err := c.r.ReadAt(p, off)
	c.read.Add(int64(n))
	c.calls.Add(1)
	return n, err
}

func TestReport(t *testing.T) {
	if _, err := exec.LookPath(Binary); err != nil {
		t.Skip("mediainfo is not installed")
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	dir := t.TempDir()
	name := "Show.S01E01.NORWEGiAN.1080p.TV2.WEB-DL.H.264-NORViNE.mkv"
	file := filepath.Join(dir, name)
	cmd := exec.Command("ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=25",
		"-f", "lavfi", "-i", "sine=sample_rate=48000", "-t", "20", "-c:v", "libx264", "-preset", "ultrafast",
		"-c:a", "aac", "-metadata:s:a:0", "language=nor", file)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("ffmpeg could not make a test file: %v %s", err, out)
	}
	local, err := exec.Command(Binary, file).Output()
	if err != nil {
		t.Fatal(err)
	}

	f, _ := os.Open(file)
	defer f.Close()
	fi, _ := f.Stat()
	cr := &countingReader{r: f}
	report, err := Report(context.Background(), cr, fi.Size(), name)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimRight(string(local), "\n")
	want = completeName.ReplaceAllString(want, "${1}"+name)
	if report != want {
		t.Errorf("report differs from mediainfo on the file:\n%s\n---\n%s", report, want)
	}
	if !strings.Contains(report, "Complete name                            : "+name) {
		t.Errorf("complete name not just the file name:\n%s", report)
	}
	w, h, il := Video(report)
	if w != 1920 || h != 1080 || il {
		t.Errorf("video %dx%d interlaced=%v", w, h, il)
	}
	t.Logf("read %d of %d bytes in %d reads", cr.read.Load(), fi.Size(), cr.calls.Load())

	// Far from the server, every read is a round trip: reads must be big.
	slow := &countingReader{r: f, delay: 30 * time.Millisecond}
	start := time.Now()
	if _, err := Report(context.Background(), slow, fi.Size(), name); err != nil {
		t.Fatal(err)
	}
	t.Logf("30 ms a read: %d reads, %s", slow.calls.Load(), time.Since(start).Round(time.Millisecond))
	if n := slow.calls.Load(); n > 40 {
		t.Errorf("%d reads of the file; each is a round trip over SFTP", n)
	}
}

func TestParseRange(t *testing.T) {
	for _, tc := range []struct {
		h          string
		start, end int64
		ok         bool
	}{
		{"bytes=0-99", 0, 99, true},
		{"bytes=900-", 900, 999, true},
		{"bytes=-100", 900, 999, true},
		{"bytes=950-2000", 950, 999, true},
		{"bytes=1000-", 0, 0, false},
		{"bytes=5-1", 0, 0, false},
		{"bytes=0-1,5-6", 0, 0, false},
		{"items=0-1", 0, 0, false},
	} {
		s, e, ok := parseRange(tc.h, 1000)
		if ok != tc.ok || (ok && (s != tc.start || e != tc.end)) {
			t.Errorf("%s: %d-%d %v", tc.h, s, e, ok)
		}
	}
}

func TestVideo(t *testing.T) {
	r := "General\nFormat : Matroska\n\nVideo\nWidth                                    : 3 840 pixels\nHeight                                   : 1 608 pixels\nScan type                                : Progressive\n\nAudio\nWidth : 2 pixels\n"
	if w, h, il := Video(r); w != 3840 || h != 1608 || il {
		t.Errorf("%d %d %v", w, h, il)
	}
	if w, _, _ := Video("General\n"); w != 0 {
		t.Error("no video")
	}
	_ = bytes.MinRead
}

func TestAudioLanguage(t *testing.T) {
	report := "General\nComplete name : a.mkv\nFormat : Matroska\n\nVideo\nID : 1\nLanguage : English\n\n" +
		"Audio #1\nID : 2\nFormat : E-AC-3\nLanguage : Norwegian Bokmal\nDefault : Yes\n\n" +
		"Audio #2\nID : 3\nLanguage : English\n\nText #1\nLanguage : Norwegian\n"
	if got := AudioLanguage(report); got != "Norwegian Bokmal" || English(got) {
		t.Errorf("got %q", got)
	}
	if got := AudioLanguage(strings.ReplaceAll(report, "\n", "\r\n")); got != "Norwegian Bokmal" {
		t.Errorf("CRLF: %q", got)
	}
	if got := AudioLanguage("General\nFormat : Matroska\n\nAudio\nID : 2\nLanguage : English\n"); !English(got) {
		t.Errorf("single audio: %q", got)
	}
	if got := AudioLanguage("General\nFormat : x\n\nAudio\nID : 2\n\nText\nLanguage : English\n"); got != "" {
		t.Errorf("no language: %q", got)
	}
	if got := AudioLanguage("General\nFormat : x\n\nVideo\nLanguage : English\n"); got != "" {
		t.Errorf("no audio: %q", got)
	}
}
