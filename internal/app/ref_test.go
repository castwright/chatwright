package app

import (
	"reflect"
	"testing"
	"time"

	"github.com/castwright/duplexchat/internal/hub"
	"github.com/castwright/duplexchat/internal/sources"
)

var a0 = time.UnixMilli(1700000000000)

// A Ref rides beside the message and never into its JSON (#109): the pages,
// the SSE frames and the engine see exactly what they did before.
func TestRefIsNeverEncoded(t *testing.T) {
	ref := hub.Ref{UserID: "9", NativeID: "abc", RoomID: "1"}
	with := []Field{RefField(ref), {"id", "tw:abc"}, RefField(ref), {"kind", "chat"}, RefField(ref)}
	if got := string(Encode(with)); got != `{"id":"tw:abc","kind":"chat"}` {
		t.Errorf("encoded %s", got)
	}
	m := BuildMsg(with, sources.Entry{ID: "s", Platform: "twitch", Channel: "c"}, a0)
	if m.Ref == nil || *m.Ref != ref {
		t.Errorf("Ref = %+v", m.Ref)
	}
	want := BuildMsg([]Field{{"id", "tw:abc"}, {"kind", "chat"}}, sources.Entry{ID: "s", Platform: "twitch", Channel: "c"}, a0)
	if !reflect.DeepEqual(m.JSON, want.JSON) {
		t.Errorf("JSON with a Ref %s, without %s", m.JSON, want.JSON)
	}
}

// Every published source message reaches Refs with its platform.
func TestRefsHearsPublishedMessages(t *testing.T) {
	ads := map[string]*fakeAdapter{}
	factory := func(e sources.Entry, h Handlers) (Adapter, string, error) {
		ad := &fakeAdapter{h: h}
		ads[e.Platform] = ad
		return ad, "", nil
	}
	a := newApp(t, map[string]Factory{"twitch": factory})
	var heard []string
	a.Refs = func(platform string, m hub.Msg) {
		heard = append(heard, platform+" "+m.ID+" "+m.Ref.NativeID)
	}
	if _, err := a.AddSource("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	ads["twitch"].h.Message([]Field{{"id", "tw:1"}, {"kind", "chat"}, {"author", Author{Name: "A", Roles: []string{}, Key: str("a")}}, {"parts", []Part{}}, RefField(hub.Ref{NativeID: "1"})})
	if !reflect.DeepEqual(heard, []string{"twitch tw:1 1"}) {
		t.Errorf("heard %v", heard)
	}
}
