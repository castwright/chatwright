package sources

import (
	"bytes"
	"fmt"
	"github.com/castwright/chatwright/internal/info"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/castwright/chatwright/internal/config"
	"github.com/castwright/chatwright/internal/golden"
)

// counterIDs matches the golden driver's crypto stub: 00000001, 00000002, …
func counterIDs() func() string {
	n := 0
	return func() string { n++; return fmt.Sprintf("%08d", n) }
}

type goldenCase struct {
	File *string `json:"file"`
	Ops  []struct {
		Add    *string `json:"add"`
		Remove *int    `json:"remove"`
	} `json:"ops"`
}

type goldenOut struct {
	IDs   []string `json:"ids"`
	Steps []struct {
		Saved *string `json:"saved"`
	} `json:"steps"`
}

// Every config case: load what multichat would load, start the sources, apply
// the panel's adds and removes, and save exactly the bytes multichat saved.
func TestConfigGoldens(t *testing.T) {
	entries, err := os.ReadDir(golden.Path("config", "cases"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		name := strings.TrimSuffix(e.Name(), ".json")
		t.Run(name, func(t *testing.T) {
			var in goldenCase
			var want goldenOut
			golden.Load(t, &in, "config", "cases", e.Name())
			golden.Load(t, &want, "config", "golden", e.Name())

			path := filepath.Join(t.TempDir(), "config.json")
			if in.File != nil {
				if err := os.WriteFile(path, []byte(*in.File), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
			s.StartSources()
			for i, op := range in.Ops {
				switch {
				case op.Add != nil:
					s.Add(*op.Add)
				case op.Remove != nil:
					list := s.List()
					s.Remove(list[*op.Remove].ID)
				}
				got, err := os.ReadFile(path)
				wantSaved := want.Steps[i].Saved
				switch {
				case wantSaved == nil && err == nil:
					t.Errorf("op %d: saved a file, multichat didn't", i)
				case wantSaved != nil && err != nil:
					t.Errorf("op %d: nothing saved: %v", i, err)
				case wantSaved != nil && !bytes.Equal(got, []byte(*wantSaved)):
					t.Errorf("op %d: saved\n%s\nwant\n%s", i, got, *wantSaved)
				}
			}
			var ids []string
			for _, en := range s.List() {
				ids = append(ids, en.ID)
			}
			if strings.Join(ids, ",") != strings.Join(want.IDs, ",") {
				t.Errorf("ids = %v, want %v", ids, want.IDs)
			}
		})
	}
}

func TestDetectPlatform(t *testing.T) {
	cases := map[string]string{
		"https://www.twitch.tv/x":         "twitch",
		"twitch.tv/x":                     "twitch",
		"HTTPS://M.TWITCH.TV/x":           "twitch",
		"https://youtube.com/@x":          "youtube",
		"https://www.youtube.com/watch?v": "youtube",
		"youtu.be/AAAAAAAAAAA":            "youtube",
		"https://music.youtube.com/x":     "youtube",
		"https://twitch.tv.evil.example/": "",
		"https://nottwitch.tv/x":          "",
		"https://youtu.be.evil/x":         "",
		"ftp://twitch.tv/x":               "",
		"not a stream":                    "",
		"":                                "",
	}
	for url, want := range cases {
		if got := DetectPlatform(url); got != want {
			t.Errorf("DetectPlatform(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestAddRefusesNonStreams(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if _, err := s.Add("https://example.com/x"); err == nil {
		t.Fatal("want an error for a non-stream link")
	}
	if _, err := os.Stat(path); err == nil {
		t.Error("a refused add saved config.json")
	}
}

// The Twitch client ID /setup saves lands in config.json and survives the
// panel's own saves; clearing it drops the key (server.test.js case 7).
func TestTwitchClientIDSurvivesSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 8787, "twitchClientId": 12345, "sources": []}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if got := s.TwitchClientID(); got != "" {
		t.Fatalf("a non-string client ID reads as %q, want \"\"", got)
	}
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	s.SetTwitchClientID("fakeclientid0123456789abcdefgh")
	if got := s.TwitchClientID(); got != "fakeclientid0123456789abcdefgh" {
		t.Fatalf("TwitchClientID = %q", got)
	}
	if !strings.Contains(read(), `"twitchClientId": "fakeclientid0123456789abcdefgh"`) {
		t.Fatalf("not saved:\n%s", read())
	}
	if _, err := s.Add("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	s.Remove(s.List()[0].ID)
	s.Save()
	if !strings.Contains(read(), `"twitchClientId": "fakeclientid0123456789abcdefgh"`) {
		t.Fatalf("lost on a later save:\n%s", read())
	}
	if _, err := os.Stat(filepath.Join(dir, "secrets.json")); !os.IsNotExist(err) {
		t.Fatalf("secrets.json exists before any sign-in: %v", err)
	}
	s.SetTwitchClientID("")
	if strings.Contains(read(), "twitchClientId") {
		t.Fatalf("an empty client ID is still written:\n%s", read())
	}
}

// Presets saved from the stream info panel land in config.json in the
// source's key order, survive the panel's own saves, and read back as
// presets; an empty list drops the key.
func TestInfoPresetsSurviveSaves(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 8787, "sources": [], "infoPresets": [{"name": "From before", "title": "Kept", "tags": ["a"]}, {"junk": true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if got := info.CleanPresets(s.InfoPresets()); len(got) != 1 || got[0].Name != "From before" {
		t.Fatalf("%+v", got)
	}
	read := func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
	list := append(info.CleanPresets(s.InfoPresets()), info.Preset{Name: "Repair night", Title: "Fixing", Tags: []string{"repair"},
		Category: info.Categories{Twitch: &info.Category{ID: "509670", Name: "Example Category"}}})
	s.SetInfoPresets(list)
	want := `"infoPresets": [
    {
      "name": "From before",
      "title": "Kept",
      "tags": [
        "a"
      ],
      "category": {}
    },
    {
      "name": "Repair night",
      "title": "Fixing",
      "tags": [
        "repair"
      ],
      "category": {
        "twitch": {
          "id": "509670",
          "name": "Example Category"
        }
      }
    }
  ]`
	if !strings.Contains(read(), want) {
		t.Fatalf("saved:\n%s", read())
	}
	// read back as presets, and kept through the panel's own save
	if got := info.CleanPresets(s.InfoPresets()); len(got) != 2 || got[1].Category.Twitch == nil {
		t.Fatalf("%+v", got)
	}
	if _, err := s.Add("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), want) {
		t.Fatalf("lost on a later save:\n%s", read())
	}
	s.SetInfoPresets(nil)
	if strings.Contains(read(), "infoPresets") {
		t.Fatalf("empty list kept the key:\n%s", read())
	}
}

// Twitch events: the panel's switch writes the default kinds, keeps a list
// already in the file, survives the panel's own saves, and off drops the key.
func TestTwitchEventsSurviveSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 3131, "sources": [], "twitchEvents": ["redemption", "future_kind"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if got := fmt.Sprint(s.TwitchEvents()); got != "[redemption future_kind]" {
		t.Fatalf("TwitchEvents = %s", got)
	}
	if _, err := s.Add("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "\"twitchEvents\": [\n    \"redemption\",\n    \"future_kind\"\n  ]") {
		t.Fatalf("lost or changed on a source save:\n%s", read())
	}
	if got := fmt.Sprint(s.SetTwitchEvents(true)); got != "[redemption future_kind]" {
		t.Fatalf("on with a list = %s, want the list kept", got)
	}
	if got := s.SetTwitchEvents(false); got != nil || s.TwitchEvents() != nil || strings.Contains(read(), "twitchEvents") {
		t.Fatalf("off = %v, file:\n%s", got, read())
	}
	if got := fmt.Sprint(s.SetTwitchEvents(true)); got != "[follow redemption hype_train]" {
		t.Fatalf("on from off = %s", got)
	}
	if !strings.Contains(read(), `"hype_train"`) {
		t.Fatalf("not saved:\n%s", read())
	}
	// the returned list is a copy
	s.SetTwitchEvents(true)[0] = "x"
	if s.TwitchEvents()[0] != "follow" {
		t.Fatal("SetTwitchEvents returned the store's own list")
	}

	// the panel's per-kind switches save exactly what's named, cleaned
	if got := fmt.Sprint(s.SetTwitchEventKinds([]string{" Poll", "follow", "poll", ""})); got != "[poll follow]" {
		t.Fatalf("kinds = %s", got)
	}
	if !strings.Contains(read(), "\"twitchEvents\": [\n    \"poll\",\n    \"follow\"\n  ]") {
		t.Fatalf("not saved:\n%s", read())
	}
	if got := s.SetTwitchEventKinds(nil); got != nil || s.TwitchEvents() != nil || strings.Contains(read(), "twitchEvents") {
		t.Fatalf("no kinds = %v, file:\n%s", got, read())
	}
}

func TestIgnoreSurvivesSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 3131, "sources": [], "ignore": {"twitch": ["Nightbot", "@moobot", 7], "youtube": ["UCx"], "kick": ["later"]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	read := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if got := fmt.Sprintf("%v %v", s.Ignore().Twitch, s.Ignore().YouTube); got != "[nightbot moobot] [UCx]" {
		t.Fatalf("Ignore = %s", got)
	}
	if !s.Ignored("twitch", "NIGHTBOT") || !s.Ignored("youtube", "UCx") || s.Ignored("youtube", "ucx") || s.Ignored("twitch", "UCx") {
		t.Error("Ignored matched wrong")
	}
	if _, err := s.Add("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(read(), "\"ignore\": {\n    \"twitch\": [\n      \"nightbot\",\n      \"moobot\"\n    ],\n    \"youtube\": [\n      \"UCx\"\n    ]\n  }\n}") {
		t.Fatalf("lost or changed on a source save:\n%s", read())
	}
	s.SetIgnore(config.Ignore{Twitch: []string{"fossabot"}})
	if s.Ignored("twitch", "nightbot") || !s.Ignored("twitch", "fossabot") || strings.Contains(read(), "youtube\": [") {
		t.Errorf("SetIgnore didn't replace both lists:\n%s", read())
	}
	s.SetIgnore(config.Ignore{})
	if strings.Contains(read(), "ignore") {
		t.Errorf("an empty list should leave the key out:\n%s", read())
	}
}

// Channel actions (#109): off until switched on, saved per platform, kept
// through the panel's other saves, and a platform this version doesn't know
// survives.
func TestActionsSurviveSaves(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(`{"port": 3131, "sources": [], "actions": {"kick": true, "youtube": false}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	read := func() string { b, _ := os.ReadFile(path); return string(b) }
	s := NewStore(config.Load(path), path, Options{NewID: counterIDs()})
	if s.ActionOn("twitch") || s.ActionOn("youtube") {
		t.Fatal("on by default")
	}
	s.SetAction("twitch", true)
	if !s.ActionOn("twitch") || !strings.Contains(read(), "\"actions\": {\n    \"kick\": true,\n    \"twitch\": true\n  }") {
		t.Fatalf("on:\n%s", read())
	}
	if _, err := s.Add("https://www.twitch.tv/examplechannel"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `"twitch": true`) {
		t.Fatalf("lost on a source save:\n%s", read())
	}
	s.SetAction("twitch", false)
	s.SetAction("kick", false)
	if s.ActionOn("twitch") || strings.Contains(read(), "actions") {
		t.Fatalf("off:\n%s", read())
	}
}
