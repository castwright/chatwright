package ytfeed

import (
	"reflect"
	"testing"
	"time"
)

// #266: the chat page says what's gone while the feed has the chat.
func TestWhatTheChatPageTookDownComesDown(t *testing.T) {
	r := newRig()
	r.feed.State("V", "", "", "reading", 80*time.Second)
	r.feed.Message(msg("LCC.1", 1))
	r.now = t0.Add(10 * time.Second)
	r.feed.PageRemoved("V", "P1", "LCC.1")
	// Shown off the chat page before the hand-over, and an id that has no
	// counterpart in the feed.
	r.feed.PageRemoved("V", "odd", "")
	if want := []string{"yt:P1", "yt:LCC.1", "yt:odd"}; !reflect.DeepEqual(r.removed, want) {
		t.Errorf("removed %v, want %v", r.removed, want)
	}
	// Gone before the feed got to it.
	r.feed.PageRemoved("V", "P2", "LCC.2")
	r.feed.Message(msg("LCC.2", 2))
	// A timeout: what came before it stays off, what comes after shows.
	r.feed.PageBanned("V", "UCx")
	r.feed.PageBanned("V", "")
	r.feed.Message(msg("LCC.3", 9))
	r.feed.Message(msg("LCC.4", 11))
	if got, want := r.ids(), []string{"yt:LCC.1", "yt:LCC.4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shown %v, want %v", got, want)
	}
	if want := []string{"UCx"}; !reflect.DeepEqual(r.authors, want) {
		t.Errorf("authors %v, want %v", r.authors, want)
	}
	// Nowhere to send it: no source and no fallback.
	r.feed.PageRemoved("other", "P", "LCC.P")
	r.feed.PageBanned("other", "UCy")
}

// A line heard while the chat page had the chat is held for the hand-over; a
// removal in the meantime counts.
func TestARemovalReachesALineHeldForTheHandOver(t *testing.T) {
	r := newRig()
	r.feed.Message(msg("LCC.1", 1))
	r.feed.Message(msg("LCC.2", 2))
	r.feed.PageRemoved("V", "P1", "LCC.1")
	r.feed.State("V", "", "", "reading", 80*time.Second)
	if got, want := r.ids(), []string{"yt:LCC.2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("shown %v, want %v", got, want)
	}
}

func TestOldRemovalsAreForgotten(t *testing.T) {
	r := newRig()
	r.feed.PageRemoved("V", "P1", "LCC.1")
	r.feed.PageBanned("V", "UC1")
	r.now = t0.Add(goneFor + time.Second)
	r.feed.PageRemoved("V", "P2", "LCC.2")
	r.feed.PageBanned("V", "UC2")
	if len(r.feed.gone) != 1 || len(r.feed.banned) != 1 {
		t.Errorf("kept %v and %v", r.feed.gone, r.feed.banned)
	}
}
