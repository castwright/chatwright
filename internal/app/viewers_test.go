package app

import (
	"strings"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
)

// #255: another channel in the list is live while the engine is. Its chat is
// held back, and its viewers aren't counted as this stream's.
func TestViewerCountsLeaveOutABroadcastHeldBackForTheEngines(t *testing.T) {
	var made []*ytReader
	a := newApp(t, map[string]Factory{"youtube": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		r := &ytReader{h: h}
		made = append(made, r)
		return r, "", nil
	}})
	for _, link := range []string{"https://www.youtube.com/@yolo.repair", "https://www.youtube.com/@other", "https://www.twitch.tv/example"} {
		if _, err := a.AddSource(link); err != nil {
			t.Fatal(err)
		}
	}
	live, held := true, true
	a.EngineLive = func() (string, string, string, bool) { return "U", "", "", live }
	a.YouTubeHeld = func(string) bool { return held }
	check := func(when, want string) {
		t.Helper()
		var got []string
		for _, s := range a.ViewerSources() {
			got = append(got, s.Platform+":"+s.VideoID)
		}
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %v, want %s", when, got, want)
		}
	}
	made[1].video = "V"
	check("no source on the engine's broadcast", "youtube: youtube: twitch: youtube:U")
	made[0].video = "U"
	check("a source on it", "youtube:U youtube: twitch:")
	held = false // the engine calls the chat over: the other channel's shows again
	check("nobody held back", "youtube:U youtube:V twitch:")
	live, held = false, true
	check("the engine off air", "youtube:U youtube:V twitch:")
}
