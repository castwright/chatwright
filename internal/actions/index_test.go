package actions

import (
	"fmt"
	"testing"

	"github.com/castwright/duplexchat/internal/hub"
)

func msg(id, source, author string, r *hub.Ref) hub.Msg {
	return hub.Msg{ID: id, Source: source, AuthorKey: &author, Ref: r}
}

// A message without a Ref (the test button, an EventSub line) isn't kept.
func TestIndexSkipsMessagesWithoutARef(t *testing.T) {
	x := NewIndex(10)
	x.Add("twitch", msg("test:1", "test", "exampleviewer", nil))
	if got := x.Lookup("test:1"); len(got) != 0 {
		t.Errorf("kept %v", got)
	}
}

// A Shared Chat message read in two joined channels has one feed ID and one
// entry per source, each with its own room and its own id; seeing it again
// in the same source replaces that source's entry.
func TestIndexSharedChat(t *testing.T) {
	x := NewIndex(10)
	x.Add("twitch", msg("tw:shared", "a", "viewer", &hub.Ref{UserID: "9", NativeID: "in-a", RoomID: "1"}))
	x.Add("twitch", msg("tw:shared", "b", "viewer", &hub.Ref{UserID: "9", NativeID: "in-b", RoomID: "2"}))
	x.Add("twitch", msg("tw:shared", "b", "viewer", &hub.Ref{UserID: "9", NativeID: "in-b2", RoomID: "2"}))
	if got := x.Lookup("tw:shared"); len(got) != 2 {
		t.Fatalf("entries = %+v", got)
	}
	if e, ok := x.In("tw:shared", "a"); !ok || e.NativeID != "in-a" || e.RoomID != "1" || e.Platform != "twitch" || e.AuthorKey != "viewer" {
		t.Errorf("in a: %+v %v", e, ok)
	}
	if e, ok := x.In("tw:shared", "b"); !ok || e.NativeID != "in-b2" {
		t.Errorf("in b: %+v %v", e, ok)
	}
	if _, ok := x.In("tw:shared", "c"); ok {
		t.Error("found in a source that never read it")
	}
}

// Past the cap the oldest messages go, and a lookup misses (the dock says to
// use the name instead).
func TestIndexEvictsTheOldest(t *testing.T) {
	x := NewIndex(3)
	for i := range 5 {
		x.Add("youtube", msg(fmt.Sprintf("yt:%d", i), "s", "UC", &hub.Ref{NativeID: fmt.Sprint(i)}))
	}
	for i, want := range []bool{false, false, true, true, true} {
		if got := len(x.Lookup(fmt.Sprintf("yt:%d", i))) == 1; got != want {
			t.Errorf("yt:%d kept = %v, want %v", i, got, want)
		}
	}
	if NewIndex(0).cap != IndexCap {
		t.Error("cap 0 isn't the default")
	}
}

// A YouTube author key is the channel ID bans take; the scraper's Ref leaves
// it out and the Index fills it in. The engine feed's Data API ID says so.
func TestIndexYouTubeUserID(t *testing.T) {
	x := NewIndex(10)
	x.Add("youtube", msg("yt:abc", "s", "UCauthor", &hub.Ref{NativeID: "abc"}))
	x.Add("youtube", msg("yt:LCC.x", "s", "UCother", &hub.Ref{UserID: "UCother", NativeID: "LCC.x", DataAPI: true}))
	if e, _ := x.In("yt:abc", "s"); e.UserID != "UCauthor" || e.DataAPI {
		t.Errorf("scraper: %+v", e)
	}
	if e, _ := x.In("yt:LCC.x", "s"); e.UserID != "UCother" || !e.DataAPI {
		t.Errorf("engine feed: %+v", e)
	}
	if _, ok := x.TwitchUserID("UCauthor"); ok {
		t.Error("a YouTube author went into the Twitch login map")
	}
}

// Twitch logins map to user IDs, case-insensitively, capped like messages.
func TestIndexTwitchLogins(t *testing.T) {
	x := NewIndex(2)
	x.Add("twitch", msg("tw:1", "s", "Alice", &hub.Ref{UserID: "1"}))
	x.Add("twitch", msg("tw:2", "s", "bob", &hub.Ref{UserID: "2"}))
	x.Add("twitch", msg("tw:3", "s", "alice", &hub.Ref{UserID: "1"}))
	if id, ok := x.TwitchUserID("ALICE"); !ok || id != "1" {
		t.Errorf("alice = %q %v", id, ok)
	}
	x.Add("twitch", msg("tw:4", "s", "carol", &hub.Ref{UserID: "3"}))
	if _, ok := x.TwitchUserID("alice"); ok {
		t.Error("the oldest login wasn't dropped")
	}
	if id, _ := x.TwitchUserID("carol"); id != "3" {
		t.Errorf("carol = %q", id)
	}
}
