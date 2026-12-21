package app

import (
	"testing"

	"github.com/castwright/chatwright/internal/sources"
)

func TestIgnoredChattersStayOffThePages(t *testing.T) {
	ads := map[string]*fakeAdapter{}
	reader := func(e sources.Entry, h Handlers) (Adapter, string, error) {
		ad := &fakeAdapter{h: h}
		ads[e.Platform] = ad
		return ad, "", nil
	}
	a := newApp(t, map[string]Factory{"twitch": reader, "youtube": reader})
	tw, err := a.AddSource("https://www.twitch.tv/examplechannel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddSource("https://www.youtube.com/watch?v=abcdefghijk"); err != nil {
		t.Fatal(err)
	}
	chat := func(p, id, key string) {
		ads[p].h.Message([]Field{{"id", id}, {"kind", "chat"}, {"author", Author{Name: key, Roles: []string{}, Key: str(key)}}, {"parts", []Part{}}})
	}
	ids := func() (out []string) {
		for _, m := range a.Hub.History() {
			out = append(out, m.ID)
		}
		return out
	}

	chat("twitch", "tw:1", "nightbot")
	chat("twitch", "tw:2", "alice")
	chat("youtube", "yt:1", "UCbotbotbotbotbotbotbotb")
	saved := a.SetIgnore(IgnoreList{Twitch: []string{"@NightBot", " ", "nightbot"}, YouTube: []string{"UCbotbotbotbotbotbotbotb"}})
	if len(saved.Twitch) != 1 || saved.Twitch[0] != "nightbot" || len(saved.YouTube) != 1 {
		t.Fatalf("saved %+v", saved)
	}
	if got := ids(); len(got) != 1 || got[0] != "tw:2" {
		t.Fatalf("adding them didn't clear what they already said: %v", got)
	}

	chat("twitch", "tw:3", "nightbot")
	chat("twitch", "tw:4", "NightBot") // a key in another case is the same login
	chat("youtube", "yt:2", "UCbotbotbotbotbotbotbotb")
	chat("youtube", "yt:3", "ucbotbotbotbotbotbotbotb") // YouTube ids are case-sensitive
	chat("youtube", "yt:4", "nightbot")                 // the Twitch list doesn't reach YouTube
	ads["twitch"].h.Message([]Field{{"id", "tw:5"}, {"kind", "system"}, {"author", Author{Name: "nightbot", Roles: []string{}, Key: str("nightbot")}}, {"parts", []Part{}}, {"system", "nightbot subscribed"}})
	ads["twitch"].h.Message([]Field{{"id", "tw:6"}, {"kind", "chat"}, {"author", []Field{{"name", "x"}, {"roles", []string{}}, {"key", "nightbot"}}}, {"parts", []Part{}}})
	if got := ids(); len(got) != 4 || got[1] != "yt:3" || got[2] != "yt:4" || got[3] != "tw:5" {
		t.Fatalf("history %v, want tw:2 yt:3 yt:4 tw:5", got)
	}

	a.SetIgnore(IgnoreList{Twitch: []string{}, YouTube: []string{}})
	chat("twitch", "tw:7", "nightbot")
	if got := ids(); got[len(got)-1] != "tw:7" {
		t.Errorf("taken off the list, still hidden: %v", got)
	}
	if !a.Ignore().Empty() || a.Store.Ignored(tw.Platform, "nightbot") {
		t.Errorf("list not emptied: %+v", a.Ignore())
	}
}
