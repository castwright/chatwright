package app

import (
	"fmt"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
)

func TestTwitchEventsCard(t *testing.T) {
	a := newApp(t, nil)
	if got := fmt.Sprintf("%+v", a.TwitchEvents()); got != "{On:false Kinds:[] State:off Detail:}" {
		t.Fatalf("default = %s", got)
	}
	var heard [][]string
	a.TwitchEventsChanged = func(kinds []string) { heard = append(heard, kinds) }

	st := a.SetTwitchEvents(true)
	if got := fmt.Sprintf("%+v", st); got != "{On:true Kinds:[follow redemption hype_train] State:offline Detail:not running}" {
		t.Fatalf("on = %s", got)
	}
	a.SetTwitchEventsStatus("live", "")
	if got := a.TwitchEvents(); got.State != "live" || got.Detail != "" {
		t.Fatalf("after the reader's status = %+v", got)
	}
	a.SetTwitchEventsStatus("error", "Twitch permission was removed")
	if got := a.TwitchEvents(); got.State != "error" || got.Detail != "Twitch permission was removed" {
		t.Fatalf("error status = %+v", got)
	}

	// off hides the status; on again starts from "not running", not the old error
	if got := a.SetTwitchEvents(false); got.On || got.State != "off" || got.Detail != "" {
		t.Fatalf("off = %+v", got)
	}
	a.SetTwitchEventsStatus("live", "") // a late report from a reader that's stopping
	if got := a.TwitchEvents(); got.State != "off" {
		t.Fatalf("a status shows while off: %+v", got)
	}
	if got := a.SetTwitchEvents(true); got.State != "offline" || got.Detail != "not running" {
		t.Fatalf("on again = %+v", got)
	}
	if got := fmt.Sprint(heard); got != "[[follow redemption hype_train] [] [follow redemption hype_train]]" {
		t.Fatalf("TwitchEventsChanged heard %s", got)
	}
	if heard[1] != nil {
		t.Fatalf("off told %#v, want nil", heard[1])
	}

	// the per-kind switches: the kinds named, a fresh status, the reader told
	a.SetTwitchEventsStatus("error", "old")
	heard = nil
	if got := fmt.Sprintf("%+v", a.SetTwitchEventKinds([]string{"follow", "poll"})); got != "{On:true Kinds:[follow poll] State:offline Detail:not running}" {
		t.Fatalf("kinds = %s", got)
	}
	if got := a.SetTwitchEventKinds(nil); got.On || got.State != "off" {
		t.Fatalf("no kinds = %+v", got)
	}
	if got := fmt.Sprint(heard); got != "[[follow poll] []]" {
		t.Fatalf("TwitchEventsChanged heard %s", got)
	}
}

// The events reader publishes through the Twitch source reading the
// signed-in user's channel, and hears every source change.
func TestTwitchSourceAndSourcesChanged(t *testing.T) {
	var changes int
	var fa *fakeAdapter
	a := newApp(t, map[string]Factory{"twitch": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		fa = &fakeAdapter{h: h}
		return fa, "examplechannel", nil
	}})
	a.SourcesChanged = func() { changes++ }
	if _, ok := a.TwitchSource("examplechannel"); ok {
		t.Fatal("found a source before any was added")
	}
	if _, err := a.AddSource("https://www.youtube.com/@examplechannel/live"); err != nil {
		t.Fatal(err)
	}
	e, err := a.AddSource("https://www.twitch.tv/ExampleChannel")
	if err != nil {
		t.Fatal(err)
	}
	if changes != 2 {
		t.Errorf("changes = %d after two adds", changes)
	}
	for _, login := range []string{"", "other", "youtube"} {
		if _, ok := a.TwitchSource(login); ok {
			t.Errorf("TwitchSource(%q) found one", login)
		}
	}
	h, ok := a.TwitchSource("EXAMPLECHANNEL")
	if !ok {
		t.Fatal("the matching source wasn't found")
	}
	h.Message(EventLine("tw:es:f1", Author{"V", nil, []string{}, str("v")}, "V followed!", Event{}))
	hist := histJSON(a)
	if len(hist) != 1 || hist[0]["source"] != e.ID || hist[0]["channel"] != "examplechannel" || hist[0]["platform"] != "twitch" {
		t.Errorf("history = %v", hist)
	}
	fa.h.Status("live", "")
	if changes != 3 {
		t.Errorf("changes = %d after a status change", changes)
	}
	a.RemoveSource(e.ID)
	if _, ok := a.TwitchSource("examplechannel"); ok {
		t.Error("still found after removal")
	}
}
