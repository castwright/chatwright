// Package ytfeed takes YouTube chat from Castwright's engine instead of the
// chat page (castwright/castwright#529). While the engine is live it holds
// YouTube's own live chat stream open and pushes every message to plugins
// granted chat:feed:youtube, as chat.youtube.* events. While that feed is
// healthy for the broadcast a YouTube source is reading, the source's
// scraper stops polling and the feed's messages go out in its place; when
// the feed stops, goes quiet or the engine goes away, the scraper picks up
// where it left off.
//
// The two don't share message ids (the feed has the Data API's, the scraper
// InnerTube's), so the hand-over in each direction goes by time: whatever
// one side already showed up to its newest message's time, the other drops.
package ytfeed

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/castwright/duplexchat/internal/app"
)

// Sources finds the handlers of the YouTube source reading video's chat.
type Sources func(video string) (app.Handlers, bool)

// Feed is the gate between the engine's feed and the scrapers. Its zero
// value isn't usable; make one with New.
type Feed struct {
	find Sources
	say  func(string)
	now  func() time.Time

	mu     sync.Mutex
	videos map[string]*video
	last   string            // the newest video heard of, for removals
	emoji  map[string]string // ":_name:" → image, learned from the scraper
	badges map[string]string // author key → member badge, learned from the scraper
}

// video is one broadcast's hand-over state.
type video struct {
	until   time.Time // the feed is in charge until then
	scraped time.Time // the newest message the scraper showed
	fed     time.Time // the newest message the feed showed
	pending []Message // heard while the scraper was in charge
	seen    map[string]bool
	seenQ   []string
}

const (
	maxPending = 500
	keepFor    = 2 * time.Minute // a pending message older than this is dropped
	maxSeen    = 3000
	maxLearned = 2000
)

// New makes a feed that delivers through find. say gets a line when the
// feed takes over or hands back; now is the clock (nil for the real one).
func New(find Sources, say func(string), now func() time.Time) *Feed {
	if say == nil {
		say = func(string) {}
	}
	if now == nil {
		now = time.Now
	}
	return &Feed{find: find, say: say, now: now, videos: map[string]*video{}, emoji: map[string]string{}, badges: map[string]string{}}
}

func (f *Feed) video(id string) *video {
	v := f.videos[id]
	if v == nil {
		v = &video{seen: map[string]bool{}}
		f.videos[id] = v
	}
	return v
}

// inCharge says whether the feed has v now. The caller holds f.mu.
func (f *Feed) inCharge(v *video) bool { return f.now().Before(v.until) }

// Paused says whether the scraper reading videoID should leave it to the
// feed right now.
func (f *Feed) Paused(videoID string) bool {
	if f == nil || videoID == "" {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.videos[videoID]
	return v != nil && f.inCharge(v)
}

// Scraped is the scraper's word on a message it's about to show, sent at
// (zero when it doesn't say): false means the feed already showed it, so
// drop it. The message's custom emoji and member badge are kept for the
// feed's messages, which carry neither.
func (f *Feed) Scraped(videoID string, at time.Time, fields []app.Field) bool {
	if f == nil || videoID == "" {
		return true
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.learn(fields)
	v := f.video(videoID)
	if !at.IsZero() && !v.fed.IsZero() && !at.After(v.fed) {
		return false
	}
	if at.After(v.scraped) {
		v.scraped = at
	}
	return true
}

// learn keeps the custom emoji and member badge in a scraped message.
func (f *Feed) learn(fields []app.Field) {
	for _, fl := range fields {
		switch fl.Key {
		case "parts":
			parts, _ := fl.Value.([]app.Part)
			for _, p := range parts {
				if p.T == "emote" && shortcode.MatchString(p.Alt) && p.URL != "" && len(f.emoji) < maxLearned {
					f.emoji[p.Alt] = p.URL
				}
			}
		case "author":
			author, _ := fl.Value.([]app.Field)
			var key, badge string
			for _, a := range author {
				switch a.Key {
				case "key":
					key, _ = a.Value.(string)
				case "badgeUrl":
					if b, ok := a.Value.(*string); ok && b != nil {
						badge = *b
					}
				}
			}
			if key != "" && badge != "" && len(f.badges) < maxLearned {
				f.badges[key] = badge
			}
		}
	}
}

// State is chat.youtube.feed: reading puts the feed in charge of video for
// expect (and shows what it heard while it wasn't, past what the scraper
// showed); anything else hands video back to its scraper now.
func (f *Feed) State(videoID, state string, expect time.Duration) {
	if videoID == "" {
		return
	}
	f.mu.Lock()
	v := f.video(videoID)
	was := f.inCharge(v)
	var show []Message
	if state == "reading" && expect > 0 {
		f.last = videoID
		v.until = f.now().Add(expect)
		if !was {
			cut := f.now().Add(-keepFor)
			for _, m := range v.pending {
				if m.at.After(v.scraped) && m.heard.After(cut) {
					show = append(show, m)
				}
			}
			v.pending = nil
		}
	} else {
		v.until = time.Time{}
	}
	now := f.inCharge(v)
	f.mu.Unlock()
	switch {
	case now && !was:
		f.say("YouTube chat: taking it from Castwright's feed (" + videoID + ").")
	case was && !now:
		f.say("YouTube chat: Castwright's feed is " + state + "; reading the chat page again.")
	}
	for _, m := range show {
		f.deliver(m)
	}
}

// Lost hands every broadcast back to its scraper: the engine went away, or
// this copy stopped using the feed.
func (f *Feed) Lost() {
	if f == nil {
		return
	}
	f.mu.Lock()
	had := false
	for _, v := range f.videos {
		had = had || f.inCharge(v)
		v.until, v.pending = time.Time{}, nil
	}
	f.mu.Unlock()
	if had {
		f.say("YouTube chat: lost Castwright's feed; reading the chat page again.")
	}
}

// Message is chat.youtube.message's data. It's shown now while the feed is
// in charge of its broadcast, else kept for the hand-over.
func (f *Feed) Message(raw json.RawMessage) {
	m, ok := parse(raw)
	if !ok {
		return
	}
	f.mu.Lock()
	v := f.video(m.Video)
	if v.seen[m.ID] {
		f.mu.Unlock()
		return
	}
	v.seen[m.ID] = true
	v.seenQ = append(v.seenQ, m.ID)
	for len(v.seenQ) > maxSeen {
		delete(v.seen, v.seenQ[0])
		v.seenQ = v.seenQ[1:]
	}
	if !f.inCharge(v) {
		cut := f.now().Add(-keepFor)
		kept := v.pending[:0]
		for _, p := range v.pending {
			if p.heard.After(cut) {
				kept = append(kept, p)
			}
		}
		m.heard = f.now()
		v.pending = append(kept, m)
		if len(v.pending) > maxPending {
			v.pending = v.pending[len(v.pending)-maxPending:]
		}
		f.mu.Unlock()
		return
	}
	f.mu.Unlock()
	f.deliver(m)
}

func (f *Feed) deliver(m Message) {
	h, ok := f.find(m.Video)
	if !ok {
		return
	}
	f.mu.Lock()
	v := f.video(m.Video)
	if m.at.After(v.fed) {
		v.fed = m.at
	}
	fields := m.fields(f.emoji, f.badges)
	f.mu.Unlock()
	if fields != nil {
		h.Message(fields)
	}
}

// Delete is chat.youtube.delete: one message is gone.
func (f *Feed) Delete(id string) {
	if h, ok := f.lastSource(); ok && id != "" {
		h.Remove(ID(id))
	}
}

// DeleteUser is chat.youtube.delete-user: a ban or a timeout. It's applied
// whoever is in charge, which takes the user's scraped lines down too.
func (f *Feed) DeleteUser(user string) {
	if h, ok := f.lastSource(); ok && user != "" {
		h.RemoveAuthor(user)
	}
}

func (f *Feed) lastSource() (app.Handlers, bool) {
	f.mu.Lock()
	last := f.last
	f.mu.Unlock()
	if last == "" {
		return app.Handlers{}, false
	}
	return f.find(last)
}

// ID is a feed message's id on the pages: the scraper's "yt:" prefix on the
// Data API's id, so the two never collide and a delete finds it.
func ID(id string) string { return "yt:" + id }

// Message is chat.youtube.message as duplexchat reads it.
type Message struct {
	ID    string `json:"id"`
	At    string `json:"at"`
	Video string `json:"video"`
	User  struct {
		ID      string   `json:"id"`
		Display string   `json:"display"`
		Roles   []string `json:"roles"`
		Avatar  string   `json:"avatar"`
	} `json:"user"`
	Parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"parts"`
	Kind   string `json:"kind"`
	Type   string `json:"type"`
	Amount string `json:"amount"`
	Tier   int    `json:"tier"`
	System string `json:"system"`

	at, heard time.Time
}

func parse(raw json.RawMessage) (Message, bool) {
	var m Message
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Video == "" || m.User.ID == "" {
		return m, false
	}
	at, err := time.Parse(time.RFC3339Nano, m.At)
	if err != nil {
		return m, false
	}
	m.at = at
	return m, true
}

// The page's roles for the engine's (authorFrom's names).
var roleNames = map[string]string{"broadcaster": "owner", "moderator": "mod", "member": "member", "verified": "verified"}

// Super Chat colours by tier, header then body: YouTube's own, lowest first.
var tierColors = [][2]string{
	{"#1565c0", "#1e88e5"},
	{"#00b8d4", "#00e5ff"},
	{"#00bfa5", "#1de9b6"},
	{"#ffb300", "#ffca28"},
	{"#e65100", "#f57c00"},
	{"#c2185b", "#e91e63"},
	{"#d00000", "#e62117"},
}

var shortcode = regexp.MustCompile(`^:[^:\s]{1,100}:$`)
var shortcodes = regexp.MustCompile(`:[^:\s]{1,100}:`)

// text is the message's text, its custom emoji as images where the scraper
// has seen them.
func (m Message) text(emoji map[string]string) []app.Part {
	parts := []app.Part{}
	push := func(s string) {
		if s == "" {
			return
		}
		if n := len(parts); n > 0 && parts[n-1].T == "text" {
			parts[n-1].V += s
			return
		}
		parts = append(parts, app.Part{T: "text", V: s})
	}
	for _, p := range m.Parts {
		if p.Type != "text" {
			continue
		}
		rest := p.Text
		for {
			loc := shortcodes.FindStringIndex(rest)
			if loc == nil {
				push(rest)
				break
			}
			code := rest[loc[0]:loc[1]]
			if url, ok := emoji[code]; ok {
				push(rest[:loc[0]])
				parts = append(parts, app.Part{T: "emote", URL: url, Alt: code})
				rest = rest[loc[1]:]
				continue
			}
			// Not an emoji it knows: keep the text, look past the first colon.
			push(rest[:loc[0]+1])
			rest = rest[loc[0]+1:]
		}
	}
	return parts
}

// fields is the message as the scraper would have sent it; nil for a kind
// it doesn't know (a later engine's).
func (m Message) fields(emoji, badges map[string]string) []app.Field {
	roles := []string{}
	member := false
	for _, r := range m.User.Roles {
		if n, ok := roleNames[r]; ok {
			roles = append(roles, n)
			member = member || n == "member"
		}
	}
	var avatar *string
	if strings.HasPrefix(m.User.Avatar, "https:") {
		a := m.User.Avatar
		avatar = &a
	}
	author := []app.Field{
		{Key: "name", Value: m.User.Display},
		{Key: "color", Value: nil},
		{Key: "roles", Value: roles},
		{Key: "key", Value: m.User.ID},
		{Key: "avatar", Value: avatar},
	}
	if member {
		var badge *string
		if b, ok := badges[m.User.ID]; ok {
			badge = &b
		}
		author = append(author, app.Field{Key: "badgeUrl", Value: badge})
	}
	parts := m.text(emoji)
	out := []app.Field{{Key: "id", Value: ID(m.ID)}}
	switch m.Type {
	case "superChatEvent", "superStickerEvent":
		c := tierColors[min(max(m.Tier, 1), len(tierColors))-1]
		out = append(out, app.Field{Key: "kind", Value: "super"}, app.Field{Key: "author", Value: author},
			app.Field{Key: "parts", Value: parts}, app.Field{Key: "amount", Value: m.Amount},
			app.Field{Key: "colors", Value: []app.Field{{Key: "header", Value: c[0]}, {Key: "body", Value: c[1]}}})
	case "textMessageEvent":
		out = append(out, app.Field{Key: "kind", Value: "chat"}, app.Field{Key: "author", Value: author},
			app.Field{Key: "parts", Value: parts})
	case "newSponsorEvent", "memberMilestoneChatEvent", "membershipGiftingEvent", "giftMembershipReceivedEvent":
		system := m.System
		if system == "" || (len(m.Parts) > 0 && system == m.Parts[0].Text) {
			system = memberLine(m.Type)
		}
		out = append(out, app.Field{Key: "kind", Value: "member"}, app.Field{Key: "author", Value: author},
			app.Field{Key: "parts", Value: parts}, app.Field{Key: "system", Value: system})
	default:
		return nil
	}
	return out
}

func memberLine(kind string) string {
	switch kind {
	case "newSponsorEvent":
		return "New member"
	case "memberMilestoneChatEvent":
		return "Member milestone"
	case "membershipGiftingEvent":
		return "Gifted memberships"
	case "giftMembershipReceivedEvent":
		return "Received a gifted membership"
	}
	return ""
}
