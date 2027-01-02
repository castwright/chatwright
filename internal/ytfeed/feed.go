// Package ytfeed takes YouTube chat from Castwright's engine instead of the
// chat page (castwright/castwright#529). While the engine is live it holds
// YouTube's own live chat stream open and pushes every message to plugins
// granted chat:feed:youtube, as chat.youtube.* events. While that feed is
// healthy for the broadcast a YouTube source is reading, the source's
// scraper stops polling and the feed's messages go out in its place; when
// the feed stops, goes quiet or the engine goes away, the scraper picks up
// where it left off.
//
// The engine's broadcast is the one to follow (castwright/castwright#555):
// the engine goes live on the channel that owns its stream key, and its feed
// says which video and channel that is. While it's reading, every configured
// YouTube scraper waits, so chat from another channel never shows, and a
// broadcast no source reads (an Unlisted one, or a channel that isn't in the
// list) still gets its chat through a source of the feed's own. That holds
// when the feed stops short of the stream, at the day's quota say: the
// engine's broadcast is still the one to show, off its chat page, by a
// stand-in reader if no source has it (Uncovered, castwright/chatwright#249).
//
// The two don't share message ids (the feed has the Data API's, the scraper
// InnerTube's), so the hand-over in each direction goes by time: whatever
// one side already showed up to its newest message's time, the other drops.
//
// The feed doesn't pass on every message taken down on YouTube, so one
// reader stays on the engine's broadcast's chat page for removals alone
// (PageRemoved, PageBanned, castwright/chatwright#266).
package ytfeed

import (
	"encoding/json"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/hub"
)

// Sources finds the handlers of the YouTube source reading video's chat.
type Sources func(video string) (app.Handlers, bool)

// Fallback is the handlers for video's chat when no source reads it: the
// engine's own broadcast, on channel (castwright/castwright#555).
type Fallback func(video string, channel Channel) app.Handlers

// Channel is the YouTube channel the engine is live on, from its feed.
type Channel struct {
	ID    string
	Title string
}

// Live is the broadcast the engine's feed is reading now.
type Live struct {
	Video   string
	Channel Channel
}

// Feed is the gate between the engine's feed and the scrapers. Its zero
// value isn't usable; make one with New.
type Feed struct {
	find     Sources
	fallback Fallback
	say      func(string)
	moved    func() // the engine's broadcast (Following) changed
	now      func() time.Time

	mu     sync.Mutex
	videos map[string]*video
	last   string            // the newest video heard of, for removals
	follow string            // the engine's broadcast, for replies (Following)
	ended  bool              // the engine says follow's chat is over
	emoji  map[string]string // ":_name:" → image, learned from the scraper
	badges map[string]string // author key → member badge, learned from the scraper

	// What the chat page said is gone, and when: the feed can be a minute
	// behind the page, so a removal can come before its message (#266).
	gone   map[string]time.Time // by the feed's message id
	banned map[string]time.Time // by author key
}

// video is one broadcast's hand-over state.
type video struct {
	until   time.Time // the feed is in charge until then
	scraped time.Time // the newest message the scraper showed
	fed     time.Time // the newest message the feed showed
	pending []Message // heard while the scraper was in charge
	seen    map[string]bool
	seenQ   []string
	channel Channel // the channel it's on, as the engine said
}

const (
	maxPending = 500
	keepFor    = 2 * time.Minute // a pending message older than this is dropped
	maxSeen    = 3000
	maxLearned = 2000
	goneFor    = time.Hour // how long a removal off the chat page is remembered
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
	return &Feed{find: find, say: say, now: now, videos: map[string]*video{}, emoji: map[string]string{}, badges: map[string]string{},
		gone: map[string]time.Time{}, banned: map[string]time.Time{}}
}

// SetFallback sets where a video no source reads gets its chat. Call it
// before the feed is used.
func (f *Feed) SetFallback(fb Fallback) { f.fallback = fb }

// SetFollowChanged sets what hears Following change: the engine went live on
// a broadcast, moved to another or let go. Called without the feed's lock.
// Call it before the feed is used.
func (f *Feed) SetFollowChanged(fn func()) { f.moved = fn }

func (f *Feed) followChanged(before string) {
	f.mu.Lock()
	changed := f.follow != before
	f.mu.Unlock()
	if changed && f.moved != nil {
		f.moved()
	}
}

// handlers is video's: the source reading it, else the fallback. The caller
// doesn't hold f.mu.
func (f *Feed) handlers(videoID string) (app.Handlers, bool) {
	if h, ok := f.find(videoID); ok {
		return h, true
	}
	if f.fallback == nil {
		return app.Handlers{}, false
	}
	f.mu.Lock()
	ch := f.video(videoID).channel
	f.mu.Unlock()
	return f.fallback(videoID, ch), true
}

// Live is the broadcast the engine is reading now, if it's reading one.
func (f *Feed) Live() (Live, bool) {
	if f == nil {
		return Live{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.videos[f.last]
	if f.last == "" || v == nil || !f.inCharge(v) {
		return Live{}, false
	}
	return Live{Video: f.last, Channel: v.channel}, true
}

// Following is the broadcast the engine is live on, for replies
// (castwright/chatwright#205). Unlike Live it doesn't care whether the feed
// is healthy: a feed that's ended or failing doesn't mean the stream is off
// air, and falling back to the dock's pick would send replies to whatever
// chat that is — on the bench, another channel's. It holds the last video
// the feed's state named until the engine says it's done with it: stopped,
// Lost, or another video going live.
func (f *Feed) Following() (Live, bool) {
	if f == nil {
		return Live{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.follow == "" {
		return Live{}, false
	}
	return Live{Video: f.follow, Channel: f.videos[f.follow].channel}, true
}

// Uncovered is the broadcast the engine is live on while its feed isn't
// reading it: out of quota, failing or quiet. Its chat has to come off the
// chat page (castwright/chatwright#249).
func (f *Feed) Uncovered() (Live, bool) {
	l, ok := f.Following()
	if !ok {
		return Live{}, false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return l, f.follow == l.Video && !f.inCharge(f.videos[l.Video])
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
// feed right now: while the engine is live on YouTube, every scraper does.
// The engine's broadcast is the stream; another video's chat is another
// stream's (castwright/castwright#555). When the feed stops short of the
// stream, only the engine's broadcast is read again (#249). A chat the engine
// calls over holds nobody back: an engine that never says stopped after it
// would keep them waiting for good.
func (f *Feed) Paused(videoID string) bool {
	if f == nil || videoID == "" {
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, v := range f.videos {
		if f.inCharge(v) {
			return true
		}
	}
	return f.follow != "" && !f.ended && videoID != f.follow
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
// showed); anything else hands video back to its scraper now. channelID
// and channelTitle are the channel the engine says video is on (empty from
// older engines).
func (f *Feed) State(videoID, channelID, channelTitle, state string, expect time.Duration) {
	if videoID == "" {
		return
	}
	ch := Channel{ID: channelID, Title: channelTitle}
	f.mu.Lock()
	before := f.follow
	defer f.followChanged(before)
	v := f.video(videoID)
	if ch.ID != "" {
		v.channel = ch
	}
	was := f.inCharge(v)
	// The reply pin (Following). stopped is the engine going off air, so it
	// lets go. ended keeps it on purpose: it can mean the broadcast really
	// finished, but it can also be the feed giving up on a broadcast that's
	// still live (castwright/castwright#624), and the engine sends no
	// stopped after it. A reply to a finished broadcast fails; a reply to
	// the dock's pick lands in someone else's chat. Every other state
	// (reading, paused, error, connecting) is the engine still live. Only
	// reading moves the pin to another video, so a late state from the
	// previous broadcast can't pull it back.
	switch {
	case state == "stopped":
		if f.follow == videoID {
			f.follow = ""
		}
	case state == "reading" || f.follow == "" || f.follow == videoID:
		f.follow = videoID
	}
	if videoID == f.follow {
		f.ended = state == "ended"
	}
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
		on := videoID
		if ch.Title != "" {
			on += " on " + ch.Title
		}
		f.say("YouTube chat: taking it from Castwright's feed (" + on + ").")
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
	before := f.follow
	defer f.followChanged(before)
	had := false
	f.follow = ""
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
	h, ok := f.handlers(m.Video)
	if !ok {
		return
	}
	f.mu.Lock()
	v := f.video(m.Video)
	if m.at.After(v.fed) {
		v.fed = m.at
	}
	fields := m.fields(f.emoji, f.badges)
	down := f.takenDown(m)
	f.mu.Unlock()
	if fields == nil || down {
		return
	}
	h.Message(append(fields, app.RefField(hub.Ref{UserID: m.User.ID, NativeID: m.ID, DataAPI: true})))
	// The page's removal may have come in between.
	f.mu.Lock()
	down = f.takenDown(m)
	f.mu.Unlock()
	if down {
		h.Remove(ID(m.ID))
	}
}

// takenDown says whether the chat page already said m is gone: itself, or
// its author's messages up to then. The caller holds f.mu.
func (f *Feed) takenDown(m Message) bool {
	if _, ok := f.gone[m.ID]; ok {
		return true
	}
	at, ok := f.banned[m.User.ID]
	return ok && !m.at.After(at)
}

// note remembers a removal and forgets the old ones. The caller holds f.mu.
func (f *Feed) note(in map[string]time.Time, key string) {
	now := f.now()
	for k, at := range in {
		if now.Sub(at) > goneFor {
			delete(in, k)
		}
	}
	in[key] = now
}

// PageRemoved is a message the chat page says was taken down: pageID is its
// id there, feedID the same message's in the feed ("" if that isn't known).
// Either may be the one on the pages, and the feed may not have sent it yet
// (#266).
func (f *Feed) PageRemoved(videoID, pageID, feedID string) {
	if feedID != "" {
		f.mu.Lock()
		f.note(f.gone, feedID)
		f.mu.Unlock()
	}
	h, ok := f.handlers(videoID)
	if !ok {
		return
	}
	for _, id := range []string{pageID, feedID} {
		if id != "" {
			h.Remove(ID(id))
		}
	}
}

// PageBanned is a channel whose messages the chat page took down: a ban or a
// timeout. What they sent before it stays off when the feed gets to it; what
// they send after a timeout shows.
func (f *Feed) PageBanned(videoID, user string) {
	if user == "" {
		return
	}
	f.mu.Lock()
	f.note(f.banned, user)
	f.mu.Unlock()
	if h, ok := f.handlers(videoID); ok {
		h.RemoveAuthor(user)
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
	return f.handlers(last)
}

// ID is a feed message's id on the pages: the scraper's "yt:" prefix on the
// Data API's id, so the two never collide and a delete finds it.
func ID(id string) string { return "yt:" + id }

// Message is chat.youtube.message as Chatwright reads it.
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
