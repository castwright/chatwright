package castwright

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/hub"
)

func note(line string, ev app.Event) []byte {
	b, _ := json.Marshal(app.EventNote{Type: "event", Source: "tw1", Platform: ev.Platform, Line: line, Event: ev})
	return b
}

func callsJSON(calls []outCall) string {
	var out []string
	for _, c := range calls {
		b, _ := json.Marshal(c.params)
		out = append(out, c.method+" "+c.scope+" "+c.slot+" "+string(b))
	}
	return strings.Join(out, "\n")
}

var bits = uint64(150)

var cheer = app.Event{PlatformID: "c1", At: "2026-12-08T20:00:00Z", Platform: "twitch", Kind: app.KindCheer,
	User: app.EventUser{ID: "22228", Login: "cheerer", Display: "Cheerer"}, Amount: app.BitsAmount{Bits: 150}, UsdCents: &bits, Message: "Cheer150 nice"}

var superChat = app.Event{PlatformID: "S1", At: "2026-12-08T20:00:00Z", Platform: "youtube", Kind: app.KindSuperChat,
	User: app.EventUser{ID: "UCrich", Display: "Rich Viewer"}, Amount: app.MoneyAmount{Micros: 5_000_000, Currency: "USD"}}

func TestEventMapper(t *testing.T) {
	m := newEventMapper(func(s string) string { return map[string]string{"tw1": "twitch", "yt1": "youtube"}[s] })
	check := func(what string, raw []byte, want string) {
		t.Helper()
		calls := m.mapFrame(raw)
		for _, c := range calls {
			m.sent(c)
		}
		if got := callsJSON(calls); got != want {
			t.Errorf("%s:\n got %s\nwant %s", what, got, want)
		}
	}
	check("a cheer", note("tw:c1", cheer),
		`stream-events.publish events:publish:twitch events.twitch {"platform_id":"c1","at":"2026-12-08T20:00:00Z","platform":"twitch","kind":"cheer","user":{"id":"22228","login":"cheerer","display":"Cheerer"},"amount":{"bits":150},"message":"Cheer150 nice","usd_cents":150}`)
	check("a Super Chat", note("yt:S1", superChat),
		`stream-events.publish events:publish:youtube events.youtube {"platform_id":"S1","at":"2026-12-08T20:00:00Z","platform":"youtube","kind":"super_chat","user":{"id":"UCrich","display":"Rich Viewer"},"amount":{"micros":5000000,"currency":"USD"}}`)
	test := cheer
	test.Test = true
	check("a test event", note("tw:t1", test), "")
	poll := cheer
	poll.Kind, poll.Amount = "poll", nil
	check("a kind only Chatwright knows", note("tw:p1", poll), "")
	check("an EventSub line", []byte(`{"type":"msg","id":"tw:es:f1","kind":"system","source":"tw2","platform":"twitch","event":{"platform_id":"f1","at":"2026-12-08T20:00:00Z","platform":"twitch","kind":"follow","user":{"id":"9","login":"newfan","display":"NewFan"}}}`),
		`stream-events.publish events:publish:twitch events.twitch {"platform_id":"f1","at":"2026-12-08T20:00:00Z","platform":"twitch","kind":"follow","user":{"id":"9","login":"newfan","display":"NewFan"}}`)
	check("a redemption, with its reward", []byte(`{"type":"msg","id":"tw:es:r1","kind":"system","source":"tw2","platform":"twitch","event":{"platform_id":"r1","at":"2026-12-08T20:00:00Z","platform":"twitch","kind":"redemption","user":{"id":"9","login":"newfan","display":"NewFan"},"reward":{"id":"92af127c","title":"Hydrate"}}}`),
		`stream-events.publish events:publish:twitch events.twitch {"platform_id":"r1","at":"2026-12-08T20:00:00Z","platform":"twitch","kind":"redemption","user":{"id":"9","login":"newfan","display":"NewFan"},"reward":{"id":"92af127c","title":"Hydrate"}}`)
	check("a chat line without an event", []byte(`{"type":"msg","id":"tw:x","kind":"chat","source":"tw1","platform":"twitch"}`), "")

	check("the cheer's message deleted", []byte(`{"type":"remove","id":"tw:c1"}`),
		`stream-events.remove events:publish:twitch events.twitch {"platform":"twitch","user":{"id":"22228","login":"cheerer"},"message_id":"c1"}`)
	check("a resub's text line deleted", []byte(`{"type":"remove","id":"tw:c1:msg"}`),
		`stream-events.remove events:publish:twitch events.twitch {"platform":"twitch","user":{"id":"22228","login":"cheerer"},"message_id":"c1"}`)
	check("the Super Chat deleted", []byte(`{"type":"remove","id":"yt:S1"}`),
		`stream-events.remove events:publish:youtube events.youtube {"platform":"youtube","user":{"id":"UCrich"},"event_id":"S1"}`)
	check("a line that wasn't an event", []byte(`{"type":"remove","id":"tw:other"}`), "")

	check("a ban on Twitch", []byte(`{"type":"removeAuthor","source":"tw1","key":"cheerer"}`),
		`stream-events.remove events:publish:twitch events.twitch {"platform":"twitch","user":{"id":"22228","login":"cheerer"}}`)
	check("a ban on Twitch of someone with no events", []byte(`{"type":"removeAuthor","source":"tw1","key":"lurker"}`), "")
	check("a ban on YouTube", []byte(`{"type":"removeAuthor","source":"yt1","key":"UCany"}`),
		`stream-events.remove events:publish:youtube events.youtube {"platform":"youtube","user":{"id":"UCany"}}`)
	check("a ban from an unknown source", []byte(`{"type":"removeAuthor","source":"zz","key":"x"}`), "")
	check("a clear", []byte(`{"type":"clear","source":"tw1"}`), "")

	check("viewers", []byte(`{"type":"viewers","viewers":{"twitch":{"state":"none","count":null},"youtube":{"state":"live","count":1234}}}`),
		"data.set data:write:own viewers.twitch {\"key\":\"viewers.twitch\",\"value\":null}\n"+
			`data.set data:write:own viewers.youtube {"key":"viewers.youtube","value":1234}`)
	check("the same viewers", []byte(`{"type":"viewers","viewers":{"twitch":{"state":"none","count":null},"youtube":{"state":"live","count":1234}}}`), "")
	check("a count it couldn't read", []byte(`{"type":"viewers","viewers":{"youtube":{"state":"unknown","count":null}}}`), "")
	check("the stream ended", []byte(`{"type":"viewers","viewers":{"youtube":{"state":"offline","count":null}}}`),
		`data.set data:write:own viewers.youtube {"key":"viewers.youtube","value":null}`)
}

// Over the socket: events go out only for the platforms this copy is the
// events provider for, counts only where it's the viewers provider.
func TestEventsOverTheSocket(t *testing.T) {
	r := newRig(t, Attached, []string{"chat.twitch", "events.twitch", "viewers.youtube"}, nil)
	r.connected()
	r.expectPublish(func(i int) hub.Msg { return twitchMsg("warm-" + string(rune('a'+i))) })

	r.feed.Notify(app.EventNote{Type: "event", Source: "yt1", Platform: "youtube", Line: "yt:S1", Event: superChat})
	r.feed.Notify(app.EventNote{Type: "event", Source: "tw1", Platform: "twitch", Line: "tw:c1", Event: cheer})
	call, ok := r.engine.NextCall("stream-events.publish", 2*time.Second)
	if !ok || !strings.Contains(string(call.Params), `"platform_id":"c1"`) {
		t.Fatalf("expected the cheer only, got %s", call.Params)
	}

	n := 4321.0
	r.feed.Viewers(hub.ViewerCounts{Twitch: hub.Count{State: "live", Count: &n}, YouTube: hub.Count{State: "live", Count: &n}})
	call, ok = r.engine.NextCall("data.set", 2*time.Second)
	if !ok || string(call.Params) != `{"key":"viewers.youtube","value":4321}` {
		t.Fatalf("data.set = %s, want viewers.youtube only", call.Params)
	}

	r.feed.RemoveAuthor("tw1", "cheerer")
	call, ok = r.engine.NextCall("stream-events.remove", 2*time.Second)
	if !ok || string(call.Params) != `{"platform":"twitch","user":{"id":"22228","login":"cheerer"}}` {
		t.Fatalf("stream-events.remove = %s", call.Params)
	}
	time.Sleep(100 * time.Millisecond)
	for _, c := range r.engine.Calls() {
		if strings.Contains(string(c.Params), "UCrich") || strings.Contains(string(c.Params), "viewers.twitch") {
			t.Fatalf("published for a slot it doesn't hold: %s %s", c.Method, c.Params)
		}
	}
}
