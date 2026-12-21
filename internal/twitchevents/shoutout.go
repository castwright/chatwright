package twitchevents

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/castwright/chatwright/internal/app"
)

// Shoutouts received and charity donations (#110 step 9).

// shoutout is channel.shoutout.receive v1: another channel gave yours a
// shoutout. Twitch doesn't send it every time (not when the shoutout isn't
// posted to the activity feed). A Chatwright kind, not forwarded.
func (c *Client) shoutout(w want, id string, raw json.RawMessage) {
	var e struct {
		UserID    string `json:"from_broadcaster_user_id"`
		UserLogin string `json:"from_broadcaster_user_login"`
		UserName  string `json:"from_broadcaster_user_name"`
		Viewers   int64  `json:"viewer_count"`
		StartedAt string `json:"started_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("shoutout event: " + err.Error())
		return
	}
	u := eventUser{UserID: e.UserID, UserLogin: e.UserLogin, UserName: e.UserName}
	a := u.author()
	text := fmt.Sprintf("Shoutout from %s!", a.Name)
	if e.Viewers > 0 {
		text = fmt.Sprintf("Shoutout from %s to %s!", a.Name, plural(e.Viewers, "viewer"))
	}
	c.publish(w, "tw:es:"+id, a, text, app.Event{
		PlatformID: id, At: c.at(e.StartedAt), Platform: "twitch", Kind: app.KindShoutout, User: u.user(),
	})
}

// charity is channel.charity_campaign.donate v1: a donation to the
// channel's charity campaign. Castwright knows the kind, so it's forwarded
// with its amount. Twitch gives no time, so the line has the time it came.
func (c *Client) charity(w want, id string, raw json.RawMessage) {
	var e struct {
		eventUser
		Charity string `json:"charity_name"`
		Amount  struct {
			Value    int64  `json:"value"`
			Places   int64  `json:"decimal_places"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("charity event: " + err.Error())
		return
	}
	a := e.author()
	ev := app.Event{PlatformID: id, At: c.at(""), Platform: "twitch", Kind: app.KindCharity, User: e.user()}
	text := fmt.Sprintf("%s donated to %s", a.Name, e.Charity)
	cur := strings.ToUpper(e.Amount.Currency)
	if m, shown, ok := charityAmount(e.Amount.Value, e.Amount.Places, cur); ok {
		ev.Amount = m
		text = fmt.Sprintf("%s donated %s %s to %s", a.Name, shown, cur, e.Charity)
		if cur == "USD" {
			cents := m.Micros / 10000
			ev.UsdCents = &cents
		}
	}
	if e.Charity == "" {
		text = strings.TrimSuffix(text, " to ")
	}
	c.publish(w, "tw:es:"+id, a, text, ev)
}

// charityAmount turns Twitch's minor units (value, decimal_places) into
// micros and the number as written ("5.00"). Not ok for anything it can't
// hold exactly: negative, more than six places, too big.
func charityAmount(value, places int64, cur string) (app.MoneyAmount, string, bool) {
	if value < 0 || places < 0 || places > 6 || len(cur) != 3 {
		return app.MoneyAmount{}, "", false
	}
	scale := uint64(math.Pow10(int(6 - places)))
	if uint64(value) > math.MaxUint64/scale {
		return app.MoneyAmount{}, "", false
	}
	shown := fmt.Sprint(value)
	if places > 0 {
		div := int64(math.Pow10(int(places)))
		shown = fmt.Sprintf("%d.%0*d", value/div, places, value%div)
	}
	return app.MoneyAmount{Micros: uint64(value) * scale, Currency: cur}, shown, true
}
