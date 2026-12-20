// Package actions is channel actions for the owner (#109): moderation and,
// on Twitch, raids, shoutouts and announcements.
//
// Index is where an action finds a message's platform IDs. The dock names a
// message by the feed's ID ("tw:…", "yt:…"), and the feed's JSON doesn't
// carry the IDs Helix or the Data API need. The readers hand them over beside
// the JSON (hub.Ref), and the Index keeps the last IndexCap messages' worth,
// more than the 100 the feed's history keeps, since the dock can still be
// showing older ones.
package actions

import (
	"strings"
	"sync"

	"github.com/castwright/duplexchat/internal/hub"
)

// IndexCap is how many messages the Index remembers.
const IndexCap = 2000

// Entry is one message as one source read it.
type Entry struct {
	Platform  string
	Source    string
	AuthorKey string // Twitch: the login. YouTube: the channel ID
	hub.Ref
}

// Index remembers recent messages' platform IDs by feed ID, and Twitch
// logins' user IDs. Its zero value isn't usable; make one with NewIndex.
type Index struct {
	cap int

	mu     sync.Mutex
	byID   map[string][]Entry
	order  []string // feed IDs, oldest first
	logins map[string]string
	loginQ []string
}

// NewIndex returns an empty index that keeps up to cap messages, and as many
// logins. cap <= 0 means IndexCap.
func NewIndex(cap int) *Index {
	if cap <= 0 {
		cap = IndexCap
	}
	return &Index{cap: cap, byID: map[string][]Entry{}, logins: map[string]string{}}
}

// Add remembers a published message, if its reader gave a Ref. A Shared
// Chat message read in two joined channels has one feed ID and an entry for
// each source.
func (x *Index) Add(platform string, m hub.Msg) {
	if m.Ref == nil || m.ID == "" {
		return
	}
	e := Entry{Platform: platform, Source: m.Source, Ref: *m.Ref}
	if m.AuthorKey != nil {
		e.AuthorKey = *m.AuthorKey
	}
	if e.UserID == "" && platform == "youtube" {
		e.UserID = e.AuthorKey // a YouTube author key is the channel ID
	}
	x.mu.Lock()
	defer x.mu.Unlock()
	if platform == "twitch" && e.AuthorKey != "" && e.UserID != "" {
		x.rememberLogin(e.AuthorKey, e.UserID)
	}
	if old, ok := x.byID[m.ID]; ok {
		for i := range old {
			if old[i].Source == e.Source {
				old[i] = e
				return
			}
		}
		x.byID[m.ID] = append(old, e)
		return
	}
	x.byID[m.ID] = []Entry{e}
	x.order = append(x.order, m.ID)
	if over := len(x.order) - x.cap; over > 0 {
		for _, id := range x.order[:over] {
			delete(x.byID, id)
		}
		x.order = append([]string(nil), x.order[over:]...)
	}
}

func (x *Index) rememberLogin(login, id string) {
	login = strings.ToLower(login)
	if _, ok := x.logins[login]; !ok {
		x.loginQ = append(x.loginQ, login)
	}
	x.logins[login] = id
	if over := len(x.loginQ) - x.cap; over > 0 {
		for _, l := range x.loginQ[:over] {
			delete(x.logins, l)
		}
		x.loginQ = append([]string(nil), x.loginQ[over:]...)
	}
}

// Lookup is a message's entries by feed ID, one per source that read it;
// none once it's too old.
func (x *Index) Lookup(id string) []Entry {
	x.mu.Lock()
	defer x.mu.Unlock()
	return append([]Entry(nil), x.byID[id]...)
}

// In is a message's entry as source read it.
func (x *Index) In(id, source string) (Entry, bool) {
	for _, e := range x.Lookup(id) {
		if e.Source == source {
			return e, true
		}
	}
	return Entry{}, false
}

// TwitchUserID is a login's user ID, if a message of theirs was seen. A
// miss means asking Helix (/users?login=).
func (x *Index) TwitchUserID(login string) (string, bool) {
	x.mu.Lock()
	defer x.mu.Unlock()
	id, ok := x.logins[strings.ToLower(login)]
	return id, ok
}
