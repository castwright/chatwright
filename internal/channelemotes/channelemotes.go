// Package channelemotes answers GET /api/emotes: the Twitch channels in the
// sources, each with its id and its own Twitch emotes (sub, follower and
// Bits), for programs that never talk to Twitch themselves (#241).
//
// The id needs no sign-in: Twitch's chat says it when the reader joins
// (ROOMSTATE's room-id), and BTTV, FFZ and 7TV need nothing more. The
// emotes come from Get Channel Emotes, which takes any user token and no
// scope, so the dock's sign-in is enough. Answers are kept for TTL, and a
// failure holds Twitch off for Retry, so a program polling the route can't
// use up the rate limit.
package channelemotes

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Errors a Twitch gives back that say more than "it failed".
var (
	ErrSignedOut   = errors.New("not signed in to Twitch")
	ErrRateLimited = errors.New("Twitch rate limit hit")
)

// Default timings.
const (
	DefaultTTL   = 10 * time.Minute
	DefaultRetry = time.Minute
)

// Notes say why emotes are missing.
const (
	NoteSignIn    = "Sign in to Twitch on /setup to list each channel's own emotes."
	NoteHeld      = "Twitch rate limit hit — holding off."
	NoteUnreached = "Couldn't reach Twitch."
)

// Emote is one of a channel's own Twitch emotes.
type Emote struct {
	Name  string `json:"name"`
	Image string `json:"image"`          // https, 2x, static
	Type  string `json:"type"`           // Twitch's emote_type: subscriptions, follower or bitstier
	Tier  string `json:"tier,omitempty"` // a sub emote's tier: 1000, 2000 or 3000
}

// Channel is one Twitch channel in the sources. ID is empty until Twitch's
// chat or the sign-in has said it; Emotes is null until the sign-in has
// listed them, and [] for a channel that has none.
type Channel struct {
	Login  string  `json:"login"`
	ID     string  `json:"id,omitempty"`
	Emotes []Emote `json:"emotes"`
}

// Answer is the route's body. Note, when there is one, says why some
// emotes or ids are missing.
type Answer struct {
	Channels []Channel `json:"channels"`
	Note     string    `json:"note,omitempty"`
}

// Twitch is what the sign-in can ask. Both return ErrSignedOut when there
// is no usable sign-in, and ErrRateLimited while Twitch is holding off,
// without asking Twitch.
type Twitch interface {
	UserIDs(ctx context.Context, logins []string) (map[string]string, error) // login → id
	ChannelEmotes(ctx context.Context, id string) ([]Emote, error)
}

// Lister builds the answer and keeps what Twitch said.
type Lister struct {
	Logins func() []string // the Twitch sources' channels, lowercase
	Twitch Twitch          // nil: no sign-in can be used here
	// NoTwitch is the note when Twitch is nil; NoteSignIn by default.
	NoTwitch string
	Now      func() time.Time
	TTL      time.Duration // how long a channel's emotes are kept
	Retry    time.Duration // how long a failure holds Twitch off

	roomsMu sync.Mutex        // its own lock: a reader never waits on Twitch
	rooms   map[string]string // login → id, from chat

	mu        sync.Mutex           // one answer at a time
	ids       map[string]string    // login → id, from the sign-in
	unknown   map[string]time.Time // logins Get Users didn't know, and when it said so
	emotes    map[string]kept      // id → its emotes
	holdUntil time.Time
	holdNote  string
}

type kept struct {
	list []Emote
	at   time.Time
}

// Room notes a channel's id as Twitch's chat said it.
func (l *Lister) Room(login, id string) {
	if login == "" || id == "" {
		return
	}
	l.roomsMu.Lock()
	defer l.roomsMu.Unlock()
	if l.rooms == nil {
		l.rooms = map[string]string{}
	}
	l.rooms[login] = id
}

func (l *Lister) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}
	return time.Now()
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// Emotes is the answer as of now. Calls run one at a time, so programs
// polling at once share what the first one fetched.
func (l *Lister) Emotes(ctx context.Context) Answer {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.ids == nil {
		l.ids, l.unknown, l.emotes = map[string]string{}, map[string]time.Time{}, map[string]kept{}
	}
	now := l.now()
	ttl := orDefault(l.TTL, DefaultTTL)

	var logins []string
	seen := map[string]bool{}
	for _, login := range l.Logins() {
		if login != "" && !seen[login] {
			seen[login] = true
			logins = append(logins, login)
		}
	}
	l.roomsMu.Lock()
	rooms := make(map[string]string, len(l.rooms))
	for k, v := range l.rooms {
		rooms[k] = v
	}
	l.roomsMu.Unlock()
	id := func(login string) string {
		if v := rooms[login]; v != "" {
			return v
		}
		return l.ids[login]
	}

	note := ""
	canAsk := func() bool {
		if l.Twitch == nil {
			note = l.NoTwitch
			if note == "" {
				note = NoteSignIn
			}
			return false
		}
		if now.Before(l.holdUntil) {
			note = l.holdNote
			return false
		}
		return true
	}
	// failed notes what went wrong, holding Twitch off unless it was the sign-in.
	failed := func(err error) {
		switch {
		case errors.Is(err, ErrSignedOut):
			note = NoteSignIn
		case errors.Is(err, ErrRateLimited):
			note = NoteHeld
			l.holdUntil, l.holdNote = now.Add(orDefault(l.Retry, DefaultRetry)), note
		default:
			note = NoteUnreached
			l.holdUntil, l.holdNote = now.Add(orDefault(l.Retry, DefaultRetry)), note
		}
	}

	var missing []string
	for _, login := range logins {
		if at, asked := l.unknown[login]; id(login) == "" && (!asked || now.Sub(at) >= ttl) {
			missing = append(missing, login)
		}
	}
	asking := true
	if len(missing) > 0 && canAsk() {
		if len(missing) > 100 { // Get Users takes 100 at most
			missing = missing[:100]
		}
		got, err := l.Twitch.UserIDs(ctx, missing)
		if err != nil {
			failed(err)
			asking = false
		}
		for login, v := range got {
			l.ids[login] = v
		}
		if err == nil {
			for _, login := range missing {
				if got[login] == "" {
					l.unknown[login] = now
				}
			}
		}
	}

	out := Answer{Channels: []Channel{}}
	for _, login := range logins {
		c := Channel{Login: login, ID: id(login)}
		if c.ID != "" {
			k, have := l.emotes[c.ID]
			if (!have || now.Sub(k.at) >= ttl) && asking && canAsk() {
				list, err := l.Twitch.ChannelEmotes(ctx, c.ID)
				if err != nil {
					failed(err)
					asking = false
				} else {
					k, have = kept{list: list, at: now}, true
					l.emotes[c.ID] = k
				}
			}
			if have {
				c.Emotes = k.list
				if c.Emotes == nil {
					c.Emotes = []Emote{}
				}
			}
		}
		out.Channels = append(out.Channels, c)
	}
	// a note only matters when something is missing
	for _, c := range out.Channels {
		if c.ID == "" || c.Emotes == nil {
			out.Note = note
			break
		}
	}
	return out
}
