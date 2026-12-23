package app

import "testing"

// Channel actions find the engine's broadcast under its own source ID, but
// only while it's live; anything else has to be in the list.
func TestActionSourceAndVideo(t *testing.T) {
	a := newApp(t, nil)
	if _, _, ok := a.ActionSource(EngineSourceID); ok || a.ActionVideo(EngineSourceID) != "" {
		t.Error("an engine source with no engine")
	}
	live := true
	a.EngineLive = func() (string, string, string, bool) { return "VID", "UCowner", "My Channel", live }
	if p, ch, ok := a.ActionSource(EngineSourceID); !ok || p != "youtube" || ch != "My Channel" || a.ActionVideo(EngineSourceID) != "VID" {
		t.Errorf("live: %q %q %v %q", p, ch, ok, a.ActionVideo(EngineSourceID))
	}
	live = false
	if _, _, ok := a.ActionSource(EngineSourceID); ok || a.ActionVideo(EngineSourceID) != "" {
		t.Error("still there after the stream")
	}
	if _, _, ok := a.ActionSource("nope"); ok || a.ActionVideo("nope") != "" {
		t.Error("a source that isn't in the list")
	}
	if _, err := a.AddSource("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	e := a.Store.List()[0]
	if p, ch, ok := a.ActionSource(e.ID); !ok || p != "twitch" || ch != e.Channel {
		t.Errorf("listed: %q %q %v", p, ch, ok)
	}
}
