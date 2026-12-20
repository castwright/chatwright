// Package sources is the list of chats being read: what the panel adds and
// removes, and what config.json saves (multichat server.js at 29a9d2c:
// detectPlatform, addSource, removeSource, startSources, saveConfig).
// Readers plug in with the panel routes (#16).
package sources

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/castwright/duplexchat/internal/config"
	"github.com/castwright/duplexchat/internal/info"
	"github.com/castwright/duplexchat/internal/targets"
)

// ErrNotAStream is the panel's answer to a link that isn't Twitch or YouTube.
var ErrNotAStream = errors.New("That doesn't look like a Twitch or YouTube link")

var (
	schemeRE  = regexp.MustCompile(`(?i)^https?:`)
	twitchRE  = regexp.MustCompile(`(^|\.)twitch\.tv$`)
	youtubeRE = regexp.MustCompile(`(^|\.)youtube\.com$`)
)

// DetectPlatform returns "twitch", "youtube" or "" for a pasted link.
func DetectPlatform(link string) string {
	if !schemeRE.MatchString(link) {
		link = "https://" + link
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	switch {
	case twitchRE.MatchString(h):
		return "twitch"
	case youtubeRE.MatchString(h) || h == "youtu.be":
		return "youtube"
	}
	return ""
}

// Entry is one source.
type Entry struct {
	ID, URL, Platform      string
	Channel, State, Detail string
}

// StatusItem is a source as the pages see it, in multichat's key order.
type StatusItem struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Platform string `json:"platform"`
	Channel  string `json:"channel"`
	State    string `json:"state"`
	Detail   string `json:"detail"`
}

// Options are the store's seams.
type Options struct {
	NewID func() string // 8 lowercase hex characters by default
	Warn  func(string)  // stderr by default
}

// Store is the ordered source list plus everything saving depends on.
type Store struct {
	mu      sync.Mutex
	cfg     config.Config
	path    string
	opts    Options
	entries []Entry
	pins    *targets.Pins
	ignored *config.Ignore // cfg.Ignore cleaned, once asked for
}

// NewStore wraps a loaded config. path is where saves go.
func NewStore(cfg config.Config, path string, opts Options) *Store {
	if opts.NewID == nil {
		opts.NewID = randomID
	}
	if opts.Warn == nil {
		opts.Warn = func(s string) { fmt.Fprintln(os.Stderr, s) }
	}
	s := &Store{cfg: cfg, path: path, opts: opts}
	s.pins = targets.New(s.targetList)
	return s
}

func randomID() string {
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// targetList is called by the pins while the store's lock is held.
func (s *Store) targetList() []targets.Source {
	out := make([]targets.Source, len(s.entries))
	for i, e := range s.entries {
		out[i] = targets.Source{ID: e.ID, URL: e.URL, Platform: e.Platform, Channel: e.Channel}
	}
	return out
}

// SetTarget pins sourceID as platform's reply target (an explicit pick from
// the dock). It's false for an unknown platform or a source of another
// platform. Saving and telling the pages is the caller's.
func (s *Store) SetTarget(platform, sourceID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pins.Set(platform, sourceID)
}

// TwitchClientID is the Twitch client ID in config.json, or "" when there's
// none or it isn't a string (server.js getClientId).
func (s *Store) TwitchClientID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, _ := s.cfg.TwitchClientID.(string)
	return id
}

// SetTwitchClientID replaces it and saves config.json through the same
// writer as everything else, so a later save keeps it ("" drops the key).
func (s *Store) SetTwitchClientID(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.TwitchClientID = id
	s.save()
}

// YouTubeViewers is where the overlay's YouTube count comes from: "api"
// when config.json says so, else "free" (server.js getViewerSource).
func (s *Store) YouTubeViewers() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.YouTubeViewers == "api" {
		return "api"
	}
	return "free"
}

// SetYouTubeViewers switches it and saves config.json; "free" leaves the
// key out, as the source's save does.
func (s *Store) SetYouTubeViewers(source string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.YouTubeViewers = source
	s.save()
}

// ActionOn says whether channel actions are on for platform (#109).
func (s *Store) ActionOn(platform string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return config.ActionPlatforms(s.cfg.Actions).On(platform)
}

// SetAction turns channel actions on or off for platform and saves
// config.json.
func (s *Store) SetAction(platform string, on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := config.ActionPlatforms(s.cfg.Actions)
	var next config.Object
	for _, f := range cur {
		if f.Key != platform {
			next = append(next, f)
		}
	}
	if on {
		next = append(next, config.Field{Key: platform, Value: true})
	}
	s.cfg.Actions = next
	s.save()
}

// TwitchEvents is the Twitch event kinds turned on in config.json, or nil
// when they're off (config.TwitchEventKinds).
func (s *Store) TwitchEvents() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return config.TwitchEventKinds(s.cfg.TwitchEvents)
}

// SetTwitchEvents turns Twitch events on or off and saves config.json. On
// keeps a list that's already there, else it's the default kinds; off
// leaves the key out. It returns the kinds now on.
func (s *Store) SetTwitchEvents(on bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := config.TwitchEventKinds(s.cfg.TwitchEvents)
	switch {
	case !on:
		kinds = nil
	case len(kinds) == 0:
		kinds = append([]string(nil), config.DefaultTwitchEvents...)
	}
	s.cfg.TwitchEvents = kinds
	s.save()
	return append([]string(nil), kinds...)
}

// SetTwitchEventKinds is the panel's per-kind switches: it saves exactly
// these kinds (cleaned as TwitchEventKinds does) and returns them. None
// left is off.
func (s *Store) SetTwitchEventKinds(kinds []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := config.TwitchEventKinds(kinds)
	s.cfg.TwitchEvents = clean
	s.save()
	return append([]string(nil), clean...)
}

// Themes are the saved theme choices (config.ThemeChoices): one per page
// kind, the default left out.
func (s *Store) Themes() config.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	return config.ThemeChoices(s.cfg.Themes)
}

// SetTheme saves name as kind's theme (DefaultTheme clears it) and returns
// the choices now saved. The caller checks that kind and name exist.
func (s *Store) SetTheme(kind, name string) config.Object {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[string]any{}
	for _, f := range config.ThemeChoices(s.cfg.Themes) {
		m[f.Key] = f.Value
	}
	m[kind] = name
	clean := config.ThemeChoices(m)
	s.cfg.Themes = clean
	s.save()
	return append(config.Object(nil), clean...)
}

// Ignore is who's kept off the pages (config.IgnoreLists).
func (s *Store) Ignore() config.Ignore {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ignore()
}

func (s *Store) ignore() config.Ignore {
	if s.ignored == nil {
		i := config.IgnoreLists(s.cfg.Ignore)
		s.ignored = &i
	}
	return *s.ignored
}

// Ignored reports whether a message by key on platform is kept off the
// pages. Every chat message asks, so the cleaned lists are kept.
func (s *Store) Ignored(platform, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ignore().Has(platform, key)
}

// SetIgnore replaces the lists (cleaned) and saves config.json. It returns
// what it saved.
func (s *Store) SetIgnore(i config.Ignore) config.Ignore {
	s.mu.Lock()
	defer s.mu.Unlock()
	clean := config.IgnoreLists(i)
	s.cfg.Ignore = clean
	s.ignored = &clean
	s.save()
	return clean
}

// InfoPresets is config.json's infoPresets as last read or saved, for the
// stream info panel to clean.
func (s *Store) InfoPresets() any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.InfoPresets
}

// SetInfoPresets replaces them and saves config.json; an empty list leaves
// the key out.
func (s *Store) SetInfoPresets(list []info.Preset) {
	s.mu.Lock()
	defer s.mu.Unlock()
	// kept as JSON values, as Load leaves them, so the next clean reads them
	var plain any
	if b, err := json.Marshal(list); err == nil {
		json.Unmarshal(b, &plain)
	}
	s.cfg.InfoPresets = plain
	s.save()
}

// Targets is where replies go, per platform. reader tells what a source's
// running reader knows; it's called without the store's lock held.
func (s *Store) Targets(reader func(id string) targets.Reader) map[string]targets.Target {
	s.mu.Lock()
	list := s.targetList()
	pins := s.pins.Snapshot()
	s.mu.Unlock()
	if reader != nil {
		for i := range list {
			list[i].Reader = reader(list[i].ID)
		}
	}
	return targets.View(list, pins)
}

// List returns the sources in the order they were added.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Entry(nil), s.entries...)
}

// Status is the source list as /events and /api/state send it; [] when empty.
func (s *Store) Status() []StatusItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]StatusItem, len(s.entries))
	for i, e := range s.entries {
		out[i] = StatusItem{e.ID, e.URL, e.Platform, e.Channel, e.State, e.Detail}
	}
	return out
}

// StartSources adds every saved source without saving, then restores the
// saved reply pins. Sources get new IDs every run; bad entries are reported
// and dropped from the file at the next save.
func (s *Store) StartSources() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, raw := range s.cfg.Sources {
		m, _ := raw.(map[string]any)
		u, ok := m["url"]
		if !ok || !config.Truthy(u) {
			continue
		}
		link, _ := u.(string)
		if _, err := s.add(link, false); err != nil {
			s.opts.Warn(fmt.Sprintf("Source %v: %v", u, err))
		}
	}
	s.pins.Restore(s.cfg.ReplyTo)
}

// Add adds a source from the panel and saves.
func (s *Store) Add(link string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.add(link, true)
}

func (s *Store) add(link string, save bool) (Entry, error) {
	platform := DetectPlatform(link)
	if platform == "" {
		return Entry{}, ErrNotAStream
	}
	// channel starts as the platform name until a reader learns the real one
	e := Entry{ID: s.opts.NewID(), URL: link, Platform: platform, Channel: platform, State: "connecting"}
	s.entries = append(s.entries, e)
	s.pins.Added(targets.Source{ID: e.ID, URL: e.URL, Platform: e.Platform})
	if save {
		s.save()
	}
	return e, nil
}

// Get returns one source.
func (s *Store) Get(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// SetStatus records what a source's reader says about it. It reports
// whether the source still exists.
func (s *Store) SetStatus(id, state, detail string) bool {
	return s.update(id, func(e *Entry) { e.State, e.Detail = state, detail })
}

// SetChannel records the channel a reader resolved (a Twitch login, a
// YouTube channel title).
func (s *Store) SetChannel(id, channel string) bool {
	return s.update(id, func(e *Entry) { e.Channel = channel })
}

func (s *Store) update(id string, f func(*Entry)) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.entries {
		if s.entries[i].ID == id {
			f(&s.entries[i])
			return true
		}
	}
	return false
}

// Remove drops a source and saves. It reports whether the ID was known.
func (s *Store) Remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, e := range s.entries {
		if e.ID == id {
			s.entries = append(s.entries[:i], s.entries[i+1:]...)
			s.pins.Removed(targets.Source{ID: e.ID, URL: e.URL, Platform: e.Platform})
			s.save()
			return true
		}
	}
	return false
}

// Save writes config.json. A failure is reported and the app keeps running.
func (s *Store) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.save()
}

func (s *Store) save() {
	refs := make([]config.SourceRef, len(s.entries))
	for i, e := range s.entries {
		refs[i] = config.SourceRef{ID: e.ID, URL: e.URL}
	}
	var presets any
	if p := info.CleanPresets(s.cfg.InfoPresets); len(p) > 0 {
		presets = toAny(p)
	}
	saved := config.Saved{
		Host: s.cfg.Host, Port: s.cfg.Port, Sources: refs,
		TwitchClientID: s.cfg.TwitchClientID, YouTubeViewers: s.cfg.YouTubeViewers,
		InfoPresets: presets, ReplyTo: s.pins.ToConfig(),
		TwitchEvents: config.TwitchEventKinds(s.cfg.TwitchEvents),
		Ignore:       config.IgnoreLists(s.cfg.Ignore),
		Themes:       config.ThemeChoices(s.cfg.Themes),
		Actions:      config.ActionPlatforms(s.cfg.Actions),
	}
	if err := saved.Write(s.path); err != nil {
		s.opts.Warn("Couldn't save config.json: " + err.Error())
	}
}

// toAny turns cleaned presets into the []any Saved expects.
func toAny(p []info.Preset) []any {
	out := make([]any, len(p))
	for i := range p {
		out[i] = p[i]
	}
	return out
}
