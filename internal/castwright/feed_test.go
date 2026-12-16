package castwright

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/castwright/duplexchat/internal/castwright/castwrighttest"
)

// fakeFeed records what the adapter hands the YouTube chat feed.
type fakeFeed struct {
	mu    sync.Mutex
	calls []string
}

func (f *fakeFeed) add(s string) { f.mu.Lock(); f.calls = append(f.calls, s); f.mu.Unlock() }
func (f *fakeFeed) State(video, channelID, channelTitle, state string, expect time.Duration) {
	on := ""
	if channelID != "" {
		on = " on " + channelID + "/" + channelTitle
	}
	f.add(fmt.Sprintf("state %s%s %s %s", video, on, state, expect))
}
func (f *fakeFeed) Message(data json.RawMessage) {
	var m struct{ ID string }
	json.Unmarshal(data, &m)
	f.add("message " + m.ID)
}
func (f *fakeFeed) Delete(id string)       { f.add("delete " + id) }
func (f *fakeFeed) DeleteUser(user string) { f.add("delete-user " + user) }
func (f *fakeFeed) Lost()                  { f.add("lost") }

func (f *fakeFeed) got() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// sendFeed sends one of each chat.youtube.* event.
func sendFeed(t *testing.T, r *rig) *castwrighttest.Conn {
	t.Helper()
	c := r.connected()
	for _, e := range []struct {
		name string
		data any
	}{
		{"chat.youtube.message", map[string]any{"id": "LCC.1", "video": "V"}},
		{"chat.youtube.delete", map[string]any{"platform": "youtube", "id": "LCC.1"}},
		{"chat.youtube.delete-user", map[string]any{"platform": "youtube", "user": map[string]any{"id": "UCtroll"}}},
		{"chat.youtube.feed", map[string]any{"state": "reading", "video": "V", "expect_s": 80,
			"channel": map[string]any{"id": "UC-cupp", "title": "IamMrCupp"}}},
	} {
		if err := c.Event(e.name, e.data); err != nil {
			t.Fatal(err)
		}
	}
	return c
}

var feedGrant = append(append([]string(nil), fullGrant...), FeedScope)

// castwright#529: granted chat:feed:youtube, the engine's YouTube chat goes
// to the feed, and the feed is told when the engine goes away.
func TestTheYouTubeFeedReachesTheFeed(t *testing.T) {
	f := &fakeFeed{}
	r := newRigGranted(t, Attached, feedGrant, allChat, func(o *Options) { o.YouTubeFeed = f })
	c := sendFeed(t, r)
	want := []string{"message LCC.1", "delete LCC.1", "delete-user UCtroll", "state V on UC-cupp/IamMrCupp reading 1m20s"}
	waitFor(t, "the feed's events", func() bool { return len(f.got()) >= len(want) })
	if got := f.got(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	c.Drop()
	waitFor(t, "lost", func() bool {
		g := f.got()
		return len(g) > len(want) && g[len(want)] == "lost"
	})
}

// Without the scope, or as YouTube's events provider (the feed has no typed
// events to publish), the chat page's reader keeps the chat.
func TestTheYouTubeFeedNeedsTheScopeAndNotTheEventsSlot(t *testing.T) {
	for name, c := range map[string]struct{ granted, providing []string }{
		"not granted":             {fullGrant, allChat},
		"youtube events provider": {feedGrant, append([]string{"events.youtube"}, allChat...)},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeFeed{}
			r := newRigGranted(t, Attached, c.granted, c.providing, func(o *Options) { o.YouTubeFeed = f })
			conn := sendFeed(t, r)
			// An event after them all, to know they've been read.
			conn.Event("plugin.providers", map[string]any{"providing": c.providing})
			waitFor(t, "the providers", func() bool {
				for _, l := range r.allLogs() {
					if l == "Castwright: now providing "+r.ad.providingList()+"." {
						return true
					}
				}
				return false
			})
			for _, call := range f.got() {
				if call != "lost" {
					t.Errorf("the feed heard %q", call)
				}
			}
		})
	}
}

// Becoming YouTube's events provider mid-stream hands the chat back.
func TestBecomingTheEventsProviderHandsBack(t *testing.T) {
	f := &fakeFeed{}
	r := newRigGranted(t, Attached, feedGrant, allChat, func(o *Options) { o.YouTubeFeed = f })
	c := sendFeed(t, r)
	waitFor(t, "reading", func() bool { return len(f.got()) == 4 })
	c.Event("plugin.providers", map[string]any{"providing": append([]string{"events.youtube"}, allChat...)})
	waitFor(t, "lost", func() bool { g := f.got(); return len(g) == 5 && g[4] == "lost" })
}
