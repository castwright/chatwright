package app

import (
	"bufio"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// feed opens path on the app's feed and returns its frames after hello.
func feed(t *testing.T, a *App, path string) <-chan map[string]any {
	t.Helper()
	srv := httptest.NewServer(a.Hub)
	t.Cleanup(srv.Close)
	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() }) // before srv.Close, which waits for it
	out := make(chan map[string]any, 32)
	hello := make(chan struct{})
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			data, ok := strings.CutPrefix(sc.Text(), "data: ")
			var f map[string]any
			if !ok || json.Unmarshal([]byte(data), &f) != nil {
				continue
			}
			if f["type"] == "hello" {
				close(hello)
				continue
			}
			out <- f
		}
	}()
	select {
	case <-hello:
	case <-time.After(2 * time.Second):
		t.Fatal("no hello")
	}
	return out
}

// until reads frames up to and including the line with this ID.
func until(t *testing.T, c <-chan map[string]any, id string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for {
		select {
		case f := <-c:
			out = append(out, f)
			if f["id"] == id {
				return out
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("no %s; got %v", id, out)
		}
	}
}

// #237: a client that asks gets one "event" frame per event, right after its
// chat line, whether the reader reports it beside the line (IRC, YouTube) or
// on it (EventSub). The Castwright adapter still hears of each event once.
func TestFeedEvents(t *testing.T) {
	a := newApp(t, nil)
	e, err := a.AddSource("https://www.twitch.tv/examplechannel")
	if err != nil {
		t.Fatal(err)
	}
	h := a.handlers(e.ID, "twitch")
	asked, page := feed(t, a, "/events?events=1"), feed(t, a, "/events")
	frames, _, stop := a.Hub.Listen(16)
	defer stop()

	who := Author{Name: "ExampleRaider"}
	event := func(kind string) Event {
		return Event{At: "2026-12-24T00:00:00Z", Platform: "twitch", Kind: kind,
			User: EventUser{ID: "123", Login: "exampleraider", Display: "ExampleRaider"}}
	}
	raid := event(KindRaid)
	raid.Amount, raid.Test = ViewersAmount{Viewers: 42}, true
	h.Message([]Field{{"id", "tw:raid"}, {"kind", "system"}, {"author", who}, {"parts", []Part{}}, {"system", "raid"}})
	h.Event("tw:raid", raid)
	h.Message(EventLine("tw:follow", who, "followed", event(KindFollow)))
	h.Message(EventLine("tw:poll", who, "poll", event(KindPoll))) // Chatwright's own kinds stay home
	h.Event("tw:shoutout", event(KindShoutout))
	h.Message([]Field{{"id", "tw:last"}, {"kind", "chat"}, {"author", who}, {"parts", []Part{}}})

	var got []string
	for _, f := range until(t, asked, "tw:last") {
		switch f["type"] {
		case "msg":
			got = append(got, "msg "+f["id"].(string))
		case "event":
			ev := f["event"].(map[string]any)
			got = append(got, "event "+f["line"].(string)+" "+ev["kind"].(string))
			if f["source"] != e.ID || f["platform"] != "twitch" {
				t.Errorf("event frame = %v", f)
			}
			if ev["kind"] == KindRaid && (ev["test"] != true || ev["amount"].(map[string]any)["viewers"] != 42.0) {
				t.Errorf("raid = %v, want 42 viewers and marked as a test", ev)
			}
		}
	}
	want := "msg tw:raid, event tw:raid raid, msg tw:follow, event tw:follow follow, msg tw:poll, msg tw:last"
	if s := strings.Join(got, ", "); s != want {
		t.Errorf("asked got\n%s\nwant\n%s", s, want)
	}
	for _, f := range until(t, page, "tw:last") {
		if f["type"] == "event" {
			t.Errorf("a page that didn't ask got %v", f)
		}
	}

	var notes []string
	for done := false; !done; {
		select {
		case b := <-frames:
			var f struct{ Type, ID, Line string }
			if err := json.Unmarshal(b, &f); err != nil {
				t.Fatal(err)
			}
			if f.Type == "event" {
				notes = append(notes, f.Line)
			}
			done = f.ID == "tw:last"
		case <-time.After(2 * time.Second):
			t.Fatal("no listener frame")
		}
	}
	if s := strings.Join(notes, " "); s != "tw:raid tw:shoutout" {
		t.Errorf("the adapter's notes = %s, want the raid and the shoutout, as before", s)
	}
	for _, m := range histJSON(a) {
		if m["type"] == "event" {
			t.Errorf("history has %v", m)
		}
	}
}
