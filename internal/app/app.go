// Package app ties the source list, the feed and the chat readers together:
// what the panel's buttons do, and what a reader's events turn into
// (multichat server.js at 29a9d2c: addSource, removeSource, reconnectSource,
// startAdapter, makeHandlers, testMessages and /api/clear).
package app

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/castwright/chatwright/internal/config"
	"github.com/castwright/chatwright/internal/hub"
	"github.com/castwright/chatwright/internal/sources"
	"github.com/castwright/chatwright/internal/targets"
	"github.com/castwright/chatwright/internal/viewers"
)

// Adapter is a running chat reader.
type Adapter interface {
	Start()
	Stop()
}

// Targeted is a reader that knows where its chat is: the Twitch login it
// joined, the YouTube broadcast and its owner. Reply targets read it.
type Targeted interface {
	Target() targets.Reader
}

// Handlers is what a reader reports through.
type Handlers struct {
	Message      func(fields []Field) // the message's own fields; the app adds the rest
	Remove       func(id string)
	RemoveAuthor func(key string)
	Clear        func()
	Status       func(state, detail string)
	Meta         func(channel string)
	// Event is a stream event the reader saw, typed, beside the chat line
	// (line, its ID) that shows it. Pages never see it: only the hub's
	// listeners do (the Castwright adapter), and feed clients that asked for
	// typed events. May be nil.
	Event func(line string, ev Event)
}

// EventNote is a typed event as a frame: what Handlers.Event sends to the
// hub's listeners, and what /events?events=1 sends for every event.
type EventNote struct {
	Type     string `json:"type"` // "event"
	Source   string `json:"source"`
	Platform string `json:"platform"`
	Line     string `json:"line"`
	Event    Event  `json:"event"`
}

// Factory starts nothing; it builds a reader for a source. It returns the
// channel it resolved ("" to keep the platform name), or an error the
// source shows as its status.
type Factory func(e sources.Entry, h Handlers) (a Adapter, channel string, err error)

// App is the running state behind the panel.
type App struct {
	Store   *sources.Store
	Hub     *hub.Hub
	Readers map[string]Factory // by platform; a platform without one stays "connecting"
	Now     func() time.Time
	Random  func() string // the random tail of a test message's ID

	// TwitchEventsChanged hears the panel's Twitch events switch: the kinds
	// now on, nil for off. Called outside the App's lock.
	TwitchEventsChanged func(kinds []string)
	// SourcesChanged hears every change to the source list or a source's
	// status, so the Twitch events reader can look for its channel again.
	// It must not block.
	SourcesChanged func()
	// YouTubeLive hears a YouTube source's chat connect, maybe to a
	// broadcast that just started, so the viewer count is asked for now
	// rather than at the next tick (multichat server.js at b9f26d7). It
	// must not block. May be nil.
	YouTubeLive func()
	// EngineLive says which YouTube broadcast Castwright's engine is live on,
	// when it is: its video, and the channel's id and title
	// (castwright/castwright#555). Replies follow it, whether or not the
	// engine's chat feed is reading (#205). May be nil.
	EngineLive func() (video, channelID, channelTitle string, ok bool)
	// EngineUncovered is the broadcast the engine is live on while its chat
	// feed isn't reading it, for the stand-in reader (#249). May be nil.
	EngineUncovered func() (video, channelTitle string, ok bool)
	// YouTubeHeld says whether chat from broadcast video is held back while
	// the engine is live on another, so its viewers aren't counted either
	// (#255). May be nil.
	YouTubeHeld func(video string) bool
	// RemovalReader builds the reader that listens for removals on the
	// engine's broadcast (#266): one the engine's feed never pauses. May be
	// nil.
	RemovalReader Factory
	// YouTubeRemoved and YouTubeBanned hear what that reader saw: a message
	// taken down, by the chat page's own ID, and a channel whose messages
	// all were. May be nil.
	YouTubeRemoved func(video, id string)
	YouTubeBanned  func(video, user string)
	// Refs hears every message published from a source, with its platform,
	// so channel actions can find a message's platform IDs later (#109). It
	// must not block. May be nil.
	Refs func(platform string, m hub.Msg)

	mu                sync.Mutex
	adapters          map[string]Adapter
	standIn           standIn
	removals          removalWatch
	testN             int
	evState, evDetail string
}

func (a *App) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
}

func (a *App) status() {
	a.Hub.Status(a.Store.Status())
	if a.SourcesChanged != nil {
		a.SourcesChanged()
	}
}

// TwitchSource is the handlers of the Twitch source reading login's chat
// (the first, if several do), for the events reader to publish through.
func (a *App) TwitchSource(login string) (Handlers, bool) {
	for _, e := range a.Store.List() {
		if e.Platform == "twitch" && login != "" && strings.EqualFold(e.Channel, login) {
			return a.handlers(e.ID, e.Platform), true
		}
	}
	return Handlers{}, false
}

// YouTubeSource is the handlers of the YouTube source whose reader is on
// broadcast video (the first, if several are), for the engine's chat feed.
func (a *App) YouTubeSource(video string) (Handlers, bool) {
	if video == "" {
		return Handlers{}, false
	}
	for _, e := range a.Store.List() {
		if e.Platform == "youtube" && a.readerInfo(e.ID).VideoID == video {
			return a.handlers(e.ID, e.Platform), true
		}
	}
	return Handlers{}, false
}

// EngineSourceID is the source the engine's YouTube broadcast's chat goes
// out under when no source in the list reads that broadcast: an Unlisted
// one, or a channel that isn't in the list (castwright/castwright#555).
const EngineSourceID = "castwright-youtube"

// EngineYouTube is the handlers for the engine's broadcast video, on the
// channel titled title, when no source reads it. Its lines look like any
// YouTube source's, under EngineSourceID.
func (a *App) EngineYouTube(video, title string) Handlers {
	e := sources.Entry{ID: EngineSourceID, Platform: "youtube", Channel: title, State: "live"}
	if e.Channel == "" {
		e.Channel = "youtube"
	}
	return Handlers{
		Message: func(fields []Field) {
			if ignored(fields, e.Platform, a.Store) {
				return
			}
			a.publish(e.Platform, BuildMsg(fields, e, a.now()))
		},
		Remove:       a.Hub.Remove,
		RemoveAuthor: func(key string) { a.Hub.RemoveAuthor(e.ID, key) },
		Clear:        func() { a.Hub.ClearSource(e.ID) },
		Status:       func(string, string) {},
		Meta:         func(string) {},
	}
}

// ActionSource is a source's platform and channel, for channel actions: one
// in the list, or the engine's broadcast while it's live and shown under
// EngineSourceID.
func (a *App) ActionSource(id string) (platform, channel string, ok bool) {
	if id == EngineSourceID {
		if a.EngineLive == nil {
			return "", "", false
		}
		_, _, title, live := a.EngineLive()
		return "youtube", title, live
	}
	e, ok := a.Store.Get(id)
	return e.Platform, e.Channel, ok
}

// ActionVideo is the broadcast a YouTube source is on and the channel ID it's
// on; "" for what isn't known.
func (a *App) ActionVideo(id string) (video, owner string) {
	if id == EngineSourceID {
		if a.EngineLive == nil {
			return "", ""
		}
		video, owner, _, live := a.EngineLive()
		if !live {
			return "", ""
		}
		return video, owner
	}
	r := a.readerInfo(id)
	return r.VideoID, r.OwnerChannelID
}

// start builds and starts the reader for e, if its platform has one.
func (a *App) start(e sources.Entry) {
	f := a.Readers[e.Platform]
	if f == nil {
		return
	}
	ad, channel, err := f(e, a.handlers(e.ID, e.Platform))
	if err != nil {
		a.Store.SetStatus(e.ID, "error", err.Error())
		return
	}
	if channel != "" {
		a.Store.SetChannel(e.ID, channel)
	}
	a.mu.Lock()
	if a.adapters == nil {
		a.adapters = map[string]Adapter{}
	}
	a.adapters[e.ID] = ad
	a.mu.Unlock()
	ad.Start()
}

func (a *App) stop(id string) {
	a.mu.Lock()
	ad := a.adapters[id]
	delete(a.adapters, id)
	a.mu.Unlock()
	if ad != nil {
		ad.Stop()
	}
}

// readerInfo is what source id's reader knows, if it's running and says.
func (a *App) readerInfo(id string) targets.Reader {
	a.mu.Lock()
	ad := a.adapters[id]
	a.mu.Unlock()
	if t, ok := ad.(Targeted); ok {
		return t.Target()
	}
	return targets.Reader{}
}

// InnerTube is a YouTube reader's interface key and client version, which
// the free viewer count reuses.
type InnerTube interface {
	InnerTube() (apiKey, clientVersion string)
}

// ViewerSources is every source as the viewer counts see it, in the panel's
// order: Twitch with the login its reader joined, YouTube with the broadcast
// its reader found. A source without a running reader carries neither.
// While Castwright's engine is live on a YouTube broadcast no source is on
// (an Unlisted one a channel's page doesn't show, #255), that broadcast comes
// last, with no interface key: the count finds one from its watch page.
// Another channel's broadcast in the list, whose chat is held back meanwhile,
// isn't counted: its viewers aren't this stream's.
func (a *App) ViewerSources() []viewers.Source {
	out := a.listViewerSources()
	if a.EngineLive == nil {
		return out
	}
	video, _, _, live := a.EngineLive()
	if !live || video == "" {
		return out
	}
	covered := false
	for i, s := range out {
		switch {
		case s.Platform != "youtube" || s.VideoID == "":
		case s.VideoID == video:
			covered = true
		case a.YouTubeHeld != nil && a.YouTubeHeld(s.VideoID):
			out[i].VideoID = ""
		}
	}
	if covered {
		return out
	}
	return append(out, viewers.Source{Platform: "youtube", VideoID: video})
}

func (a *App) listViewerSources() []viewers.Source {
	var out []viewers.Source
	for _, e := range a.Store.List() {
		s := viewers.Source{Platform: e.Platform}
		a.mu.Lock()
		ad := a.adapters[e.ID]
		a.mu.Unlock()
		if t, ok := ad.(Targeted); ok {
			r := t.Target()
			s.Channel, s.VideoID = r.Channel, r.VideoID
		}
		if it, ok := ad.(InnerTube); ok {
			s.APIKey, s.ClientVersion = it.InnerTube()
		}
		out = append(out, s)
	}
	return out
}

// Targets is where replies go, per platform (lib/targets.js get()). While
// Castwright's engine is live on YouTube, YouTube replies go to the engine's
// broadcast, whatever the list says: that's the stream people are watching
// (castwright/castwright#555).
func (a *App) Targets() map[string]targets.Target {
	t := a.Store.Targets(a.readerInfo)
	if a.EngineLive == nil {
		return t
	}
	video, owner, title, ok := a.EngineLive()
	if !ok || video == "" {
		return t
	}
	label := title
	if label == "" {
		label = "YouTube"
	}
	label += " · video " + video + " (Castwright)"
	yt := t["youtube"]
	yt.Choices = append([]targets.Choice{{ID: EngineSourceID, Label: label}}, yt.Choices...)
	yt.Pinned, yt.SourceID, yt.Label = true, EngineSourceID, label
	yt.VideoID = &video
	yt.OwnerID, yt.Channel = nil, nil
	if owner != "" {
		yt.OwnerID = &owner
	}
	if title != "" {
		yt.Channel = &title
	}
	yt.Key = EngineSourceID + ":" + video
	t["youtube"] = yt
	return t
}

// SetTarget is an explicit pick from the dock. On a change the choice is
// saved and the pages are told, as multichat's onChange does.
func (a *App) SetTarget(platform, sourceID string) bool {
	if !a.Store.SetTarget(platform, sourceID) {
		return false
	}
	a.Store.Save()
	a.status()
	return true
}

// Start runs every saved source (startup).
func (a *App) Start() {
	a.Store.StartSources()
	for _, e := range a.Store.List() {
		a.start(e)
	}
	a.status()
}

// AddSource is the panel's add: saved, started, announced.
func (a *App) AddSource(link string) (sources.Entry, error) {
	e, err := a.Store.Add(link)
	if err != nil {
		return e, err
	}
	a.start(e)
	a.status()
	return e, nil
}

// RemoveSource stops a source and drops it and its messages. False when the
// ID is unknown.
func (a *App) RemoveSource(id string) bool {
	a.stop(id)
	if !a.Store.Remove(id) {
		return false
	}
	a.Hub.ClearSource(id)
	a.status()
	return true
}

// ReconnectSource restarts a source's reader. False when the ID is unknown.
func (a *App) ReconnectSource(id string) bool {
	e, ok := a.Store.Get(id)
	if !ok {
		return false
	}
	a.stop(id)
	a.Store.SetStatus(id, "connecting", "")
	e.State, e.Detail = "connecting", ""
	a.start(e)
	a.status()
	return true
}

// Themes are the saved theme choices, the default left out (#171).
func (a *App) Themes() config.Object { return a.Store.Themes() }

// SetTheme saves kind's theme and tells the open pages, which reload their
// theme without a refresh. The caller checks the theme exists.
func (a *App) SetTheme(kind, name string) config.Object {
	saved := a.Store.SetTheme(kind, name)
	a.Hub.Theme(kind, saved.Theme(kind))
	return saved
}

// publish sends a source's message to the feed and tells Refs about it.
func (a *App) publish(platform string, m hub.Msg) {
	a.Hub.Publish(m)
	if a.Refs != nil {
		a.Refs(platform, m)
	}
}

// ClearAll is the panel's clear button.
func (a *App) ClearAll() { a.Hub.ClearAll() }

// ClearPlatform clears every source of one platform from the pages, as
// ClearAll does for all of them. YouTube's include the engine's broadcast,
// which isn't in the list (#250).
func (a *App) ClearPlatform(platform string) {
	for _, e := range a.Store.List() {
		if e.Platform == platform {
			a.Hub.ClearSource(e.ID)
		}
	}
	if platform == "youtube" {
		a.Hub.ClearSource(EngineSourceID)
	}
}

// handlers turn a reader's events into feed frames and status.
func (a *App) handlers(id, platform string) Handlers {
	return Handlers{
		Message: func(fields []Field) {
			e, ok := a.Store.Get(id)
			if !ok {
				return
			}
			if ignored(fields, e.Platform, a.Store) {
				return
			}
			if platform == "youtube" && !a.standIn.first(fields, false) {
				return // the stand-in showed it (#249)
			}
			a.publish(e.Platform, BuildMsg(fields, e, a.now()))
			// An EventSub line carries its event itself (EventLine), which is
			// where the Castwright adapter reads it.
			if line, ev, ok := lineEvent(fields); ok {
				a.feedEvent(EventNote{Type: "event", Source: id, Platform: platform, Line: line, Event: ev})
			}
		},
		Remove:       a.Hub.Remove,
		RemoveAuthor: func(key string) { a.Hub.RemoveAuthor(id, key) },
		Clear:        func() { a.Hub.ClearSource(id) },
		Status: func(state, detail string) {
			prev, _ := a.Store.Get(id)
			if a.Store.SetStatus(id, state, detail) {
				a.status()
			}
			if platform == "youtube" && state == "live" && prev.State != "live" && a.YouTubeLive != nil {
				a.YouTubeLive()
			}
		},
		Meta: func(channel string) {
			if channel != "" && a.Store.SetChannel(id, channel) {
				a.status()
			}
		},
		Event: func(line string, ev Event) {
			n := EventNote{Type: "event", Source: id, Platform: platform, Line: line, Event: ev}
			a.Hub.Notify(n)
			a.feedEvent(n)
		},
	}
}

// feedEvent sends an event to the feed clients that asked for them (#237):
// the kinds Castwright knows, so they get what it would.
func (a *App) feedEvent(n EventNote) {
	if n.Event.Forwarded() {
		a.Hub.Event(n)
	}
}

func (a *App) nextTestID() string {
	a.mu.Lock()
	a.testN++
	n := a.testN
	a.mu.Unlock()
	tail := strconv.FormatInt(time.Now().UnixNano()%1e9, 36)
	if a.Random != nil {
		tail = a.Random()
	}
	return "test:" + strconv.Itoa(n) + ":" + tail
}
