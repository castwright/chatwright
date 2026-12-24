package emotes

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
)

// Emote is one of a channel's own Twitch emotes.
type Emote struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Channel is a Twitch channel in the sources: who it is, and its own
// emotes. BTTV, FFZ and 7TV answer to the id, so whoever wants those can ask.
type Channel struct {
	Login  string  `json:"login"`
	ID     string  `json:"id"`
	Emotes []Emote `json:"emotes"`
}

// ErrSignedOut is Directory.Twitch's answer without a sign-in. Nothing was
// asked, so there's nothing to hold off for.
var ErrSignedOut = errors.New("signed out of Twitch")

const (
	keepEmotes = 10 * time.Minute // new emotes show up within this
	retryAfter = time.Minute      // after Twitch didn't answer
)

// Directory is GET /api/emotes.
type Directory struct {
	Logins func() []string                                       // the Twitch channels in the sources
	Twitch func(ctx context.Context, id string) ([]Emote, error) // a channel's own emotes
	Now    func() time.Time                                      // nil → time.Now

	mu  sync.Mutex
	ids map[string]string // login → Twitch id

	asking sync.Mutex // one round of asking at a time; the rest wait and share it
	known  map[string]answer
}

type answer struct {
	emotes []Emote
	until  time.Time
}

// Joined notes a channel's id, which chat gives when a reader joins.
func (d *Directory) Joined(login, id string) {
	if login == "" || id == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ids == nil {
		d.ids = map[string]string{}
	}
	d.ids[strings.ToLower(login)] = id
}

// Channels lists the channels whose chat has been joined, in the sources'
// order. One Twitch won't answer for has no emotes, or the ones it had.
func (d *Directory) Channels(ctx context.Context) []Channel {
	out := []Channel{}
	for _, login := range d.Logins() {
		login = strings.ToLower(login)
		d.mu.Lock()
		id := d.ids[login]
		d.mu.Unlock()
		if id == "" || slices.ContainsFunc(out, func(c Channel) bool { return c.ID == id }) {
			continue
		}
		out = append(out, Channel{Login: login, ID: id})
	}

	d.asking.Lock()
	defer d.asking.Unlock()
	now := time.Now
	if d.Now != nil {
		now = d.Now
	}
	for i := range out {
		a, ok := d.known[out[i].ID]
		if !ok || !now().Before(a.until) {
			emotes, err := d.Twitch(ctx, out[i].ID)
			switch {
			case err == nil:
				a = answer{emotes, now().Add(keepEmotes)}
			case errors.Is(err, ErrSignedOut), ctx.Err() != nil:
				a.until = time.Time{}
			default:
				a.until = now().Add(retryAfter)
			}
			if d.known == nil {
				d.known = map[string]answer{}
			}
			d.known[out[i].ID] = a
		}
		out[i].Emotes = append([]Emote{}, a.emotes...) // [] rather than null
	}
	return out
}
