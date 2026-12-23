package app

import "testing"

func video(a *App, id string) string { v, o := a.ActionVideo(id); return v + "/" + o }

// Channel actions find the engine's broadcast under its own source ID, but
// only while it's live; anything else has to be in the list.
func TestActionSourceAndVideo(t *testing.T) {
	a := newApp(t, nil)
	if _, _, ok := a.ActionSource(EngineSourceID); ok || video(a, EngineSourceID) != "/" {
		t.Error("an engine source with no engine")
	}
	live := true
	a.EngineLive = func() (string, string, string, bool) { return "VID", "UCowner", "My Channel", live }
	if p, ch, ok := a.ActionSource(EngineSourceID); !ok || p != "youtube" || ch != "My Channel" || video(a, EngineSourceID) != "VID/UCowner" {
		t.Errorf("live: %q %q %v %q", p, ch, ok, video(a, EngineSourceID))
	}
	live = false
	if _, _, ok := a.ActionSource(EngineSourceID); ok || video(a, EngineSourceID) != "/" {
		t.Error("still there after the stream")
	}
	if _, _, ok := a.ActionSource("nope"); ok || video(a, "nope") != "/" {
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
