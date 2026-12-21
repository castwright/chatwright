package twitch

import (
	"strconv"
	"strings"
	"time"

	"github.com/castwright/chatwright/internal/app"
)

// lineEvent is a typed event and the chat line that shows it.
type lineEvent struct {
	line string
	ev   app.Event
}

// ircEvents is what a USERNOTICE or a cheering PRIVMSG means as Castwright
// stream events, shaped like the engine's own EventSub mapping so either
// provider gives the same hit list: subs and resubs with their tier and
// rough price, a gift of N subs from the gifter plus a gifted sub for each
// recipient, raids with their viewers, cheers with their bits. Anything
// else, a Shared Chat partner's event or a line too odd to validate, is
// nothing.
func ircEvents(m Line, line string, now time.Time) []lineEvent {
	if shared(m) {
		return nil
	}
	id := m.Tags["id"]
	at := now
	if ms, err := strconv.ParseInt(m.Tags["tmi-sent-ts"], 10, 64); err == nil && ms > 0 {
		at = time.UnixMilli(ms)
	}
	base := app.Event{PlatformID: id, At: app.EventAt(at), Platform: "twitch", User: ircUser(m)}
	text := ""
	if m.Trailing != nil {
		text = *m.Trailing
	}
	plan := m.Tags["msg-param-sub-plan"]
	var out []app.Event
	switch {
	case m.Cmd == "PRIVMSG":
		bits, _ := strconv.ParseUint(m.Tags["bits"], 10, 64)
		if bits == 0 {
			return nil
		}
		ev := base
		ev.Kind = app.KindCheer
		ev.Amount = app.BitsAmount{Bits: bits}
		ev.UsdCents = &bits
		ev.Message = text
		out = append(out, ev)
	case m.Cmd != "USERNOTICE":
		return nil
	default:
		switch m.Tags["msg-id"] {
		case "sub", "resub":
			ev := base
			ev.Kind = app.KindSub
			if m.Tags["msg-id"] == "resub" {
				ev.Kind = app.KindResub
			}
			ev.Amount = app.SubsAmount{Count: 1, Tier: tierName(plan)}
			ev.UsdCents = ptr(tierCents(plan))
			ev.Message = text
			out = append(out, ev)
		case "submysterygift", "anonsubmysterygift":
			n := count(m.Tags["msg-param-mass-gift-count"])
			ev := base
			ev.Kind = app.KindGift
			ev.Amount = app.SubsAmount{Count: n, Tier: tierName(plan)}
			ev.UsdCents = ptr(tierCents(plan) * uint64(n))
			if !ev.User.Anonymous {
				ev.GifterTotal = senderCount(m)
			}
			out = append(out, ev)
		case "subgift", "anonsubgift":
			// One of a mystery gift's recipients (the gift itself came as
			// submysterygift), or a gift to one person, which is both.
			if m.Tags["msg-param-community-gift-id"] == "" {
				ev := base
				ev.Kind = app.KindGift
				ev.Amount = app.SubsAmount{Count: 1, Tier: tierName(plan)}
				ev.UsdCents = ptr(tierCents(plan))
				if !ev.User.Anonymous {
					ev.GifterTotal = senderCount(m)
				}
				out = append(out, ev)
			}
			got := app.Event{
				PlatformID: id + ":to", At: base.At, Platform: "twitch", Kind: app.KindSub,
				User: app.EventUser{
					ID:      m.Tags["msg-param-recipient-id"],
					Login:   strings.ToLower(m.Tags["msg-param-recipient-user-name"]),
					Display: m.Tags["msg-param-recipient-display-name"],
				},
				Amount: app.SubsAmount{Count: 1, Tier: tierName(plan)},
				Gifted: true,
			}
			if got.User.Display == "" {
				got.User.Display = got.User.Login
			}
			if len(out) > 0 {
				got.GiftPlatformID = id
			}
			if id == "" {
				got.PlatformID = ""
			}
			out = append(out, got)
		case "raid":
			n, _ := strconv.ParseUint(m.Tags["msg-param-viewerCount"], 10, 64)
			ev := base
			ev.Kind = app.KindRaid
			if l := m.Tags["msg-param-login"]; l != "" {
				ev.User.Login = strings.ToLower(l)
			}
			if d := m.Tags["msg-param-displayName"]; d != "" {
				ev.User.Display = d
			}
			ev.Amount = app.ViewersAmount{Viewers: n}
			out = append(out, ev)
		}
	}
	var kept []lineEvent
	for _, ev := range out {
		if ev.Validate() == nil {
			kept = append(kept, lineEvent{line, ev})
		}
	}
	return kept
}

// shared is a line from a Shared Chat partner's channel: their event, not
// this channel's.
func shared(m Line) bool {
	src := m.Tags["source-room-id"]
	return src != "" && src != m.Tags["room-id"]
}

// ircUser is who the line is from. Twitch's anonymous gifter and cheerer
// are nobody in particular.
func ircUser(m Line) app.EventUser {
	login := strings.ToLower(m.Tags["login"])
	if login == "ananonymousgifter" || login == "ananonymouscheerer" || strings.HasPrefix(m.Tags["msg-id"], "anon") {
		return app.EventUser{Display: "Anonymous", Anonymous: true}
	}
	if login == "" && m.Prefix != nil && strings.Contains(*m.Prefix, "!") {
		login = strings.ToLower(strings.SplitN(*m.Prefix, "!", 2)[0])
	}
	display := m.Tags["display-name"]
	if display == "" {
		display = login
	}
	return app.EventUser{ID: m.Tags["user-id"], Login: login, Display: display}
}

// tierName is the engine's name for a sub plan: Tier 1, 2 or 3. Prime is a
// Tier 1 sub to EventSub, so it is here too.
func tierName(plan string) string {
	switch plan {
	case "2000":
		return "Tier 2"
	case "3000":
		return "Tier 3"
	}
	return "Tier 1"
}

// tierCents is a sub's rough price, as the engine counts it.
func tierCents(plan string) uint64 {
	switch plan {
	case "2000":
		return 999
	case "3000":
		return 2499
	}
	return 499
}

func count(s string) uint32 {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 0 {
		return 1
	}
	return uint32(n)
}

// senderCount is the gifter's all-time gifts, when Twitch shows it.
func senderCount(m Line) *uint64 {
	n, err := strconv.ParseUint(m.Tags["msg-param-sender-count"], 10, 64)
	if err != nil || n == 0 {
		return nil
	}
	return &n
}

func ptr(n uint64) *uint64 { return &n }
