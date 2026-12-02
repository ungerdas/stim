// Package tl uploads to TorrentLeech through its upload API, as devine
// upload does. The API is for full uploaders only; the key is the torrent
// passkey, which also goes into the announce URLs.
package tl

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// BaseURL is TorrentLeech's address.
const BaseURL = "https://www.torrentleech.org"

// Source is what a torrent for TorrentLeech carries in info.source.
const Source = "TorrentLeech.org"

// hosts are in TorrentLeech's tracker addresses, and nowhere else.
var hosts = []string{"torrentleech", "tleechreload"}

// IsTracker tells whether a tracker URL or host is TorrentLeech's.
func IsTracker(s string) bool {
	s = strings.ToLower(s)
	for _, h := range hosts {
		if strings.Contains(s, h) {
			return true
		}
	}
	return false
}

// Trackers are the announce URLs of a torrent on TorrentLeech, with the
// passkey, in devine's order.
func Trackers(passkey string) []string {
	return []string{
		"https://tracker.tleechreload.org/a/" + passkey + "/announce",
		"https://tracker.torrentleech.org/a/" + passkey + "/announce",
	}
}

// Page is where an uploaded torrent is on the site.
func Page(id string) string { return BaseURL + "/torrent/" + id }

var (
	// ErrAuth means TorrentLeech refused the passkey ("Invalid announce
	// key"): a wrong key, or an account without the upload API, such as a
	// Trial Uploader's.
	ErrAuth = errors.New("TorrentLeech refused the passkey")
	// ErrBlocked means Cloudflare in front of the site stopped the request.
	ErrBlocked = errors.New("Cloudflare in front of TorrentLeech stopped the request")
)

// Refused is TorrentLeech's own answer to an upload it didn't take.
type Refused struct{ Message string }

func (r *Refused) Error() string { return "TorrentLeech refused the upload: " + r.Message }

// Client uploads with one passkey. The passkey never leaves Stim, other than
// to TorrentLeech.
type Client struct {
	base    string
	passkey string
	http    *http.Client
}

// New makes a client for base (BaseURL outside tests).
func New(base, passkey string) *Client {
	return &Client{
		base:    strings.TrimRight(base, "/"),
		passkey: passkey,
		http:    &http.Client{Timeout: 5 * time.Minute},
	}
}

// Upload is what goes to TorrentLeech: devine sends the same.
type Upload struct {
	Category    int
	IMDB        string // "tt…", films only
	Torrent     []byte
	TorrentName string
	NFO         []byte
	NFOName     string
}

var digits = regexp.MustCompile(`^\d+$`)

// Upload sends a torrent and returns its ID on the site.
func (c *Client) Upload(ctx context.Context, u Upload) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("announcekey", c.passkey)
	_ = w.WriteField("category", strconv.Itoa(u.Category))
	// Own releases are never scene ("Is NonScene" on the upload form).
	_ = w.WriteField("nonscene", "on")
	if u.IMDB != "" {
		_ = w.WriteField("imdb", u.IMDB)
	}
	part, err := w.CreateFormFile("torrent", u.TorrentName)
	if err != nil {
		return "", err
	}
	_, _ = part.Write(u.Torrent)
	if len(u.NFO) > 0 {
		part, err := w.CreateFormFile("nfo", u.NFOName)
		if err != nil {
			return "", err
		}
		_, _ = part.Write(u.NFO)
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/torrents/upload/apiupload", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("User-Agent", "Stim")
	resp, err := c.http.Do(req)
	if err != nil {
		// net/http's errors carry the URL, which holds no secret.
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	text := strings.Join(strings.Fields(string(raw)), " ")
	if resp.StatusCode == http.StatusOK && digits.MatchString(text) {
		return text, nil
	}
	if blocked(resp.StatusCode, text) {
		return "", ErrBlocked
	}
	msg := c.scrub(text)
	if len(msg) > 300 {
		msg = msg[:300] + "…"
	}
	if strings.Contains(strings.ToLower(msg), "announce key") {
		return "", fmt.Errorf("%w: %s", ErrAuth, msg)
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	return "", &Refused{Message: msg}
}

// scrub keeps the passkey out of a message from the site.
func (c *Client) scrub(s string) string {
	if len(c.passkey) >= 8 {
		s = strings.ReplaceAll(s, c.passkey, "***")
	}
	return s
}

// blocked tells a Cloudflare page from an answer of the site's own.
func blocked(status int, text string) bool {
	t := strings.ToLower(text)
	if len(t) > 4000 {
		t = t[:4000]
	}
	return (status == http.StatusForbidden || status == http.StatusServiceUnavailable) &&
		(strings.Contains(t, "cloudflare") || strings.Contains(t, "just a moment") || strings.Contains(t, "cf-chl"))
}
