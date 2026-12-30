package app

import (
	"reflect"
	"strings"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
	"github.com/castwright/chatwright/internal/viewers"
)

// keyedReader is a YouTube reader that knows its interface key.
type keyedReader struct{ ytReader }

func (r *keyedReader) InnerTube() (string, string) { return "KEY", "2.9" }

// #255: the viewer counts follow the engine's broadcast, as chat does.
func TestTheEnginesBroadcastIsCounted(t *testing.T) {
	var made []*keyedReader
	a := newApp(t, map[string]Factory{"youtube": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		r := &keyedReader{ytReader{h: h}}
		made = append(made, r)
		return r, "", nil
	}})
	engine, held := "", false
	a.EngineLive = func() (string, string, string, bool) { return engine, "", "", engine != "" }
	a.YouTubeHeld = func(string) bool { return held }
	check := func(when string, want ...viewers.Source) {
		t.Helper()
		if got := a.ViewerSources(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", when, got, want)
		}
	}
	on := func(video string) viewers.Source {
		return viewers.Source{Platform: "youtube", VideoID: video, APIKey: "KEY", ClientVersion: "2.9"}
	}

	engine = "U"
	check("nothing in the list", viewers.Source{Platform: "youtube", VideoID: "U"})
	engine = ""
	for _, link := range []string{"https://www.youtube.com/@yolo.repair", "https://www.youtube.com/@other"} {
		if _, err := a.AddSource(link); err != nil {
			t.Fatal(err)
		}
	}
	check("nobody live", on(""), on(""))

	// Unlisted: no source finds it.
	engine, held = "U", true
	check("no source on the engine's broadcast", on(""), on(""), on("U"))
	// Another channel in the list is live: its chat is held back, and its
	// viewers aren't this stream's.
	made[1].video = "V"
	check("another channel live too", on(""), on(""), on("U"))
	// A source has it: counted once.
	made[0].video = "U"
	check("a source on the engine's broadcast", on("U"), on(""))
	// The engine calls the chat over and the other channel's shows again.
	held = false
	check("nobody held back", on("U"), on("V"))
	engine = ""
	check("the engine off air", on("U"), on("V"))
}

// A Twitch source has no broadcast to hold back.
func TestTwitchIsCountedWhateverTheEngineIsOn(t *testing.T) {
	a := newApp(t, nil)
	if _, err := a.AddSource("https://www.twitch.tv/example"); err != nil {
		t.Fatal(err)
	}
	a.EngineLive = func() (string, string, string, bool) { return "U", "", "", true }
	a.YouTubeHeld = func(string) bool { return true }
	var got []string
	for _, s := range a.ViewerSources() {
		got = append(got, s.Platform+":"+s.VideoID)
	}
	if want := "twitch:,youtube:U"; strings.Join(got, ",") != want {
		t.Errorf("sources %v, want %s", got, want)
	}
}
