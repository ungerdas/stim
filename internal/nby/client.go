package nby

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// BaseURL is NBy's address.
const BaseURL = "https://nordicbytes.org"

// ErrAuth means NBy refused the API key, or the key may not upload.
var ErrAuth = errors.New("NBy refused the API key")

// Client talks to NBy's API with one API key. The key never leaves Stim.
type Client struct {
	base string
	key  string
	http *http.Client
}

// New makes a client for base (BaseURL outside tests).
func New(base, key string) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"),
		key:  key,
		http: &http.Client{
			Timeout: 5 * time.Minute, // an upload carries the .torrent and NFO
			// The download link may redirect; the API key goes in a header,
			// which Go drops on a redirect to another host.
		},
	}
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Stim")
	resp, err := c.http.Do(req)
	if err != nil {
		// Errors from net/http carry the URL, and with it no secrets: the key
		// is in a header.
		return nil, err
	}
	// NBy answers a bad key with 401 and a key without the right access
	// with 403, both as JSON. A 403 page from something in front of NBy (a
	// proxy, a bot check) says nothing about the key.
	isJSON := strings.Contains(resp.Header.Get("Content-Type"), "json")
	if resp.StatusCode == http.StatusUnauthorized || (resp.StatusCode == http.StatusForbidden && isJSON) {
		resp.Body.Close()
		return nil, fmt.Errorf("%w (HTTP %d)", ErrAuth, resp.StatusCode)
	}
	return resp, nil
}

// Check makes sure the key works: GET /api/site answers any valid key.
func (c *Client) Check(ctx context.Context) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/site", nil)
	if err != nil {
		return "", err
	}
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var body struct {
		Success bool `json:"success"`
		Data    struct {
			Name string `json:"name"`
		} `json:"data"`
		Message string `json:"message"`
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("NBy answered HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&body); err != nil {
		return "", fmt.Errorf("NBy gave an answer Stim could not read: %w", err)
	}
	return body.Data.Name, nil
}

// Existing is what NBy already has of a release.
type Existing struct {
	// Same is set when a torrent with exactly this name is there.
	Same bool `json:"same"`
	// Similar are other releases of the same episode, season or film.
	Similar []string `json:"similar,omitempty"`
}

var baseRe = regexp.MustCompile(`(?i)^(.+?\.(?:S\d{1,4}(?:E\d{1,4}(?:-?E\d{1,4})?)?|(?:19|20)\d{2}))\.`)

// Find looks for name on NBy, and for other releases of the same thing, as
// devine does before uploading: by the name up to the season, episode or
// year. Variants of one's own release (another codec from the same group)
// don't count as similar.
func (c *Client) Find(ctx context.Context, name string) (Existing, error) {
	base := name
	if m := baseRe.FindStringSubmatch(name); m != nil {
		base = m[1]
	}
	q := url.Values{"name": {base}, "perPage": {"50"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api/torrents/filter?"+q.Encode(), nil)
	if err != nil {
		return Existing{}, err
	}
	resp, err := c.do(req)
	if err != nil {
		return Existing{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Existing{}, fmt.Errorf("NBy answered HTTP %d", resp.StatusCode)
	}
	var body struct {
		Data []struct {
			Name       string `json:"name"`
			Attributes struct {
				Name string `json:"name"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body); err != nil {
		return Existing{}, fmt.Errorf("NBy gave an answer Stim could not read: %w", err)
	}
	var out Existing
	seen := map[string]bool{}
	for _, t := range body.Data {
		n := strings.TrimSpace(t.Attributes.Name)
		if n == "" {
			n = strings.TrimSpace(t.Name)
		}
		switch {
		case n == "" || seen[strings.ToLower(n)]:
		case strings.EqualFold(n, name):
			out.Same = true
		case strings.HasPrefix(strings.ToLower(n), strings.ToLower(base)+".") && !ownVariant(n, name):
			out.Similar = append(out.Similar, n)
		}
		seen[strings.ToLower(n)] = true
	}
	sort.Strings(out.Similar)
	return out, nil
}

// ownVariant: the same release in another codec or quality from the same
// group ("…H.264-NORViNE" and "…H.265-NORViNE").
func ownVariant(a, b string) bool {
	group := func(n string) string {
		if i := strings.LastIndex(n, "-"); i >= 0 {
			return strings.ToLower(n[i+1:])
		}
		return ""
	}
	return group(a) != "" && group(a) == group(b)
}

// Upload is one torrent for NBy.
type Upload struct {
	Description
	Anonymous   bool
	MediaInfo   string
	Torrent     []byte
	TorrentName string // file name for the .torrent part
	NFO         []byte
	NFOName     string
}

// FieldError is NBy turning an upload down, with its reasons per field.
type FieldError struct {
	Message string
	Fields  map[string][]string
}

func (e *FieldError) Error() string {
	var parts []string
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		parts = append(parts, strings.Join(e.Fields[k], " "))
	}
	if len(parts) == 0 {
		return "NBy refused the upload: " + e.Message
	}
	return "NBy refused the upload: " + strings.Join(parts, " ")
}

// Upload sends a torrent to NBy and returns the link to download NBy's copy
// of it, which carries the passkey: that copy is the one to seed. The
// fields are the ones devine sends; the NFO is shown as the description.
func (c *Client) Upload(ctx context.Context, u Upload) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	field := func(k string, v int) { _ = w.WriteField(k, strconv.Itoa(v)) }
	_ = w.WriteField("name", u.Name)
	field("category_id", u.CategoryID)
	field("type_id", u.TypeID)
	field("resolution_id", u.ResolutionID)
	field("imdb", u.IMDB)
	field("tmdb", u.TMDB)
	field("tvdb", 0)
	field("mal", 0)
	field("igdb", 0)
	anon := 0
	if u.Anonymous {
		anon = 1
	}
	field("anonymous", anon)
	if u.MediaInfo != "" {
		_ = w.WriteField("mediainfo", u.MediaInfo)
	}
	if u.CategoryID == CategoryTV && u.Season != nil {
		field("season_number", *u.Season)
		ep := 0
		if u.Episode != nil {
			ep = *u.Episode
		}
		field("episode_number", ep)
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

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/api/torrents/upload", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out struct {
		Success bool            `json:"success"`
		Data    json.RawMessage `json:"data"`
		Message string          `json:"message"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("NBy answered HTTP %d with something that isn't JSON", resp.StatusCode)
	}
	if !out.Success || resp.StatusCode >= 300 {
		fe := &FieldError{Message: out.Message}
		_ = json.Unmarshal(out.Data, &fe.Fields)
		if fe.Message == "" {
			fe.Message = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", fe
	}
	var link string
	if err := json.Unmarshal(out.Data, &link); err != nil || !strings.HasPrefix(link, "http") {
		return "", errors.New("NBy took the upload but sent no download link")
	}
	return link, nil
}

// Download fetches NBy's copy of an uploaded torrent from the link Upload
// returned.
func (c *Client) Download(ctx context.Context, link string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching the torrent from NBy: %w", stripQuery(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching the torrent from NBy: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if len(data) < 2 || data[0] != 'd' || !bytes.Contains(data[:min(len(data), 4096)], []byte("4:info")) {
		return nil, errors.New("NBy sent something that isn't a .torrent file")
	}
	return data, nil
}

// stripQuery keeps the link's key-bearing parts out of error messages.
func stripQuery(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return fmt.Errorf("%s: %w", ue.Op, ue.Err)
	}
	return err
}

var downloadID = regexp.MustCompile(`/torrent/download/(\d+)\.`)

// Page is where a torrent is on NBy, from the download link NBy gave for
// it; "" when the link doesn't say. The page holds no secret, unlike the
// link.
func Page(base, link string) string {
	m := downloadID.FindStringSubmatch(link)
	if m == nil {
		return ""
	}
	return strings.TrimRight(base, "/") + "/torrents/" + m[1]
}
