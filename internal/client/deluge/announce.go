package deluge

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/ungerdas/stim/internal/client"
)

var _ client.Announcer = (*Client)(nil)

// Reannounce is "Update Tracker".
func (c *Client) Reannounce(ctx context.Context, hashes []string) error {
	_, err := c.call(ctx, "core.force_reannounce", hashes)
	return err
}

// Announced reads the tracker Deluge last talked to and what it said:
// "Announce OK" once a tracker took the torrent.
func (c *Client) Announced(ctx context.Context, hash string, match func(string) bool) (bool, string, error) {
	res, err := c.call(ctx, "core.get_torrent_status", hash, []string{"tracker", "tracker_host", "tracker_status", "trackers"})
	if err != nil {
		return false, "", err
	}
	var st struct {
		Tracker       string `json:"tracker"`
		TrackerHost   string `json:"tracker_host"`
		TrackerStatus string `json:"tracker_status"`
		Trackers      []struct {
			URL string `json:"url"`
		} `json:"trackers"`
	}
	if err := json.Unmarshal(res, &st); err != nil {
		return false, "", err
	}
	ours := match(st.Tracker) || match(st.TrackerHost)
	if !ours && st.Tracker == "" {
		// Not announced yet: any of its trackers will do.
		for _, t := range st.Trackers {
			ours = ours || match(t.URL)
		}
	}
	if ours && strings.HasPrefix(st.TrackerStatus, "Announce OK") {
		return true, "", nil
	}
	msg := strings.TrimSpace(strings.TrimPrefix(st.TrackerStatus, "Error:"))
	return false, msg, nil
}
