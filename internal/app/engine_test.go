package app

import (
	"sync/atomic"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
	"github.com/castwright/chatwright/internal/targets"
)

// castwright#555: the engine is live on a YouTube broadcast no source in the
// list reads. Its chat goes out under the engine's source, named for the
// engine's channel, and YouTube replies go to that broadcast, not to the
// list's channel.
func TestTheEnginesBroadcastHasASourceAndTheReplies(t *testing.T) {
	a := newApp(t, map[string]Factory{"youtube": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		return &fakeAdapter{h: h}, "", nil
	}})
	if _, err := a.AddSource("https://www.youtube.com/@yolo.repair"); err != nil {
		t.Fatal(err)
	}
	before := a.Targets()["youtube"]

	h := a.EngineYouTube("U", "IamMrCupp")
	h.Message([]Field{{"id", "yt:L1"}, {"kind", "chat"}, {"author", []Field{{"name", "Viewer"}, {"key", "UCv"}}},
		{"parts", []Part{{T: "text", V: "hi"}}}})
	hist := histJSON(a)
	if len(hist) != 1 {
		t.Fatalf("history: %v", hist)
	}
	if m := hist[0]; m["source"] != EngineSourceID || m["platform"] != "youtube" || m["channel"] != "IamMrCupp" {
		t.Errorf("published %v", m)
	}

	// Not live: the list decides, as before.
	a.EngineLive = func() (string, string, string, bool) { return "", "", "", false }
	if got := a.Targets()["youtube"]; got.Pinned != before.Pinned || got.SourceID != before.SourceID {
		t.Errorf("off air the target changed: %+v", got)
	}
	// Live: the engine's broadcast, whatever is pinned.
	a.EngineLive = func() (string, string, string, bool) { return "U", "UC-cupp", "IamMrCupp", true }
	yt := a.Targets()["youtube"]
	if !yt.Pinned || yt.SourceID != EngineSourceID || yt.VideoID == nil || *yt.VideoID != "U" ||
		yt.OwnerID == nil || *yt.OwnerID != "UC-cupp" || yt.Key != EngineSourceID+":U" {
		t.Fatalf("target %+v", yt)
	}
	if yt.Choices[0].ID != EngineSourceID || len(yt.Choices) != len(before.Choices)+1 {
		t.Errorf("choices %+v", yt.Choices)
	}
	if tw := a.Targets()["twitch"]; tw.SourceID == EngineSourceID {
		t.Error("Twitch followed the YouTube broadcast")
	}
}

// #250: clearing one platform takes the engine's broadcast's lines too, and
// leaves the other platform's alone.
func TestClearingYouTubeClearsTheEnginesBroadcast(t *testing.T) {
	a := newApp(t, map[string]Factory{"twitch": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		return &fakeAdapter{h: h}, "", nil
	}})
	tw, err := a.AddSource("https://www.twitch.tv/example")
	if err != nil {
		t.Fatal(err)
	}
	say := func(h Handlers, id string) {
		h.Message([]Field{{"id", id}, {"kind", "chat"}, {"author", []Field{{"name", "Viewer"}, {"key", "UCv"}}},
			{"parts", []Part{{T: "text", V: "hi"}}}})
	}
	say(a.EngineYouTube("U", "IamMrCupp"), "yt:L1")
	say(a.handlers(tw.ID, "twitch"), "tw:L1")

	a.ClearPlatform("twitch")
	if h := histJSON(a); len(h) != 1 || h[0]["id"] != "yt:L1" {
		t.Fatalf("after clearing Twitch: %v", h)
	}
	a.ClearPlatform("youtube")
	if h := histJSON(a); len(h) != 0 {
		t.Errorf("after clearing YouTube: %v", h)
	}
}

// #255: the engine is live on an Unlisted broadcast the list's YouTube source
// can't find. The viewer counts take the engine's broadcast; once a source is
// on that broadcast itself, it isn't counted twice; off air it's gone.
func TestViewerCountsTakeTheEnginesBroadcastWhenNoSourceIsOnIt(t *testing.T) {
	var found atomic.Value // the broadcast the list's reader is on
	found.Store("")
	a := newApp(t, map[string]Factory{"youtube": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		return &targetedAdapter{fakeAdapter: fakeAdapter{h: h}, video: &found}, "", nil
	}})
	if _, err := a.AddSource("https://www.youtube.com/@yolo.repair"); err != nil {
		t.Fatal(err)
	}
	youtube := func() (videos []string) {
		for _, s := range a.ViewerSources() {
			if s.Platform == "youtube" {
				videos = append(videos, s.VideoID)
			}
		}
		return videos
	}
	if got := youtube(); len(got) != 1 || got[0] != "" {
		t.Fatalf("no engine: %q", got)
	}
	a.EngineLive = func() (string, string, string, bool) { return "", "", "", false }
	if got := youtube(); len(got) != 1 {
		t.Fatalf("engine off air: %q", got)
	}
	a.EngineLive = func() (string, string, string, bool) { return "UNLISTED01", "UC-cupp", "IamMrCupp", true }
	if got := youtube(); len(got) != 2 || got[0] != "" || got[1] != "UNLISTED01" {
		t.Fatalf("engine live: %q", got)
	}
	found.Store("UNLISTED01") // the reader found it after all (a Public broadcast)
	if got := youtube(); len(got) != 1 || got[0] != "UNLISTED01" {
		t.Fatalf("counted twice: %q", got)
	}
}

type targetedAdapter struct {
	fakeAdapter
	video *atomic.Value
}

func (f *targetedAdapter) Target() targets.Reader {
	return targets.Reader{VideoID: f.video.Load().(string)}
}
