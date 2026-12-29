package app

import (
	"strings"
	"testing"

	"github.com/castwright/chatwright/internal/sources"
	"github.com/castwright/chatwright/internal/targets"
)

type ytReader struct {
	url     string
	h       Handlers
	video   string
	stopped bool
}

func (r *ytReader) Start()                 {}
func (r *ytReader) Stop()                  { r.stopped = true }
func (r *ytReader) Target() targets.Reader { return targets.Reader{VideoID: r.video} }
func (r *ytReader) line(id string) {
	r.h.Message([]Field{{"id", id}, {"kind", "chat"}, {"author", []Field{{"name", "V"}, {"key", "UCv"}}}, {"parts", []Part{{T: "text", V: "hi"}}}})
}

// #249: the engine is live on U with its feed out of quota.
func TestTheStandInReadsTheEnginesBroadcastWhenNoSourceDoes(t *testing.T) {
	var made []*ytReader
	a := newApp(t, map[string]Factory{"youtube": func(e sources.Entry, h Handlers) (Adapter, string, error) {
		r := &ytReader{url: e.URL, h: h}
		made = append(made, r)
		return r, "", nil
	}})
	if _, err := a.AddSource("https://www.youtube.com/@yolo.repair"); err != nil {
		t.Fatal(err)
	}
	source := made[0]
	source.video = "V"
	uncovered := true
	a.EngineUncovered = func() (string, string, bool) { return "U", "IamMrCupp", uncovered }
	look := func(n int) {
		for range n {
			a.standInLook()
		}
	}

	// A source that's reading U a moment later needs no stand-in.
	look(standInAfter - 1)
	source.video = "U"
	look(5)
	if len(made) != 1 {
		t.Fatalf("%d readers with a source on the broadcast", len(made))
	}
	source.line("yt:1")
	// The source moves off it: one stand-in, on U, once.
	source.video = "V"
	look(10)
	if len(made) != 2 || !strings.HasSuffix(made[1].url, "watch?v=U") {
		t.Fatalf("%d readers, want one stand-in on U", len(made))
	}
	stand := made[1]
	stand.line("yt:1") // the source showed it
	stand.line("yt:2")
	// The source comes back, its backlog with it.
	source.video = "U"
	look(1)
	if !stand.stopped {
		t.Error("the stand-in still reads beside the source")
	}
	source.line("yt:2")
	source.line("yt:3")
	var got []string
	for _, m := range histJSON(a) {
		got = append(got, m["id"].(string)+" "+m["source"].(string))
	}
	src := a.Store.List()[0].ID
	if want := "yt:1 " + src + ",yt:2 " + EngineSourceID + ",yt:3 " + src; strings.Join(got, ",") != want {
		t.Errorf("shown %v, want %s", got, want)
	}

	// The feed is reading again, or the engine is off air: no stand-in.
	source.video = "V"
	look(standInAfter)
	uncovered = false
	look(1)
	if len(made) != 3 || !made[2].stopped {
		t.Error("the stand-in outlived the need for it")
	}
}
