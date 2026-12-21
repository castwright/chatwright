package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func write(t *testing.T, s string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoad(t *testing.T) {
	if c := Load(filepath.Join(t.TempDir(), "missing.json")); c.Host != "127.0.0.1" || c.Port != float64(3131) || len(c.Sources) != 0 {
		t.Errorf("missing file: %+v", c)
	}
	for _, s := range []string{`{"port":`, `[1,2]`, `"text"`, `null`, ``} {
		if c := Load(write(t, s)); c.Host != "127.0.0.1" {
			t.Errorf("%q: not defaults: %+v", s, c)
		}
	}
	c := Load(write(t, "\ufeff{\"host\":null,\"port\":\"4000\",\"sources\":{\"url\":\"x\"},\"twitchClientId\":\"id\"}"))
	if c.Host != nil || c.Port != "4000" || len(c.Sources) != 0 || c.TwitchClientID != "id" {
		t.Errorf("BOM file: %+v", c)
	}
}

func TestEncodeMatchesJSONStringify(t *testing.T) {
	got, err := Encode(Object{{"a", "x & <y>"}, {"b", []any{}}, {"c", Object{}}, {"d", []SourceRef{{"1", "u"}}}})
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"a\": \"x & <y>\",\n  \"b\": [],\n  \"c\": {},\n  \"d\": [\n    {\n      \"id\": \"1\",\n      \"url\": \"u\"\n    }\n  ]\n}"
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestWriteKeepsMode(t *testing.T) {
	p := write(t, "{}")
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := (Saved{Host: "h", Port: float64(1)}).Write(p); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 && os.PathSeparator == '/' {
		t.Errorf("mode = %v, want 0600", fi.Mode().Perm())
	}
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".config.json.*"))
	if len(left) != 0 {
		t.Errorf("temp files left behind: %v", left)
	}
}

func TestTruthy(t *testing.T) {
	yes := []any{"x", float64(1), float64(-1), true, map[string]any{}, []any{}}
	no := []any{nil, "", float64(0), false}
	for _, v := range yes {
		if !Truthy(v) {
			t.Errorf("Truthy(%#v) = false", v)
		}
	}
	for _, v := range no {
		if Truthy(v) {
			t.Errorf("Truthy(%#v) = true", v)
		}
	}
}

func TestAppDir(t *testing.T) {
	exe := func() (string, error) { return filepath.FromSlash("/opt/chatwright/chatwright"), nil }
	env := map[string]string{}
	getenv := func(k string) string { return env[k] }
	if d, _ := AppDir(getenv, exe); d != filepath.FromSlash("/opt/chatwright") {
		t.Errorf("default = %q", d)
	}
	env["MULTICHAT_DIR"] = "/old"
	if d, _ := AppDir(getenv, exe); d != "/old" {
		t.Errorf("MULTICHAT_DIR = %q", d)
	}
	env["DUPLEXCHAT_DIR"] = "/older-name"
	if d, _ := AppDir(getenv, exe); d != "/older-name" {
		t.Errorf("DUPLEXCHAT_DIR over MULTICHAT_DIR = %q", d)
	}
	env["CHATWRIGHT_DIR"] = "/new"
	if d, _ := AppDir(getenv, exe); d != "/new" {
		t.Errorf("CHATWRIGHT_DIR first = %q", d)
	}
	if _, err := AppDir(func(string) string { return "" }, func() (string, error) { return "", errors.New("no") }); err == nil {
		t.Error("want the executable lookup's error")
	}
}

func TestTwitchEventKinds(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, "[]"},
		{false, "[]"},
		{"follow", "[]"},
		{float64(1), "[]"},
		{map[string]any{"follow": true}, "[]"},
		{[]any{}, "[]"},
		{true, "[follow redemption hype_train]"},
		{[]any{" Follow ", "follow", "", 3, nil, "poll"}, "[follow poll]"},
		{[]string{"redemption", "REDEMPTION"}, "[redemption]"},
	}
	for _, c := range cases {
		if got := fmt.Sprint(TwitchEventKinds(c.in)); got != c.want {
			t.Errorf("TwitchEventKinds(%#v) = %s, want %s", c.in, got, c.want)
		}
	}
	// the defaults can't be changed through a returned list
	TwitchEventKinds(true)[0] = "x"
	if DefaultTwitchEvents[0] != "follow" {
		t.Fatal("TwitchEventKinds(true) shares DefaultTwitchEvents")
	}
}

func TestTwitchEventsLoadAndSave(t *testing.T) {
	c := Load(write(t, `{"twitchEvents":["follow"]}`))
	if fmt.Sprint(TwitchEventKinds(c.TwitchEvents)) != "[follow]" {
		t.Errorf("loaded %#v", c.TwitchEvents)
	}
	got, err := Encode(Saved{Host: "h", Port: float64(1), ReplyTo: Object{{"twitch", "a"}}, TwitchEvents: []string{"follow"}}.Object())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(got), "\"replyTo\": {\n    \"twitch\": \"a\"\n  },\n  \"twitchEvents\": [\n    \"follow\"\n  ]\n}") {
		t.Errorf("twitchEvents isn't written last:\n%s", got)
	}
	got, _ = Encode(Saved{Host: "h", Port: float64(1), TwitchEvents: []string{}}.Object())
	if strings.Contains(string(got), "twitchEvents") {
		t.Errorf("an empty list is written:\n%s", got)
	}
}

func TestIgnoreLists(t *testing.T) {
	got := IgnoreLists(map[string]any{"twitch": []any{" @NightBot ", "nightbot", "", 3, "moobot"}, "youtube": []any{"UCabc", "UCabc", " UCdef "}})
	if fmt.Sprint(got.Twitch) != "[nightbot moobot]" || fmt.Sprint(got.YouTube) != "[UCabc UCdef]" {
		t.Errorf("cleaned to %+v", got)
	}
	for _, v := range []any{nil, true, "nightbot", []any{"nightbot"}, map[string]any{"twitch": "nightbot"}} {
		if g := IgnoreLists(v); !g.Empty() || g.Twitch == nil || g.YouTube == nil {
			t.Errorf("IgnoreLists(%#v) = %#v, want two empty lists", v, g)
		}
	}
	if !got.Has("twitch", "NIGHTBOT") || got.Has("youtube", "ucabc") || got.Has("kick", "nightbot") {
		t.Error("Has matched wrong")
	}
}

func TestIgnoreLoadAndSave(t *testing.T) {
	c := Load(write(t, `{"ignore":{"twitch":["nightbot"]}}`))
	if fmt.Sprint(IgnoreLists(c.Ignore).Twitch) != "[nightbot]" {
		t.Errorf("loaded %#v", c.Ignore)
	}
	got, err := Encode(Saved{Host: "h", Port: float64(1), TwitchEvents: []string{"follow"}, Ignore: Ignore{YouTube: []string{"UCx"}}}.Object())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(got), "\"twitchEvents\": [\n    \"follow\"\n  ],\n  \"ignore\": {\n    \"youtube\": [\n      \"UCx\"\n    ]\n  }\n}") {
		t.Errorf("ignore isn't written last, or writes an empty platform:\n%s", got)
	}
	got, _ = Encode(Saved{Host: "h", Port: float64(1), Ignore: Ignore{Twitch: []string{}, YouTube: []string{}}}.Object())
	if strings.Contains(string(got), "ignore") {
		t.Errorf("empty lists should leave the key out:\n%s", got)
	}
}

// #171: themes is a Chatwright key, read and written like ignore.
func TestThemeChoices(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want Object
	}{
		{nil, nil},
		{"minimal", nil},
		{map[string]any{}, nil},
		{map[string]any{"overlay": "minimal", "dock": "light"}, Object{{"overlay", "minimal"}, {"dock", "light"}}},
		{map[string]any{"dock": "light", "overlay": " minimal "}, Object{{"overlay", "minimal"}, {"dock", "light"}}},
		{map[string]any{"overlay": "default", "dock": 3, "panel": "x"}, nil},
		{Object{{"dock", "light"}}, Object{{"dock", "light"}}},
	} {
		if got := ThemeChoices(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ThemeChoices(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	c := Object{{"overlay", "minimal"}}
	if c.Theme("overlay") != "minimal" || c.Theme("dock") != DefaultTheme {
		t.Errorf("Theme: %q %q", c.Theme("overlay"), c.Theme("dock"))
	}
}

func TestThemesRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := (Saved{Sources: nil}).Write(path); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "themes") {
		t.Errorf("no themes chosen still wrote the key:\n%s", b)
	}
	if err := (Saved{Themes: Object{{"overlay", "minimal"}}}).Write(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "\"themes\": {\n    \"overlay\": \"minimal\"\n  }") {
		t.Errorf("written:\n%s", b)
	}
	if got := ThemeChoices(Load(path).Themes); !reflect.DeepEqual(got, Object{{"overlay", "minimal"}}) {
		t.Errorf("read back: %v", got)
	}
}

// actions (#109): only true counts, unknown platforms survive, sorted from a
// map, and nothing on leaves the key out.
func TestActionPlatforms(t *testing.T) {
	for _, tc := range []struct {
		in   any
		want Object
	}{
		{nil, nil},
		{true, nil},
		{map[string]any{"twitch": false, "youtube": "yes"}, nil},
		{map[string]any{"youtube": true, "twitch": true, "kick": true, "": true}, Object{{"kick", true}, {"twitch", true}, {"youtube", true}}},
		{Object{{"youtube", true}, {"twitch", true}, {"youtube", true}}, Object{{"youtube", true}, {"twitch", true}}},
	} {
		if got := ActionPlatforms(tc.in); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("ActionPlatforms(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if o := (Object{{"twitch", true}}); !o.On("twitch") || o.On("youtube") {
		t.Error("On")
	}
	path := filepath.Join(t.TempDir(), "config.json")
	(Saved{}).Write(path)
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "actions") {
		t.Errorf("nothing on still wrote the key:\n%s", b)
	}
	(Saved{Actions: Object{{"twitch", true}}}).Write(path)
	if got := ActionPlatforms(Load(path).Actions); !reflect.DeepEqual(got, Object{{"twitch", true}}) {
		t.Errorf("read back: %v", got)
	}
}
