package app

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
)

// #266: one reader listens for removals on the engine's broadcast while it's
// live, and shows nothing.
func TestTheRemovalReaderFollowsTheEnginesBroadcast(t *testing.T) {
	var made []*ytReader
	a := newApp(t, nil)
	a.removalsLook() // no engine: nothing to read
	a.RemovalReader = func(e sources.Entry, h Handlers) (Adapter, string, error) {
		if strings.HasSuffix(e.URL, "=bad") {
			return nil, "", errors.New("no")
		}
		r := &ytReader{url: e.URL, h: h}
		made = append(made, r)
		return r, "", nil
	}
	video := ""
	a.EngineLive = func() (string, string, string, bool) { return video, "", "", video != "" }
	var gone []string
	a.YouTubeRemoved = func(v, id string) { gone = append(gone, v+" "+id) }
	a.YouTubeBanned = func(v, user string) { gone = append(gone, v+" all of "+user) }

	a.removalsLook()
	if len(made) != 0 {
		t.Fatal("a reader with the engine off air")
	}
	video = "U"
	a.removalsLook()
	a.removalsLook()
	if len(made) != 1 || !strings.HasSuffix(made[0].url, "watch?v=U") {
		t.Fatalf("%d readers, want one on U", len(made))
	}
	made[0].line("yt:1")
	made[0].h.Remove("yt:1")
	made[0].h.RemoveAuthor("UCx")
	made[0].h.Status("offline", "")
	made[0].h.Meta("U's channel")
	made[0].h.Clear()
	if want := []string{"U 1", "U all of UCx"}; !reflect.DeepEqual(gone, want) {
		t.Errorf("passed on %v, want %v", gone, want)
	}
	if n := len(histJSON(a)); n != 0 {
		t.Errorf("it showed %d messages", n)
	}

	video = "W"
	a.removalsLook()
	if len(made) != 2 || !made[0].stopped || !strings.HasSuffix(made[1].url, "watch?v=W") {
		t.Fatal("it didn't move with the engine")
	}
	video = ""
	a.removalsLook()
	if !made[1].stopped {
		t.Error("it kept reading after the engine went off air")
	}
	video = "bad"
	a.removalsLook()
	video = ""
	a.removalsLook()
}
