// Package config reads and writes config.json exactly as multichat does, so
// an existing install can swap executables and keep its file (multichat
// server.js at 29a9d2c: the load block and saveConfig).
package config

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Config is what was loaded. Values keep the JSON types the file had, since
// multichat writes back whatever it read (a string port stays a string).
type Config struct {
	Host           any
	Port           any
	Sources        []any // entries as found; startup takes those with a url
	TwitchClientID any
	YouTubeViewers any
	InfoPresets    any
	ReplyTo        any
	TwitchEvents   any // Chatwright only: see TwitchEventKinds
	Ignore         any // Chatwright only: see IgnoreLists
	Themes         any // Chatwright only: see ThemeChoices
	Actions        any // Chatwright only: see ActionPlatforms
}

// Defaults are multichat's: loopback, port 3131, no sources.
func Defaults() Config {
	return Config{Host: "127.0.0.1", Port: float64(3131), Sources: []any{}}
}

// Load reads path. A missing or unreadable file, or one that isn't a JSON
// object, gives the defaults — silently, as on multichat's first run. A
// leading UTF-8 byte-order mark is ignored (Notepad and PowerShell add one).
func Load(path string) Config {
	c := Defaults()
	b, err := os.ReadFile(path)
	if err != nil {
		return c
	}
	b = bytes.TrimPrefix(b, []byte("\ufeff"))
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil || raw == nil {
		return c
	}
	// {...defaults, ...raw}: keys present in the file win, even when null
	if v, ok := raw["host"]; ok {
		c.Host = v
	}
	if v, ok := raw["port"]; ok {
		c.Port = v
	}
	if v, ok := raw["sources"].([]any); ok {
		c.Sources = v
	}
	c.TwitchClientID = raw["twitchClientId"]
	c.YouTubeViewers = raw["youtubeViewers"]
	c.InfoPresets = raw["infoPresets"]
	c.ReplyTo = raw["replyTo"]
	c.TwitchEvents = raw["twitchEvents"]
	c.Ignore = raw["ignore"]
	c.Themes = raw["themes"]
	c.Actions = raw["actions"]
	return c
}

// SourceRef is a saved source: id and url, in that order.
type SourceRef struct {
	ID  string `json:"id"`
	URL string `json:"url"`
}

// Field is one key of an ordered JSON object.
type Field struct {
	Key   string
	Value any
}

// Object is a JSON object that keeps its key order when marshalled.
type Object []Field

// MarshalJSON writes the fields in order.
func (o Object) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, f := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		k, err := marshal(f.Key)
		if err != nil {
			return nil, err
		}
		v, err := marshal(f.Value)
		if err != nil {
			return nil, err
		}
		buf.Write(k)
		buf.WriteByte(':')
		buf.Write(v)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

// marshal is json.Marshal without HTML escaping, as JSON.stringify writes.
func marshal(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// Encode is JSON.stringify(v, null, 2): two-space indent, no trailing newline.
func Encode(v any) ([]byte, error) {
	compact, err := marshal(v)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, compact, "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// Saved is what saveConfig writes, built by the caller from live state:
// presets already cleaned and reply pins already resolved.
type Saved struct {
	Host           any
	Port           any
	Sources        []SourceRef
	TwitchClientID any
	YouTubeViewers any
	InfoPresets    any      // written when it's a non-empty list
	ReplyTo        Object   // written when non-empty
	TwitchEvents   []string // written when non-empty; see TwitchEventKinds
	Ignore         Ignore   // written when either list has someone in it
	Themes         Object   // written when non-empty; see ThemeChoices
	Actions        Object   // written when non-empty; see ActionPlatforms
}

// Object returns the file's contents in multichat's key order, with the
// optional keys under multichat's rules.
func (s Saved) Object() Object {
	sources := s.Sources
	if sources == nil {
		sources = []SourceRef{}
	}
	o := Object{{"host", s.Host}, {"port", s.Port}, {"sources", sources}}
	if Truthy(s.TwitchClientID) {
		o = append(o, Field{"twitchClientId", s.TwitchClientID})
	}
	if s.YouTubeViewers == "api" {
		o = append(o, Field{"youtubeViewers", "api"})
	}
	if l, ok := s.InfoPresets.([]any); ok && len(l) > 0 {
		o = append(o, Field{"infoPresets", s.InfoPresets})
	}
	if len(s.ReplyTo) > 0 {
		o = append(o, Field{"replyTo", s.ReplyTo})
	}
	if len(s.TwitchEvents) > 0 {
		o = append(o, Field{"twitchEvents", s.TwitchEvents})
	}
	if !s.Ignore.Empty() {
		o = append(o, Field{"ignore", s.Ignore.Object()})
	}
	if len(s.Themes) > 0 {
		o = append(o, Field{"themes", s.Themes})
	}
	if len(s.Actions) > 0 {
		o = append(o, Field{"actions", s.Actions})
	}
	return o
}

// Write saves the file at path through a temporary file and a rename, so a
// crash mid-write can't leave half a config. An existing file keeps its mode.
func (s Saved) Write(path string) error {
	b, err := Encode(s.Object())
	if err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config.json.*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// DefaultTwitchEvents are the kinds the panel's switch turns on: follows,
// channel-point redemptions, hype trains. Kinds added later stay off until
// asked for, so an existing list isn't widened behind the user's back.
var DefaultTwitchEvents = []string{"follow", "redemption", "hype_train"}

// TwitchEventKinds reads config.json's twitchEvents (a Chatwright key;
// multichat doesn't know it): true is the default kinds, a list is the kinds
// in it, anything else is off (nil). Names are trimmed and lower-cased,
// blanks and repeats dropped; unknown names are kept, so a newer version's
// kinds survive a save by an older one.
func TwitchEventKinds(v any) []string {
	switch x := v.(type) {
	case bool:
		if x {
			return append([]string(nil), DefaultTwitchEvents...)
		}
	case []any:
		var out []string
		seen := map[string]bool{}
		for _, k := range x {
			s, ok := k.(string)
			if s = strings.ToLower(strings.TrimSpace(s)); !ok || s == "" || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
		return out
	case []string:
		return TwitchEventKinds(toAnyList(x))
	}
	return nil
}

// Ignore is who to keep off the pages, per platform, by author key: the
// Twitch login, the YouTube channel id.
type Ignore struct {
	Twitch  []string `json:"twitch"`
	YouTube []string `json:"youtube"`
}

// Empty reports whether nobody is ignored.
func (i Ignore) Empty() bool { return len(i.Twitch) == 0 && len(i.YouTube) == 0 }

// Object is the ignore key as config.json writes it: a platform with nobody
// in it is left out.
func (i Ignore) Object() Object {
	var o Object
	if len(i.Twitch) > 0 {
		o = append(o, Field{"twitch", i.Twitch})
	}
	if len(i.YouTube) > 0 {
		o = append(o, Field{"youtube", i.YouTube})
	}
	return o
}

// Has reports whether key is ignored on platform. Keys must already be in
// the form IgnoreLists keeps: Twitch logins lower-cased.
func (i Ignore) Has(platform, key string) bool {
	var list []string
	switch platform {
	case "twitch":
		list, key = i.Twitch, strings.ToLower(key)
	case "youtube":
		list = i.YouTube
	}
	for _, k := range list {
		if k == key {
			return true
		}
	}
	return false
}

// IgnoreLists reads config.json's ignore (a Chatwright key; multichat
// doesn't know it): {"twitch": [logins], "youtube": [channel ids]}. Entries
// are trimmed, blanks and repeats dropped. Twitch logins are lower-cased and
// lose a leading @, as people paste them from chat; YouTube channel ids are
// case-sensitive and kept as they are. Anything else reads as nobody.
func IgnoreLists(v any) Ignore {
	switch x := v.(type) {
	case Ignore:
		return Ignore{Twitch: cleanKeys(toAnyList(x.Twitch), true), YouTube: cleanKeys(toAnyList(x.YouTube), false)}
	case map[string]any:
		tw, _ := x["twitch"].([]any)
		yt, _ := x["youtube"].([]any)
		return Ignore{Twitch: cleanKeys(tw, true), YouTube: cleanKeys(yt, false)}
	}
	return Ignore{Twitch: []string{}, YouTube: []string{}}
}

func cleanKeys(l []any, twitch bool) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, k := range l {
		s, ok := k.(string)
		if !ok {
			continue
		}
		s = strings.TrimSpace(s)
		if twitch {
			s = strings.ToLower(strings.TrimPrefix(s, "@"))
		}
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func toAnyList(l []string) []any {
	out := make([]any, len(l))
	for i, s := range l {
		out[i] = s
	}
	return out
}

// Truthy is JavaScript truthiness for a decoded JSON value.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case float64:
		return x != 0 && x == x
	case string:
		return x != ""
	default:
		return true // objects and arrays, even empty ones
	}
}

// AppDir is where the files the app changes live: CHATWRIGHT_DIR, then
// DUPLEXCHAT_DIR (the name before 2.0), then multichat's MULTICHAT_DIR,
// then the executable's own folder.
func AppDir(getenv func(string) string, executable func() (string, error)) (string, error) {
	for _, k := range []string{"CHATWRIGHT_DIR", "DUPLEXCHAT_DIR", "MULTICHAT_DIR"} {
		if d := strings.TrimSpace(getenv(k)); d != "" {
			return d, nil
		}
	}
	exe, err := executable()
	if err != nil {
		return "", err
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe), nil
}

// ThemeKinds are the pages a theme can apply to, in the order config.json
// lists them.
var ThemeKinds = []string{"overlay", "dock"}

// DefaultTheme is the built-in look: no theme file at all.
const DefaultTheme = "default"

// ThemeChoices reads config.json's themes (a Chatwright key, #171):
// {"overlay": "minimal", "dock": "light"}. A kind that's missing, isn't a
// string, or names the default is left out, so an empty result means the
// built-in look everywhere. Whether the theme still exists is the caller's
// question: a deleted file falls back to the built-in look, it doesn't
// change the setting.
func ThemeChoices(v any) Object {
	var m map[string]any
	switch x := v.(type) {
	case map[string]any:
		m = x
	case Object:
		m = map[string]any{}
		for _, f := range x {
			m[f.Key] = f.Value
		}
	}
	var out Object
	for _, kind := range ThemeKinds {
		name, _ := m[kind].(string)
		if name = strings.TrimSpace(name); name != "" && name != DefaultTheme {
			out = append(out, Field{kind, name})
		}
	}
	return out
}

// Theme is the theme chosen for kind in choices, or DefaultTheme.
func (o Object) Theme(kind string) string {
	for _, f := range o {
		if f.Key == kind {
			if name, ok := f.Value.(string); ok {
				return name
			}
		}
	}
	return DefaultTheme
}

// ActionPlatforms reads config.json's actions (a Chatwright key, #109): the
// platforms channel actions are turned on for, as {"twitch": true}. Only
// true counts; anything else is off and left out, so the key is absent
// until something is on. Platform names this version doesn't know are kept
// in the order found, so a newer version's survive a save by an older one.
func ActionPlatforms(v any) Object {
	var out Object
	add := func(k string, on any) {
		if b, ok := on.(bool); ok && b && k != "" {
			for _, f := range out {
				if f.Key == k {
					return
				}
			}
			out = append(out, Field{k, true})
		}
	}
	switch x := v.(type) {
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(k, x[k])
		}
	case Object:
		for _, f := range x {
			add(f.Key, f.Value)
		}
	}
	return out
}

// On says whether key is true in o.
func (o Object) On(key string) bool {
	for _, f := range o {
		if f.Key == key {
			b, _ := f.Value.(bool)
			return b
		}
	}
	return false
}
