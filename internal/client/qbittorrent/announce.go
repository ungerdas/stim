package qbittorrent

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/ungerdas/stim/internal/client"
)

var _ client.Announcer = (*Client)(nil)

// Reannounce is "Force reannounce".
func (c *Client) Reannounce(ctx context.Context, hashes []string) error {
	return c.post(ctx, "reannounce", url.Values{"hashes": {strings.Join(hashes, "|")}})
}

// Announced looks at the torrent's trackers: status 2 is "Working".
func (c *Client) Announced(ctx context.Context, hash string, match func(string) bool) (bool, string, error) {
	body, err := c.get(ctx, "/api/v2/torrents/trackers?hash="+url.QueryEscape(hash))
	if err != nil {
		return false, "", err
	}
	var trackers []apiTracker
	if err := json.Unmarshal(body, &trackers); err != nil {
		return false, "", errNotQBittorrent
	}
	var msgs []string
	for _, tr := range trackers {
		if !match(tr.URL) {
			continue
		}
		if tr.Status == 2 {
			return true, "", nil
		}
		if tr.Msg != "" {
			msgs = append(msgs, tr.Msg)
		}
		for _, ep := range tr.Endpoints {
			if ep.Status == 2 {
				return true, "", nil
			}
			if ep.Msg != "" {
				msgs = append(msgs, ep.Msg)
			}
		}
	}
	return false, strings.Join(dedupe(msgs), "; "), nil
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
