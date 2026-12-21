package twitchevents

import (
	"encoding/json"
	"fmt"

	"github.com/castwright/chatwright/internal/app"
)

// adBreak is channel.ad_break.begin v1 (#110 step 9): one line when an ad
// break starts, for the streamer. The overlay leaves ad_break out unless its
// URL asks (public/event-lines.js); the dock shows it. Not forwarded to
// Castwright.
func (c *Client) adBreak(w want, id string, raw json.RawMessage) {
	var e struct {
		Duration  int64  `json:"duration_seconds"`
		Automatic bool   `json:"is_automatic"`
		StartedAt string `json:"started_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("ad break event: " + err.Error())
		return
	}
	text := "Ad break: " + adLength(e.Duration)
	if e.Automatic {
		text = "Scheduled ad break: " + adLength(e.Duration)
	}
	c.publish(w, "tw:es:"+id, app.Author{Name: "Ad break", Roles: []string{}}, text, app.Event{
		PlatformID: id, At: c.at(e.StartedAt), Platform: "twitch", Kind: app.KindAdBreak,
	})
}

// adLength is "30 s", "3 min" or "1 min 30 s".
func adLength(sec int64) string {
	switch {
	case sec <= 0:
		return "starting"
	case sec < 60:
		return fmt.Sprintf("%d s", sec)
	case sec%60 == 0:
		return fmt.Sprintf("%d min", sec/60)
	}
	return fmt.Sprintf("%d min %d s", sec/60, sec%60)
}
