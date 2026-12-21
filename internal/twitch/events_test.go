package twitch

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
)

// TestIRCEvents runs recorded IRC lines through the reader and checks the
// typed events it reports, against testdata/twitch/events/usernotice.json.
func TestIRCEvents(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/twitch/events/usernotice.irc")
	if err != nil {
		t.Fatal(err)
	}
	type got struct {
		Line  string    `json:"line"`
		Event app.Event `json:"event"`
	}
	var out []got
	var lines []string
	r := &Reader{
		Channel: "examplechannel",
		Now:     func() time.Time { return time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC) },
		H: app.Handlers{
			Message: func(f []app.Field) { lines = append(lines, f[0].Value.(string)) },
			Event:   func(line string, ev app.Event) { out = append(out, got{line, ev}) },
		},
	}
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		r.handle(l)
	}
	for _, g := range out {
		if err := g.Event.Validate(); err != nil {
			t.Errorf("%s: %v", g.Line, err)
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetIndent("", "  ")
	enc.Encode(out)
	want, err := os.ReadFile("../../testdata/twitch/events/usernotice.json")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		os.WriteFile("../../testdata/twitch/events/usernotice.json", buf.Bytes(), 0o644)
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("events:\n%s\nwant:\n%s", buf.Bytes(), want)
	}
}

// TestIRCEventsNeedAListener: without Handlers.Event the reader reports
// nothing and shows the same lines.
func TestIRCEventsNeedAListener(t *testing.T) {
	var n int
	r := &Reader{Channel: "examplechannel", H: app.Handlers{Message: func([]app.Field) { n++ }}}
	r.handle(`@bits=10;id=x1;user-id=1;tmi-sent-ts=1 :a!a@a PRIVMSG #examplechannel :Cheer10`)
	if n != 1 {
		t.Fatalf("lines = %d, want 1", n)
	}
}
