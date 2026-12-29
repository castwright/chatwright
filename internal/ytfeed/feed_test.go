package ytfeed

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/hub"
)

// rig is a feed with a fake clock and one YouTube source on video V.
type rig struct {
	feed *Feed
	now  time.Time

	mu      sync.Mutex
	shown   [][]app.Field
	removed []string
	authors []string
	said    []string
}

var t0 = time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)

func newRig() *rig {
	r := &rig{now: t0}
	find := func(video string) (app.Handlers, bool) {
		if video != "V" {
			return app.Handlers{}, false
		}
		return app.Handlers{
			Message: func(f []app.Field) { r.mu.Lock(); r.shown = append(r.shown, f); r.mu.Unlock() },
			Remove:  func(id string) { r.removed = append(r.removed, id) },
			RemoveAuthor: func(key string) {
				r.authors = append(r.authors, key)
			},
		}, true
	}
	r.feed = New(find, func(s string) { r.said = append(r.said, s) }, func() time.Time { return r.now })
	return r
}

func field(fields []app.Field, key string) any {
	for _, f := range fields {
		if f.Key == key {
			return f.Value
		}
	}
	return nil
}

func (r *rig) ids() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for _, f := range r.shown {
		out = append(out, field(f, "id").(string))
	}
	return out
}

// msg is chat.youtube.message's data: a text message sent at t0+sec.
func msg(id string, sec int) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"id":%q,"at":%q,"platform":"youtube","video":"V",
		"user":{"id":"UCx","display":"Flux Pen","roles":[]},
		"parts":[{"type":"text","text":"line %s"}],"kind":"chat","type":"textMessageEvent"}`,
		id, t0.Add(time.Duration(sec)*time.Second).Format(time.RFC3339Nano), id))
}

func (r *rig) scrape(sec int) bool {
	return r.feed.Scraped("V", t0.Add(time.Duration(sec)*time.Second), nil)
}

// The scraper has the chat until the feed says it's reading; then the feed
// shows what it heard past the scraper's newest line, and its own after.
func TestTheFeedTakesOverPastWhatTheScraperShowed(t *testing.T) {
	r := newRig()
	if r.feed.Paused("V") {
		t.Fatal("paused before the feed said anything")
	}
	if !r.scrape(1) || !r.scrape(3) {
		t.Fatal("the scraper's lines are its own")
	}
	// The engine's first open: YouTube's backlog and a line the scraper
	// hasn't polled yet. Nothing shows before the feed is reading.
	r.feed.Message(msg("B1", 1))
	r.feed.Message(msg("B3", 3))
	r.feed.Message(msg("N4", 4))
	if got := r.ids(); len(got) != 0 {
		t.Fatalf("shown before the feed took over: %v", got)
	}
	r.feed.State("V", "", "", "reading", 80*time.Second)
	if !r.feed.Paused("V") {
		t.Fatal("the scraper isn't paused")
	}
	if got := r.ids(); !reflect.DeepEqual(got, []string{"yt:N4"}) {
		t.Fatalf("hand-over: %v, want only the line the scraper didn't show", got)
	}
	r.feed.Message(msg("N5", 5))
	r.feed.Message(msg("N5", 5)) // YouTube sends it again: shown once
	if got := r.ids(); !reflect.DeepEqual(got, []string{"yt:N4", "yt:N5"}) {
		t.Fatalf("got %v", got)
	}
	if len(r.said) != 1 || !strings.Contains(r.said[0], "taking it from Castwright") {
		t.Errorf("said %q", r.said)
	}
}

// When the feed stops, goes quiet past expect_s, or the engine goes away,
// the scraper is back, and drops what the feed already showed.
func TestTheScraperTakesBack(t *testing.T) {
	for _, how := range []string{"stopped", "quiet", "lost"} {
		t.Run(how, func(t *testing.T) {
			r := newRig()
			r.feed.State("V", "", "", "reading", 80*time.Second)
			r.feed.Message(msg("N5", 5))
			switch how {
			case "stopped":
				r.feed.State("V", "", "", "stopped", 0)
			case "quiet":
				r.now = r.now.Add(81 * time.Second)
			case "lost":
				r.feed.Lost()
			}
			if r.feed.Paused("V") {
				t.Fatal("still paused")
			}
			if r.scrape(5) || r.scrape(4) {
				t.Error("the scraper shows a line the feed showed")
			}
			if !r.scrape(6) {
				t.Error("the scraper drops a new line")
			}
			// Off air, the feed's lines wait and are never shown.
			r.feed.Message(msg("N7", 7))
			if got := r.ids(); !reflect.DeepEqual(got, []string{"yt:N5"}) {
				t.Errorf("got %v", got)
			}
		})
	}
}

// A paused or failing feed hands back at once; a lost one forgets what it
// held, and a line held longer than two minutes isn't shown late.
func TestPausedErrorAndStaleLines(t *testing.T) {
	r := newRig()
	r.feed.State("V", "", "", "reading", 80*time.Second)
	r.feed.State("V", "", "", "paused", 300*time.Second)
	if r.feed.Paused("V") {
		t.Fatal("a paused feed has no chat to give")
	}
	r.feed.Message(msg("A", 10))
	r.now = r.now.Add(3 * time.Minute)
	r.feed.State("V", "", "", "reading", 80*time.Second)
	if got := r.ids(); len(got) != 0 {
		t.Fatalf("a three-minute-old line came back: %v", got)
	}
	r.feed.State("V", "", "", "error", 10*time.Second)
	r.feed.Message(msg("B", 11))
	r.feed.Lost()
	r.feed.State("V", "", "", "reading", 80*time.Second)
	if got := r.ids(); len(got) != 0 {
		t.Fatalf("a line from before the engine went away came back: %v", got)
	}
}

// Removals reach the source the feed last read, whoever has the chat.
func TestRemovals(t *testing.T) {
	r := newRig()
	r.feed.Delete("X") // nothing heard yet: nowhere to send it
	r.feed.State("V", "", "", "reading", 80*time.Second)
	r.feed.Delete("LCC.1")
	r.feed.DeleteUser("UCtroll")
	if !reflect.DeepEqual(r.removed, []string{"yt:LCC.1"}) || !reflect.DeepEqual(r.authors, []string{"UCtroll"}) {
		t.Errorf("removed %v, authors %v", r.removed, r.authors)
	}
}

// A feed message looks like the scraper's: roles in the page's names, the
// scraper's custom emoji and member badge, Super Chat colours by tier.
func TestMessagesLookLikeTheScrapers(t *testing.T) {
	r := newRig()
	badge := "https://yt3.example/badge.png"
	r.feed.Scraped("V", t0, []app.Field{
		{Key: "author", Value: []app.Field{{Key: "key", Value: "UCm"}, {Key: "badgeUrl", Value: &badge}}},
		{Key: "parts", Value: []app.Part{{T: "emote", URL: "https://yt3.example/wave.png", Alt: ":_benchwave:"}}},
	})
	r.feed.State("V", "", "", "reading", 80*time.Second)
	at := t0.Add(time.Second).Format(time.RFC3339Nano)
	r.feed.Message(json.RawMessage(`{"id":"M1","at":"` + at + `","platform":"youtube","video":"V",
		"user":{"id":"UCm","display":"Member","roles":["broadcaster","moderator","member","verified","vip"],"avatar":"https://yt3.example/a.png"},
		"parts":[{"type":"text","text":"hi :_benchwave: :_unknown: a:b"}],"kind":"chat","type":"textMessageEvent"}`))
	r.feed.Message(json.RawMessage(`{"id":"S1","at":"` + at + `","platform":"youtube","video":"V",
		"user":{"id":"UCs","display":"Supporter","roles":[]},"parts":[],"kind":"highlight","type":"superChatEvent",
		"amount":"$10.00","tier":4,"system":"$10.00 from Supporter"}`))
	r.feed.Message(json.RawMessage(`{"id":"J1","at":"` + at + `","platform":"youtube","video":"V",
		"user":{"id":"UCj","display":"Joiner","roles":["member"]},"parts":[],"kind":"highlight","type":"newSponsorEvent",
		"system":"Welcome to Bench Crew!"}`))
	r.feed.Message(json.RawMessage(`{"id":"G1","at":"` + at + `","platform":"youtube","video":"V",
		"user":{"id":"UCg","display":"Gifter","roles":[]},"parts":[],"kind":"highlight","type":"giftEvent"}`))
	r.feed.Message(json.RawMessage(`{"id":"","at":"` + at + `","video":"V","user":{"id":"x"}}`))
	r.feed.Message(json.RawMessage(`{"id":"T1","at":"yesterday","video":"V","user":{"id":"x"}}`))
	r.feed.Message(json.RawMessage(`{"id":"W1","at":"` + at + `","video":"W","user":{"id":"x","display":"x"},"type":"textMessageEvent","parts":[{"type":"text","text":"x"}]}`))
	if got := r.ids(); !reflect.DeepEqual(got, []string{"yt:M1", "yt:S1", "yt:J1"}) {
		t.Fatalf("got %v (unknown kinds, broken data and other broadcasts aren't shown)", got)
	}
	enc := string(app.Encode(r.shown[0]))
	want := `{"id":"yt:M1","kind":"chat","author":{"name":"Member","color":null,"roles":["owner","mod","member","verified"],"key":"UCm","avatar":"https://yt3.example/a.png","badgeUrl":"https://yt3.example/badge.png"},` +
		`"parts":[{"t":"text","v":"hi "},{"t":"emote","url":"https://yt3.example/wave.png","alt":":_benchwave:"},{"t":"text","v":" :_unknown: a:b"}]}`
	if enc != want {
		t.Errorf("chat:\n got %s\nwant %s", enc, want)
	}
	enc = string(app.Encode(r.shown[1]))
	want = `{"id":"yt:S1","kind":"super","author":{"name":"Supporter","color":null,"roles":[],"key":"UCs","avatar":null},` +
		`"parts":[],"amount":"$10.00","colors":{"header":"#ffb300","body":"#ffca28"}}`
	if enc != want {
		t.Errorf("super chat:\n got %s\nwant %s", enc, want)
	}
	enc = string(app.Encode(r.shown[2]))
	want = `{"id":"yt:J1","kind":"member","author":{"name":"Joiner","color":null,"roles":["member"],"key":"UCj","avatar":null,"badgeUrl":null},` +
		`"parts":[],"system":"Welcome to Bench Crew!"}`
	if enc != want {
		t.Errorf("member:\n got %s\nwant %s", enc, want)
	}
}

// A nil feed is no feed: the scraper reads as it always has.
func TestNilFeed(t *testing.T) {
	var f *Feed
	if f.Paused("V") || !f.Scraped("V", t0, nil) {
		t.Error("a nil feed got in the way")
	}
	f.Lost()
}

// castwright#555: the engine went live on an Unlisted broadcast no source
// reads (U, on another channel). Its chat goes through the fallback, named
// for the engine's channel, instead of being dropped.
func TestTheEnginesBroadcastIsFollowedWithoutASource(t *testing.T) {
	r := newRig()
	var got []string
	var on Channel
	r.feed.SetFallback(func(video string, ch Channel) app.Handlers {
		on = ch
		return app.Handlers{
			Message: func(f []app.Field) { got = append(got, video+" "+field(f, "id").(string)) },
			Remove:  func(id string) { got = append(got, "remove "+id) },
		}
	})
	if _, ok := r.feed.Live(); ok {
		t.Fatal("live before the feed said anything")
	}
	r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second)
	unlisted := json.RawMessage(strings.Replace(string(msg("L1", 5)), `"video":"V"`, `"video":"U"`, 1))
	r.feed.Message(unlisted)
	r.feed.Delete("L1")
	if want := []string{"U yt:L1", "remove yt:L1"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	if on != (Channel{ID: "UC-cupp", Title: "IamMrCupp"}) {
		t.Errorf("the fallback was told %+v", on)
	}
	l, ok := r.feed.Live()
	if !ok || l.Video != "U" || l.Channel.Title != "IamMrCupp" {
		t.Errorf("live: %+v %v", l, ok)
	}
	if len(r.said) != 1 || !strings.Contains(r.said[0], "(U on IamMrCupp)") {
		t.Errorf("said %q", r.said)
	}
	// Off air: nothing is live, and V's own source would read again.
	r.feed.State("U", "UC-cupp", "IamMrCupp", "stopped", 0)
	if _, ok := r.feed.Live(); ok {
		t.Error("still live after stopped")
	}
}

// castwright#555: while the engine is live on YouTube, every configured
// YouTube scraper waits, whichever video it reads: another video's chat is
// another stream's. Off air they're back.
func TestEveryScraperWaitsWhileTheEngineIsLiveOnYouTube(t *testing.T) {
	r := newRig()
	r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second)
	for _, v := range []string{"V", "U", "OTHER"} {
		if !r.feed.Paused(v) {
			t.Errorf("the scraper on %s isn't paused", v)
		}
	}
	r.now = r.now.Add(81 * time.Second) // the feed went quiet
	if !r.feed.Paused("OTHER") || r.feed.Paused("U") {
		t.Error("the feed went quiet: only the engine's broadcast is read (#249)")
	}
	r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second)
	r.feed.Lost()
	if r.feed.Paused("V") {
		t.Error("still paused after the engine went away")
	}
}

// Without a fallback (and a source that isn't there), a line is dropped as
// before: nothing panics.
func TestNoFallbackNoSource(t *testing.T) {
	r := newRig()
	r.feed.State("U", "", "", "reading", 80*time.Second)
	r.feed.Message(json.RawMessage(strings.Replace(string(msg("L1", 5)), `"video":"V"`, `"video":"U"`, 1)))
	if got := r.ids(); len(got) != 0 {
		t.Fatalf("got %v", got)
	}
}

// The engine's feed has the Data API's message IDs, which the Data API's
// delete takes as they are (#109).
func TestFeedMessagesCarryDataAPIRefs(t *testing.T) {
	r := newRig()
	r.feed.State("V", "", "", "reading", 80*time.Second)
	at := t0.Add(time.Second).Format(time.RFC3339Nano)
	r.feed.Message(json.RawMessage(`{"id":"LCC.abc","at":"` + at + `","video":"V","user":{"id":"UCm","display":"M","roles":[]},"parts":[{"type":"text","text":"hi"}],"kind":"chat","type":"textMessageEvent"}`))
	if len(r.shown) != 1 {
		t.Fatalf("shown %d", len(r.shown))
	}
	if ref, ok := field(r.shown[0], "\x00ref").(hub.Ref); !ok || ref != (hub.Ref{UserID: "UCm", NativeID: "LCC.abc", DataAPI: true}) {
		t.Errorf("ref = %+v", field(r.shown[0], "\x00ref"))
	}
}
