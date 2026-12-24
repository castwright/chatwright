package emotes

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestDirectory(t *testing.T) {
	now := time.Unix(1000, 0)
	var asked []string
	var fail error
	d := &Directory{
		Logins: func() []string { return []string{"Streamer", "friend", "streamer", "notjoined"} },
		Now:    func() time.Time { return now },
		Twitch: func(_ context.Context, id string) ([]Emote, error) {
			asked = append(asked, id)
			if fail != nil {
				return nil, fail
			}
			return []Emote{{"hype" + id, "https://e/" + id}}, nil
		},
	}
	get := func() string {
		t.Helper()
		b, err := json.Marshal(d.Channels(context.Background()))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := get(); got != "[]" {
		t.Errorf("before joining = %s", got)
	}
	d.Joined("streamer", "11")
	d.Joined("Friend", "22")
	d.Joined("", "33")
	d.Joined("empty", "")

	// Signed out: who they are, and asked again as soon as there's a sign-in.
	fail = ErrSignedOut
	bare := `[{"login":"streamer","id":"11","emotes":[]},{"login":"friend","id":"22","emotes":[]}]`
	if got := get(); got != bare {
		t.Errorf("signed out = %s", got)
	}
	fail = nil
	full := `[{"login":"streamer","id":"11","emotes":[{"name":"hype11","url":"https://e/11"}]},{"login":"friend","id":"22","emotes":[{"name":"hype22","url":"https://e/22"}]}]`
	for range 3 {
		if got := get(); got != full {
			t.Errorf("signed in = %s", got)
		}
	}
	if len(asked) != 4 {
		t.Errorf("asked %v, want each channel once per state", asked)
	}

	// Twitch down when they're due again: the old ones stay, and it isn't hammered.
	now = now.Add(keepEmotes)
	fail = errors.New("HTTP 500")
	for range 3 {
		if got := get(); got != full {
			t.Errorf("Twitch down = %s", got)
		}
	}
	if len(asked) != 6 {
		t.Errorf("asked %v, want one try each while Twitch is down", asked)
	}
	now = now.Add(retryAfter)
	fail = nil
	get()
	if len(asked) != 8 {
		t.Errorf("asked %v, want another try after a minute", asked)
	}
}
