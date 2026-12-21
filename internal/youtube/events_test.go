package youtube

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
)

// TestItemEvents runs recorded InnerTube actions through the reader and
// checks the typed events it reports, against testdata/youtube/events.json.
func TestItemEvents(t *testing.T) {
	type got struct {
		Line  string    `json:"line"`
		Event app.Event `json:"event"`
	}
	var out []got
	r := &Reader{H: app.Handlers{
		Message: func([]app.Field) {},
		Event:   func(line string, ev app.Event) { out = append(out, got{line, ev}) },
	}, Now: func() time.Time { return time.Date(2026, 12, 8, 20, 0, 0, 0, time.UTC) }}
	r.defaults()
	for _, f := range []string{"actions/paid.json", "actions/members.json", "events/more.json"} {
		raw, err := os.ReadFile("../../testdata/youtube/" + f)
		if err != nil {
			t.Fatal(err)
		}
		var batches []json.RawMessage
		if err := json.Unmarshal(raw, &batches); err != nil {
			t.Fatal(err)
		}
		for _, b := range batches {
			v, err := parse(b)
			if err != nil {
				t.Fatal(err)
			}
			r.handleActions(list(v))
		}
	}
	for i := range out {
		if err := out[i].Event.Validate(); err != nil {
			t.Errorf("%s: %v", out[i].Line, err)
		}
		if out[i].Event.PlatformID == "" {
			out[i].Line = "yt:RANDOM" // the gift without an ID
		}
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	enc.Encode(out)
	const path = "../../testdata/youtube/events.json"
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		os.WriteFile(path, buf.Bytes(), 0o644)
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("events:\n%s\nwant:\n%s", buf.Bytes(), want)
	}
}

func TestParseMoney(t *testing.T) {
	for _, c := range []struct {
		in     string
		micros uint64
		cur    string
	}{
		{"$5.00", 5_000_000, "USD"},
		{"CA$2.79", 2_790_000, "CAD"},
		{"€10,00", 10_000_000, "EUR"},
		{"£1.5", 1_500_000, "GBP"},
		{"¥500", 500_000_000, "JPY"},
		{"₹1,00,000.00", 100_000_000_000, "INR"},
		{"PLN 20.00", 20_000_000, "PLN"},
		{"20,00 zł", 20_000_000, "PLN"},
		{"1.234,50 €", 1_234_500_000, "EUR"},
		{"$1,000", 1_000_000_000, "USD"},
	} {
		m, ok := parseMoney(c.in)
		if !ok || m.Micros != c.micros || m.Currency != c.cur {
			t.Errorf("parseMoney(%q) = %+v %v, want %d %s", c.in, m, ok, c.micros, c.cur)
		}
	}
	for _, bad := range []string{"", "5.00", "a lot", "$", "usd 5", "$5 €", "XX 5"} {
		if m, ok := parseMoney(bad); ok {
			t.Errorf("parseMoney(%q) = %+v, want nothing", bad, m)
		}
	}
}
