package castwright

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/castwright/duplexchat/internal/ws"
)

// Feed is the hub, as the adapter reads it.
type Feed interface {
	Listen(buffer int) (frames <-chan []byte, gone <-chan struct{}, stop func())
}

// viewerFeed is a feed that also says its last viewer counts, so a new
// connection hears them without waiting for the next change.
type viewerFeed interface {
	CurrentViewers() any
}

// Options are what the adapter needs from duplexchat.
type Options struct {
	Settings
	Version string // the plugin version: PluginVersion(main's version)
	BaseURL string // where duplexchat serves, http://127.0.0.1:<port>
	Feed    Feed

	// SourcePlatform is a source's platform by id, "" when it's unknown.
	SourcePlatform func(id string) string

	// Controls are what the actions drive (#113); nil offers none.
	Controls Controls

	Log func(string, any) // error.log; never given a token
	Say func(string)      // a line on stdout

	// WantCounts asks for fresh viewer counts now: the engine just made
	// this copy a viewers provider (#112). May be nil.
	WantCounts func()

	// Shutdown stops duplexchat. Managed only: the engine asked it to stop,
	// or the engine went away and didn't come back.
	Shutdown func()

	// YouTubeFeed takes the engine's YouTube chat feed
	// (castwright/castwright#529) when this copy is granted
	// chat:feed:youtube. May be nil.
	YouTubeFeed YouTubeFeed

	// Test seams. Zero values are the real ones.
	Backoff func(attempt int) time.Duration
	GiveUp  time.Duration // managed: how long without the engine before exiting
}

// YouTubeFeed is what the engine's chat.youtube.* events drive (ytfeed.Feed).
type YouTubeFeed interface {
	// State is chat.youtube.feed; channelID and channelTitle are the channel
	// the video is on (empty from engines that don't say).
	State(video, channelID, channelTitle, state string, expect time.Duration)
	Message(data json.RawMessage)
	Delete(id string)
	DeleteUser(user string)
	Lost()
}

// FeedScope is the scope that brings the engine's YouTube chat feed.
const FeedScope = "chat:feed:youtube"

// Feed listener queue: generous, so a burst of chat doesn't drop it.
const listenBuffer = 1024

const (
	helloTimeout  = 10 * time.Second
	dialTimeout   = 10 * time.Second
	stableAfter   = 30 * time.Second // a connection this old resets the backoff
	defaultGiveUp = 15 * time.Second
	maxBackoff    = 30 * time.Second
	quietBackoff  = 60 * time.Second // after the engine turned the plugin off
)

// Adapter is a running Castwright connection.
type Adapter struct {
	opts Options
	done chan struct{}

	mu        sync.Mutex
	conn      *ws.Conn
	granted   map[string]bool
	providing map[string]bool

	nextID atomic.Int64
}

// Start connects in the background and keeps reconnecting until ctx ends.
// With the adapter off (opts.Mode Off) it does nothing and returns nil.
func Start(ctx context.Context, opts Options) *Adapter {
	if opts.Mode == Off {
		return nil
	}
	if opts.Log == nil {
		opts.Log = func(string, any) {}
	}
	if opts.Say == nil {
		opts.Say = func(string) {}
	}
	if opts.Shutdown == nil {
		opts.Shutdown = func() {}
	}
	if opts.Backoff == nil {
		opts.Backoff = backoff
	}
	if opts.GiveUp <= 0 {
		opts.GiveUp = defaultGiveUp
	}
	a := &Adapter{opts: opts, done: make(chan struct{})}
	go a.run(ctx)
	return a
}

// Done is closed once the adapter has stopped.
func (a *Adapter) Done() <-chan struct{} { return a.done }

// backoff is 1 s doubling to 30 s.
func backoff(attempt int) time.Duration {
	d := time.Second << min(attempt, 5)
	return min(d, maxBackoff)
}

// shutdownError is the engine's plugin.shutdown.
type shutdownError struct{ reason string }

func (e *shutdownError) Error() string {
	return "Castwright asked duplexchat to stop (" + e.reason + ")"
}

// helloError is a refused plugin.hello.
type helloError struct {
	code    int
	message string
}

func (e *helloError) Error() string {
	return fmt.Sprintf("Castwright refused the plugin (%d): %s", e.code, e.message)
}

func (a *Adapter) run(ctx context.Context) {
	defer close(a.done)
	attempt := 0
	lostSince := time.Now() // managed: the engine has never been reached yet
	lastProblem := ""
	quiet := false
	for ctx.Err() == nil {
		started := time.Now()
		connected, err := a.session(ctx)
		if ctx.Err() != nil {
			return
		}
		var sd *shutdownError
		if errors.As(err, &sd) {
			a.opts.Say(sd.Error() + ".")
			if a.opts.Mode == Managed {
				a.opts.Shutdown()
				return
			}
			// Attached: carry on as the standalone app. The engine is
			// restarting or exiting (try again soon), or the plugin was
			// turned off (try again now and then, quietly).
			quiet = sd.reason == "disabled" || sd.reason == "revoked"
			lastProblem = ""
		} else if err != nil {
			if connected {
				a.opts.Say("Castwright: lost the engine; duplexchat carries on and keeps trying.")
			}
			if msg := err.Error(); msg != lastProblem {
				lastProblem = msg
				a.opts.Log("castwright", err)
			}
		}
		if connected {
			lostSince = time.Now()
			if time.Since(started) > stableAfter {
				attempt = 0
			}
		}
		if a.opts.Mode == Managed && time.Since(lostSince) > a.opts.GiveUp {
			// The engine started this copy and is gone. Elsewhere than Linux
			// nothing kills a managed plugin when the engine dies, so it
			// goes by itself.
			a.opts.Say("Castwright: the engine is gone; stopping.")
			a.opts.Shutdown()
			return
		}
		wait := a.opts.Backoff(attempt)
		if quiet {
			wait = max(wait, quietBackoff)
		}
		attempt++
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// session is one connection: hello, then publish and answer until it ends.
// connected says whether the hello was accepted.
func (a *Adapter) session(ctx context.Context) (connected bool, err error) {
	token, err := readToken(a.opts.TokenFile)
	if err != nil {
		return false, err
	}
	h := http.Header{}
	h.Set("Authorization", "Bearer "+token)
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	conn, err := ws.Dial(dctx, wsURL(a.opts.API), &ws.Options{Header: h})
	cancel()
	if err != nil {
		return false, fmt.Errorf("can't reach Castwright at %s: %w", a.opts.API, err)
	}
	sctx, stop := context.WithCancel(ctx)
	defer stop()
	defer conn.Close(ws.CloseNormal, "")
	go func() { // unblocks a Read when ctx ends
		<-sctx.Done()
		conn.Close(ws.CloseGoingAway, "")
	}()

	if err := a.hello(sctx, conn); err != nil {
		return false, err
	}
	a.mu.Lock()
	a.conn = conn
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.conn = nil
		a.mu.Unlock()
		if a.opts.YouTubeFeed != nil {
			a.opts.YouTubeFeed.Lost()
		}
	}()
	a.opts.Say(fmt.Sprintf("Castwright: connected to %s as a plugin (%s); providing %s.", a.opts.API, a.opts.Mode, a.providingList()))

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.forward(sctx, conn)
	}()
	defer wg.Wait()
	defer stop()
	return true, a.read(sctx, conn)
}

// frame is anything the engine sends: a result, an error or an event.
type frame struct {
	ID     *int64          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

type helloParams struct {
	ID       string        `json:"id"`
	Version  string        `json:"version"`
	API      string        `json:"api"`
	BaseURL  string        `json:"base_url,omitempty"`
	Provides helloProvides `json:"provides"`
}

type helloProvides struct {
	Sources []string `json:"sources,omitempty"`
	Docks   []string `json:"docks,omitempty"`
	Actions []string `json:"actions,omitempty"`
}

type helloResult struct {
	Granted   []string `json:"granted"`
	Providing []string `json:"providing"`
}

// Provides is what this build offers, by the manifest's ids: the overlay,
// the dock, and with something to drive, the actions.
func Provides(withActions bool) (sources, docks, actions []string) {
	if withActions {
		actions = actionIDs
	}
	return []string{"overlay"}, []string{"dock"}, actions
}

func (a *Adapter) hello(ctx context.Context, conn *ws.Conn) error {
	sources, docks, actions := Provides(a.opts.Controls != nil)
	if err := a.call(ctx, conn, 1, "plugin.hello", helloParams{
		ID: ID, Version: a.opts.Version, API: API, BaseURL: a.opts.BaseURL,
		Provides: helloProvides{Sources: sources, Docks: docks, Actions: actions},
	}); err != nil {
		return err
	}
	hctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	for {
		raw, err := conn.Read(hctx)
		if err != nil {
			return fmt.Errorf("no answer to plugin.hello: %w", err)
		}
		var f frame
		if json.Unmarshal(raw, &f) != nil || f.ID == nil || *f.ID != 1 {
			continue // an event before the answer: nothing to do yet
		}
		if f.Error != nil {
			return &helloError{f.Error.Code, f.Error.Message}
		}
		var res helloResult
		if err := json.Unmarshal(f.Result, &res); err != nil {
			return fmt.Errorf("plugin.hello's answer: %w", err)
		}
		a.mu.Lock()
		a.granted, a.providing = set(res.Granted), set(res.Providing)
		a.mu.Unlock()
		a.countsWanted(false)
		return nil
	}
}

func set(list []string) map[string]bool {
	m := make(map[string]bool, len(list))
	for _, s := range list {
		m[s] = true
	}
	return m
}

func (a *Adapter) providingList() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.providing) == 0 {
		return "nothing yet"
	}
	out := ""
	for _, slot := range []string{"chat.twitch", "chat.youtube", "events.twitch", "events.youtube", "viewers.twitch", "viewers.youtube"} {
		if a.providing[slot] {
			if out != "" {
				out += ", "
			}
			out += slot
		}
	}
	if out == "" {
		out = "nothing duplexchat reads"
	}
	return out
}

// Counting says whether the engine wants viewer counts from this copy: it
// holds a viewers slot. Counts are polled while it does, page or no page.
func (a *Adapter) Counting() bool {
	if a == nil {
		return false
	}
	return a.may("data:write:own", "viewers.twitch") || a.may("data:write:own", "viewers.youtube")
}

// countsWanted asks for fresh counts when the adapter has just started
// counting.
func (a *Adapter) countsWanted(was bool) {
	if !was && a.Counting() && a.opts.WantCounts != nil {
		go a.opts.WantCounts()
	}
}

// may says whether this connection holds scope and slot ("" for none).
func (a *Adapter) may(scope, slot string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.granted[scope] && (slot == "" || a.providing[slot])
}

// providesAny says whether it holds a slot of kind on any platform.
func (a *Adapter) providesAny(kind string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.providing[kind+".twitch"] || a.providing[kind+".youtube"]
}

type callFrame struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params"`
}

func (a *Adapter) call(ctx context.Context, conn *ws.Conn, id int64, method string, params any) error {
	b, err := json.Marshal(callFrame{id, method, params})
	if err != nil {
		return err
	}
	return conn.WriteText(ctx, b)
}

// send makes a call without waiting for its answer. The read loop sees the
// answer and logs a refusal.
func (a *Adapter) send(ctx context.Context, conn *ws.Conn, method string, params any) error {
	return a.call(ctx, conn, a.nextID.Add(1)+1, method, params)
}

// read handles what the engine sends until the connection ends.
func (a *Adapter) read(ctx context.Context, conn *ws.Conn) error {
	refused := 0
	for {
		raw, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var f frame
		if json.Unmarshal(raw, &f) != nil {
			continue
		}
		switch {
		case f.ID != nil:
			// The answer to a publish. A refusal is logged once per
			// connection: the same mistake would fill error.log.
			if f.Error != nil {
				if refused == 0 {
					a.opts.Log("castwright", fmt.Sprintf("Castwright refused a call (%d): %s", f.Error.Code, f.Error.Message))
				}
				refused++
			}
		case f.Event == "plugin.shutdown":
			var d struct {
				Reason string `json:"reason"`
			}
			json.Unmarshal(f.Data, &d)
			if d.Reason == "" {
				d.Reason = "no reason given"
			}
			return &shutdownError{d.Reason}
		case f.Event == "plugin.providers":
			var d struct {
				Providing []string `json:"providing"`
			}
			if json.Unmarshal(f.Data, &d) == nil {
				was := a.Counting()
				a.mu.Lock()
				a.providing = set(d.Providing)
				a.mu.Unlock()
				a.countsWanted(was)
				a.opts.Say("Castwright: now providing " + a.providingList() + ".")
				if a.opts.YouTubeFeed != nil && !a.usesFeed() {
					a.opts.YouTubeFeed.Lost()
				}
			}
		case strings.HasPrefix(f.Event, "chat.youtube."):
			a.youtubeFeed(f.Event, f.Data)
		case f.Event == "plugin.action":
			go a.action(ctx, conn, f.Data)
		}
		// Anything else is from a later v1, or not for a plugin: ignored.
	}
}

// usesFeed says whether YouTube chat comes from the engine's feed when it
// has it: granted, and not the YouTube events provider (the feed doesn't
// carry the typed events the chat page's reader publishes).
func (a *Adapter) usesFeed() bool {
	return a.opts.YouTubeFeed != nil && a.may(FeedScope, "") && !a.may("events:publish:youtube", "events.youtube")
}

// youtubeFeed hands one chat.youtube.* event to the feed.
func (a *Adapter) youtubeFeed(event string, data json.RawMessage) {
	if !a.usesFeed() {
		return
	}
	feed := a.opts.YouTubeFeed
	switch event {
	case "chat.youtube.message":
		feed.Message(data)
	case "chat.youtube.delete":
		var d struct {
			ID string `json:"id"`
		}
		if json.Unmarshal(data, &d) == nil {
			feed.Delete(d.ID)
		}
	case "chat.youtube.delete-user":
		var d struct {
			User struct {
				ID string `json:"id"`
			} `json:"user"`
		}
		if json.Unmarshal(data, &d) == nil {
			feed.DeleteUser(d.User.ID)
		}
	case "chat.youtube.feed":
		var d struct {
			State   string `json:"state"`
			Video   string `json:"video"`
			Channel struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"channel"`
			ExpectS int64 `json:"expect_s"`
		}
		if json.Unmarshal(data, &d) == nil {
			feed.State(d.Video, d.Channel.ID, d.Channel.Title, d.State, time.Duration(d.ExpectS)*time.Second)
		}
	}
}

// actionCall is plugin.action's data.
type actionCall struct {
	CallID string          `json:"call_id"`
	Action string          `json:"action"`
	Params json.RawMessage `json:"params"`
}

type actionResult struct {
	CallID string `json:"call_id"`
	Result any    `json:"result,omitempty"`
	Error  *Error `json:"error,omitempty"`
}

func (a *Adapter) action(ctx context.Context, conn *ws.Conn, data json.RawMessage) {
	var c actionCall
	if json.Unmarshal(data, &c) != nil || c.CallID == "" {
		return
	}
	res := actionResult{CallID: c.CallID}
	if !a.may("actions:provide", "") {
		res.Error = &Error{Code: 403, Message: "duplexchat wasn't granted actions:provide"}
	} else {
		res.Result, res.Error = a.runSafely(ctx, c)
	}
	if res.Error == nil && res.Result == nil {
		res.Result = map[string]any{}
	}
	a.send(ctx, conn, "plugin.action.result", res)
}

// runSafely runs an action; a panic is logged and answered as a 500, never
// the end of duplexchat.
func (a *Adapter) runSafely(ctx context.Context, c actionCall) (result any, failed *Error) {
	defer func() {
		if v := recover(); v != nil {
			a.opts.Log("castwright:"+c.Action, v)
			result, failed = nil, &Error{Code: 500, Message: "duplexchat failed to run " + c.Action}
		}
	}()
	return runAction(ctx, a.opts.Controls, c.Action, c.Params)
}

// forward publishes the feed to the engine for as long as the connection
// lasts. A listener the hub dropped for falling behind listens again.
func (a *Adapter) forward(ctx context.Context, conn *ws.Conn) {
	chat := newChatMapper(a.opts.SourcePlatform)
	events := newEventMapper(chat.platformOf)
	for ctx.Err() == nil {
		frames, gone, stop := a.opts.Feed.Listen(listenBuffer)
		if vf, ok := a.opts.Feed.(viewerFeed); ok {
			if v := vf.CurrentViewers(); v != nil {
				if b, err := json.Marshal(map[string]any{"type": "viewers", "viewers": v}); err == nil {
					a.publishEvents(ctx, conn, events, b)
				}
			}
		}
		func() {
			defer stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-gone:
					if ctx.Err() == nil {
						a.opts.Log("castwright", "the engine fell behind the chat; some messages didn't reach it")
					}
					return
				case raw := <-frames:
					a.publish(ctx, conn, chat, raw)
					a.publishEvents(ctx, conn, events, raw)
				}
			}
		}()
		select { // a hub that has stopped: don't spin
		case <-ctx.Done():
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// publishEvents makes the calls a frame means for stream events and
// counts, each only where this copy holds the scope and the slot.
func (a *Adapter) publishEvents(ctx context.Context, conn *ws.Conn, events *eventMapper, raw []byte) {
	for _, c := range events.mapFrame(raw) {
		if !a.may(c.scope, c.slot) {
			continue
		}
		if a.send(ctx, conn, c.method, c.params) == nil {
			events.sent(c)
		}
	}
}

func (a *Adapter) publish(ctx context.Context, conn *ws.Conn, chat *chatMapper, raw []byte) {
	params, platform, ok := chat.mapFrame(raw)
	if !ok {
		return
	}
	if platform == "" {
		// a clear of everything: only for the platforms this copy provides
		// (the engine clears only those anyway)
		if !a.may("chat:publish", "") || !a.providesAny("chat") {
			return
		}
	} else if !a.may("chat:publish", "chat."+platform) {
		return
	}
	a.send(ctx, conn, "chat.publish", params)
}
