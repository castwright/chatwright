package ytfeed

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/config"
	"github.com/castwright/chatwright/internal/hub"
	"github.com/castwright/chatwright/internal/sources"
)

// castwright/chatwright#205: the engine's feed ends or fails while the
// engine is still live. The scraper takes the chat back, but replies stay
// on the engine's broadcast until it says it's off air.
func TestRepliesFollowTheEngineWhateverTheFeedsHealth(t *testing.T) {
	for _, drop := range []string{"ended", "error", "paused", "quiet"} {
		for _, off := range []string{"stopped", "lost"} {
			t.Run(drop+"/"+off, func(t *testing.T) {
				r := newRig()
				if _, ok := r.feed.Following(); ok {
					t.Fatal("following before the feed said anything")
				}
				r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second)
				switch drop {
				case "quiet":
					r.now = r.now.Add(81 * time.Second)
				default:
					r.feed.State("U", "UC-cupp", "IamMrCupp", drop, 10*time.Second)
				}
				if _, ok := r.feed.Live(); ok {
					t.Error("the feed is still in charge")
				}
				// Only the engine's broadcast is read, unless its chat is
				// over (#249).
				if r.feed.Paused("U") || r.feed.Paused("V") != (drop != "ended") {
					t.Errorf("waiting: U %v, V %v", r.feed.Paused("U"), r.feed.Paused("V"))
				}
				if l, ok := r.feed.Uncovered(); !ok || l.Video != "U" {
					t.Errorf("uncovered %+v %v", l, ok)
				}
				l, ok := r.feed.Following()
				if !ok || l.Video != "U" || l.Channel != (Channel{ID: "UC-cupp", Title: "IamMrCupp"}) {
					t.Fatalf("following %+v %v", l, ok)
				}
				switch off {
				case "stopped":
					r.feed.State("U", "UC-cupp", "IamMrCupp", "stopped", 0)
				case "lost":
					r.feed.Lost()
				}
				if l, ok := r.feed.Following(); ok {
					t.Errorf("still following %+v off air", l)
				}
				if _, ok := r.feed.Uncovered(); ok || r.feed.Paused("V") {
					t.Error("off air the scrapers are on their own again")
				}
			})
		}
	}
}

// A newer broadcast takes the pin; a late state from the last one doesn't
// pull it back, and the last one's stopped doesn't drop it.
func TestRepliesMoveToTheNewerBroadcast(t *testing.T) {
	r := newRig()
	r.feed.State("A", "", "", "reading", 80*time.Second)
	r.feed.State("A", "", "", "ended", 0)
	r.feed.State("B", "", "", "reading", 80*time.Second)
	r.feed.State("A", "", "", "error", 10*time.Second)
	r.feed.State("A", "", "", "stopped", 0)
	if l, ok := r.feed.Following(); !ok || l.Video != "B" {
		t.Fatalf("following %+v %v", l, ok)
	}
	var nilFeed *Feed
	if _, ok := nilFeed.Following(); ok {
		t.Error("a nil feed follows something")
	}
}

// The same, through App.Targets as main.go wires it: YouTube replies stay
// on the engine's video after the feed ends, and go back to the dock's
// saved pick once the engine stops.
func TestTargetsStayOnTheEnginesVideoAfterTheFeedEnds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	n := 0
	store := sources.NewStore(config.Load(path), path, sources.Options{NewID: func() string { n++; return "src" + string(rune('0'+n)) }})
	h := hub.New(hub.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	a := &app.App{Store: store, Hub: h, Readers: map[string]app.Factory{
		"youtube": func(sources.Entry, app.Handlers) (app.Adapter, string, error) { return idle{}, "", nil },
	}}
	if _, err := a.AddSource("https://www.youtube.com/@yolo.repair"); err != nil {
		t.Fatal(err)
	}
	saved := a.Targets()["youtube"]
	if saved.SourceID == app.EngineSourceID {
		t.Fatalf("saved pick %+v", saved)
	}

	r := newRig()
	a.EngineLive = func() (string, string, string, bool) {
		l, ok := r.feed.Following()
		return l.Video, l.Channel.ID, l.Channel.Title, ok
	}
	pinned := func(when string) {
		t.Helper()
		yt := a.Targets()["youtube"]
		if !yt.Pinned || yt.SourceID != app.EngineSourceID || yt.VideoID == nil || *yt.VideoID != "U" {
			t.Errorf("%s: target %+v", when, yt)
		}
	}
	r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second)
	pinned("reading")
	r.feed.State("U", "UC-cupp", "IamMrCupp", "ended", 0)
	pinned("after ended")
	r.feed.State("U", "UC-cupp", "IamMrCupp", "stopped", 0)
	if yt := a.Targets()["youtube"]; yt.SourceID != saved.SourceID || yt.Pinned != saved.Pinned || yt.VideoID != nil {
		t.Errorf("off air: target %+v, want the saved pick %+v", yt, saved)
	}
}

type idle struct{}

func (idle) Start() {}
func (idle) Stop()  {}

// #255: the viewer counts hear when the engine's broadcast changes, and only
// then: live on one, moved to another, let go.
func TestFollowChangesAreHeard(t *testing.T) {
	r := newRig()
	heard := 0
	r.feed.SetFollowChanged(func() { heard++ })
	steps := []struct {
		do   func()
		want int
	}{
		{func() { r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second) }, 1},
		{func() { r.feed.State("U", "UC-cupp", "IamMrCupp", "reading", 80*time.Second) }, 1},
		{func() { r.feed.State("U", "UC-cupp", "IamMrCupp", "error", 10*time.Second) }, 1},
		{func() { r.feed.State("W", "UC-cupp", "IamMrCupp", "reading", 80*time.Second) }, 2},
		{func() { r.feed.State("W", "UC-cupp", "IamMrCupp", "stopped", 0) }, 3},
		{func() { r.feed.State("W", "UC-cupp", "IamMrCupp", "reading", 80*time.Second) }, 4},
		{func() { r.feed.Lost() }, 5},
		{func() { r.feed.Lost() }, 5},
	}
	for i, s := range steps {
		s.do()
		if heard != s.want {
			t.Fatalf("step %d: heard %d, want %d", i, heard, s.want)
		}
	}
}
