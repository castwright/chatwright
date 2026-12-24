package app

import (
	"errors"
	"fmt"
	"time"
	"unicode/utf8"
)

// Event is the typed side of a stream event line: what a machine reads
// while the overlay shows the English "system" text beside it. Its JSON is
// Castwright's StreamEvent (castwright-core stream_events.rs, #214) without
// the fields only the engine sets (id, gift_of, ack, hidden,
// message_removed), so a Castwright adapter (#112) passes it on as is.
// Empty optional fields are left out, as serde's skip_serializing_if does.
type Event struct {
	PlatformID  string    `json:"platform_id,omitempty"` // the platform's own id, for dropping redeliveries
	At          string    `json:"at"`                    // RFC 3339, the platform's time; see EventAt
	Platform    string    `json:"platform"`              // twitch or youtube
	Kind        string    `json:"kind"`                  // one of the Kind constants
	User        EventUser `json:"user"`
	Amount      Amount    `json:"amount,omitempty"`
	Message     string    `json:"message,omitempty"`      // the viewer's own text
	UsdCents    *uint64   `json:"usd_cents,omitempty"`    // a rough value in US cents, for goals and sorting
	GifterTotal *uint64   `json:"gifter_total,omitempty"` // Twitch's cumulative_total, when given
	// Gifted is a sub or membership someone else gave User; GiftPlatformID
	// is the gift's own PlatformID, when it's known.
	Gifted         bool   `json:"gifted,omitempty"`
	GiftPlatformID string `json:"gift_platform_id,omitempty"`
	// Reward is which channel-points reward a redemption was, so a program
	// can act on one and not another.
	Reward *Reward `json:"reward,omitempty"`
	Test   bool    `json:"test,omitempty"` // a fake event: shown, never counted
}

// Reward is a channel-points reward as Twitch names it: Castwright's
// Reward. ID is Twitch's id for a custom reward; built-in rewards have
// none, only a title.
type Reward struct {
	ID    string `json:"id,omitempty"`
	Title string `json:"title,omitempty"`
}

// EventUser is who did it: only these fields, nothing else from a payload.
type EventUser struct {
	ID        string `json:"id,omitempty"`
	Login     string `json:"login,omitempty"`
	Display   string `json:"display"`
	Anonymous bool   `json:"anonymous,omitempty"`
}

// Event kinds Castwright knows (its Kind enum). A kind not listed here is
// Chatwright's own (polls, predictions, ad breaks, shoutouts, later) and
// isn't forwarded; see Forwarded.
const (
	KindFollow          = "follow"
	KindSub             = "sub"
	KindResub           = "resub"
	KindGift            = "gift" // gifted Twitch subs; SubsAmount.Count is how many
	KindCheer           = "cheer"
	KindSuperChat       = "super_chat"
	KindSuperSticker    = "super_sticker"
	KindMember          = "member"
	KindMemberMilestone = "member_milestone"
	KindMemberGift      = "member_gift" // gifted YouTube memberships
	KindRaid            = "raid"
	KindRedemption      = "redemption"
	KindHypeTrain       = "hype_train"
	KindCharity         = "charity"
	KindDonation        = "donation"
)

// Chatwright's own kinds: shown in its overlay and dock, not forwarded.
const (
	KindPoll       = "poll"
	KindPrediction = "prediction"
	KindShoutout   = "shoutout"
	KindAdBreak    = "ad_break"
)

var castwrightKinds = map[string]bool{
	KindFollow: true, KindSub: true, KindResub: true, KindGift: true, KindCheer: true,
	KindSuperChat: true, KindSuperSticker: true, KindMember: true, KindMemberMilestone: true,
	KindMemberGift: true, KindRaid: true, KindRedemption: true, KindHypeTrain: true,
	KindCharity: true, KindDonation: true,
}

// Forwarded says whether Castwright knows the event's kind, so an adapter
// may pass it on. Other kinds stay in Chatwright's own overlay and dock.
func (e Event) Forwarded() bool { return castwrightKinds[e.Kind] }

// Amount is how much, in the unit the kind uses: MoneyAmount, BitsAmount,
// SubsAmount, ViewersAmount or HypeTrainAmount. Like Castwright's untagged
// enum, the JSON says which by its keys alone.
type Amount interface{ amount() }

// MoneyAmount is money in millionths of the currency's unit (YouTube's
// amountMicros), with a three-letter currency code. No conversion.
type MoneyAmount struct {
	Micros   uint64 `json:"micros"`
	Currency string `json:"currency"`
}

// BitsAmount is a cheer's bits.
type BitsAmount struct {
	Bits uint64 `json:"bits"`
}

// SubsAmount is subs, gifts and memberships: how many, and the tier or
// level name if the platform gives one.
type SubsAmount struct {
	Count uint32 `json:"count"`
	Tier  string `json:"tier,omitempty"`
}

// ViewersAmount is a raid's viewers.
type ViewersAmount struct {
	Viewers uint64 `json:"viewers"`
}

// HypeTrainAmount is a hype train: the level reached, its total so far,
// the goal for the next level, and whether it ended.
type HypeTrainAmount struct {
	Level uint32  `json:"level"`
	Total uint64  `json:"total"`
	Goal  *uint64 `json:"goal,omitempty"`
	Ended bool    `json:"ended,omitempty"`
}

func (MoneyAmount) amount()     {}
func (BitsAmount) amount()      {}
func (SubsAmount) amount()      {}
func (ViewersAmount) amount()   {}
func (HypeTrainAmount) amount() {}

// Castwright's limits (MAX_NAME, MAX_MESSAGE, MAX_PLATFORM_ID), in characters.
const (
	MaxEventName       = 100
	MaxEventMessage    = 1000
	MaxEventPlatformID = 200
)

// EventAt is t as an event's time: RFC 3339 in UTC, to the millisecond
// when there is one (Twitch IRC's tmi-sent-ts is milliseconds).
func EventAt(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.999Z07:00")
}

// Validate checks an event the way Castwright's StreamEvent::validate does
// before it accepts one, so a line Chatwright publishes is never one the
// engine refuses: sizes, the time's shape, an amount that fits the kind, a
// currency code. It also wants a platform and a kind, which serde enforces
// there. It says what's wrong.
func (e Event) Validate() error {
	if e.Platform != "twitch" && e.Platform != "youtube" {
		return fmt.Errorf("`platform` must be twitch or youtube, not %q", e.Platform)
	}
	if e.Kind == "" {
		return errors.New("`kind` is empty")
	}
	for _, f := range []struct {
		what, s string
		max     int
	}{
		{"user.id", e.User.ID, MaxEventName},
		{"user.login", e.User.Login, MaxEventName},
		{"user.display", e.User.Display, MaxEventName},
		{"message", e.Message, MaxEventMessage},
		{"platform_id", e.PlatformID, MaxEventPlatformID},
		{"reward.id", e.rewardPart(func(r *Reward) string { return r.ID }), MaxEventPlatformID},
		{"reward.title", e.rewardPart(func(r *Reward) string { return r.Title }), MaxEventName},
	} {
		if utf8.RuneCountInString(f.s) > f.max {
			return fmt.Errorf("`%s` is longer than %d characters", f.what, f.max)
		}
	}
	if !looksLikeRFC3339(e.At) {
		return fmt.Errorf("`at` must be an RFC 3339 time like 2026-12-06T20:00:00Z, not `%s`", e.At)
	}
	if !amountFits(e.Amount, e.Kind) {
		return fmt.Errorf("that amount doesn't fit a `%s` event", e.Kind)
	}
	if m, ok := e.Amount.(MoneyAmount); ok && !currencyCode(m.Currency) {
		return fmt.Errorf("`%s` isn't a three-letter currency code", m.Currency)
	}
	return nil
}

func (e Event) rewardPart(f func(*Reward) string) string {
	if e.Reward == nil {
		return ""
	}
	return f(e.Reward)
}

func amountFits(a Amount, kind string) bool {
	switch a := a.(type) {
	case nil:
		return true
	case BitsAmount:
		return kind == KindCheer
	case MoneyAmount:
		return kind == KindSuperChat || kind == KindSuperSticker || kind == KindDonation || kind == KindCharity
	case SubsAmount:
		switch kind {
		case KindSub, KindResub, KindGift, KindMember, KindMemberMilestone, KindMemberGift:
			return a.Count > 0
		}
	case ViewersAmount:
		return kind == KindRaid || kind == KindHypeTrain
	case HypeTrainAmount:
		return kind == KindHypeTrain
	}
	return false // a pointer, or a kind with no amount of that sort
}

func currencyCode(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := 0; i < 3; i++ {
		if c := s[i] | 0x20; c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}

// looksLikeRFC3339 is Castwright's looks_like_rfc3339: shape only.
func looksLikeRFC3339(s string) bool {
	digits := func(from, to int) bool {
		for i := from; i < to; i++ {
			if s[i] < '0' || s[i] > '9' {
				return false
			}
		}
		return true
	}
	return len(s) >= 20 && len(s) <= 40 &&
		digits(0, 4) && s[4] == '-' && digits(5, 7) && s[7] == '-' && digits(8, 10) &&
		(s[10] == 'T' || s[10] == 't') &&
		digits(11, 13) && s[13] == ':' && digits(14, 16) && s[16] == ':' && digits(17, 19)
}

// EventLine is a stream event as a chat line: the system line every page
// already shows (multichat's kind "system", as the Twitch reader writes a
// USERNOTICE), with the typed event beside it. The app adds source,
// platform, channel and ts when the reader reports it (BuildMsg).
func EventLine(id string, author Author, system string, ev Event) []Field {
	return []Field{
		{"id", id},
		{"kind", "system"},
		{"author", author},
		{"parts", []Part{}},
		{"system", system},
		{"event", ev},
	}
}

// lineEvent is the event a line carries (EventLine) and the line's ID.
func lineEvent(fields []Field) (line string, ev Event, ok bool) {
	for _, f := range fields {
		switch f.Key {
		case "id":
			line, _ = f.Value.(string)
		case "event":
			ev, ok = f.Value.(Event)
		}
	}
	return line, ev, ok
}
