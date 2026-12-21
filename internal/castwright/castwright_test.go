package castwright

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/castwright/castwrighttest"
	"github.com/castwright/chatwright/internal/hub"
)

const secret = "cw-plugin-token-do-not-print-0123456789"

var allChat = []string{"chat.twitch", "chat.youtube"}

var fullGrant = []string{"chat:publish", "events:publish:twitch", "events:publish:youtube", "data:write:own", "actions:provide", "sources:provide", "docks:provide"}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestResolve(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		flags   Flags
		mode    Mode
		api     string
		wantErr string
	}{
		{name: "off by default", mode: Off},
		{name: "managed by the engine's variables",
			env:  map[string]string{"CASTWRIGHT_API": "http://127.0.0.1:4466/", "CASTWRIGHT_PLUGIN_TOKEN_FILE": "/run/t", "CASTWRIGHT_PLUGIN_API": "1"},
			mode: Managed, api: "http://127.0.0.1:4466"},
		{name: "managed wins over the flags",
			env:   map[string]string{"CASTWRIGHT_API": "http://127.0.0.1:5000", "CASTWRIGHT_PLUGIN_TOKEN_FILE": "/run/t"},
			flags: Flags{On: true, TokenFile: "/other"}, mode: Managed, api: "http://127.0.0.1:5000"},
		{name: "an engine that speaks only another major",
			env:     map[string]string{"CASTWRIGHT_API": "http://127.0.0.1:4466", "CASTWRIGHT_PLUGIN_TOKEN_FILE": "/run/t", "CASTWRIGHT_PLUGIN_API": "2,3"},
			wantErr: "speaks plugin API 2,3"},
		{name: "one variable alone is not managed", env: map[string]string{"CASTWRIGHT_API": "http://127.0.0.1:4466"}, mode: Off},
		{name: "attached", flags: Flags{On: true, TokenFile: "/t"}, mode: Attached, api: DefaultAPI},
		{name: "attached elsewhere", flags: Flags{On: true, TokenFile: "/t", API: "http://localhost:9000"}, mode: Attached, api: "http://localhost:9000"},
		{name: "attached needs a token file", flags: Flags{On: true}, wantErr: "--castwright-token-file"},
		{name: "a bad address", flags: Flags{On: true, TokenFile: "/t", API: "127.0.0.1:4466"}, wantErr: "must look like"},
		{name: "flags without --castwright stay off", flags: Flags{TokenFile: "/t"}, mode: Off},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s, err := Resolve(env(c.env), c.flags)
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if s.Mode != c.mode || (c.api != "" && s.API != c.api) {
				t.Errorf("got %v %q, want %v %q", s.Mode, s.API, c.mode, c.api)
			}
		})
	}
}

func TestPluginVersion(t *testing.T) {
	for in, want := range map[string]string{"1.9.0": "1.9.0", "v1.10.2": "1.10.2", "dev": DevVersion, "": DevVersion, "1.9": DevVersion, "2.0.0-rc.1": "2.0.0-rc.1"} {
		if got := PluginVersion(in); got != want {
			t.Errorf("PluginVersion(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWSURL(t *testing.T) {
	for in, want := range map[string]string{"http://127.0.0.1:4466": "ws://127.0.0.1:4466/ws", "https://h:1/base/": "wss://h:1/base/ws"} {
		if got := wsURL(in); got != want {
			t.Errorf("wsURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// Off, the adapter starts nothing: no goroutine, no connection.
func TestOffStartsNothing(t *testing.T) {
	before := runtime.NumGoroutine()
	if a := Start(context.Background(), Options{}); a != nil {
		t.Fatal("Start with the adapter off returned an adapter")
	}
	if after := runtime.NumGoroutine(); after != before {
		t.Errorf("goroutines %d → %d", before, after)
	}
}

// rig is a hub, a fake engine and a running adapter.
type rig struct {
	t      *testing.T
	feed   *hub.Hub
	engine *castwrighttest.Engine
	ad     *Adapter
	cancel context.CancelFunc

	mu       sync.Mutex
	logs     []string
	stops    int
	stopped  chan struct{}
	stopOnce sync.Once
}

func newRig(t *testing.T, mode Mode, providing []string, tweak func(*Options)) *rig {
	t.Helper()
	return newRigGranted(t, mode, fullGrant, providing, tweak)
}

func newRigGranted(t *testing.T, mode Mode, granted, providing []string, tweak func(*Options)) *rig {
	t.Helper()
	r := &rig{t: t, stopped: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.feed = hub.New(hub.Options{})
	go r.feed.Run(ctx)
	r.engine = castwrighttest.New(secret, granted, providing)
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte(secret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Settings: Settings{Mode: mode, API: r.engine.URL, TokenFile: tokenFile},
		Version:  "1.9.0", BaseURL: "http://127.0.0.1:3131", Feed: r.feed,
		SourcePlatform: func(id string) string { return map[string]string{"tw1": "twitch", "yt1": "youtube"}[id] },
		Log:            func(where string, v any) { r.log(fmt.Sprintf("%s: %v", where, v)) },
		Say:            r.log,
		Shutdown: func() {
			r.mu.Lock()
			r.stops++
			r.mu.Unlock()
			r.stopOnce.Do(func() { close(r.stopped) })
		},
		Backoff: func(int) time.Duration { return 20 * time.Millisecond },
	}
	if tweak != nil {
		tweak(&opts)
	}
	r.ad = Start(ctx, opts)
	t.Cleanup(func() {
		cancel()
		r.engine.Close()
		select {
		case <-r.ad.Done():
		case <-time.After(3 * time.Second):
			t.Error("adapter didn't stop")
		}
		for _, l := range r.allLogs() {
			if strings.Contains(l, secret) {
				t.Errorf("the token was printed: %q", l)
			}
		}
	})
	return r
}

func (r *rig) log(s string) {
	r.mu.Lock()
	r.logs = append(r.logs, s)
	r.mu.Unlock()
}

func (r *rig) allLogs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.logs...)
}

func (r *rig) connected() *castwrighttest.Conn {
	r.t.Helper()
	c, ok := r.engine.WaitConnected(5 * time.Second)
	if !ok {
		r.t.Fatalf("the adapter didn't connect; logs: %q", r.allLogs())
	}
	return c
}

// publishWait publishes until the listener is surely subscribed: the
// adapter starts listening just after the hello, so the first message may
// come before it. Each try has its own id.
func (r *rig) expectPublish(m func(i int) hub.Msg) map[string]any {
	r.t.Helper()
	for i := 0; i < 50; i++ {
		r.feed.Publish(m(i))
		if c, ok := r.engine.NextCall("chat.publish", 100*time.Millisecond); ok {
			var p map[string]any
			json.Unmarshal(c.Params, &p)
			return p
		}
	}
	r.t.Fatal("nothing published")
	return nil
}

func twitchMsg(id string) hub.Msg {
	k := "solder_fumes"
	return hub.Msg{ID: id, Source: "tw1", AuthorKey: &k, JSON: []byte(fmt.Sprintf(
		`{"type":"msg","id":%q,"kind":"chat","author":{"name":"Solder_Fumes","color":"#1E90FF","roles":["sub","vip"],"key":"solder_fumes"},`+
			`"parts":[{"t":"text","v":"that cap is cooked "},{"t":"emote","url":"https://static-cdn.jtvnw.net/emoticons/v2/25/default/dark/1.0","alt":"Kappa"}],`+
			`"source":"tw1","platform":"twitch","channel":"iammrcupp","ts":1796674542120}`, id))}
}

func youtubeMsg(id string) hub.Msg {
	k := "UCx9"
	return hub.Msg{ID: id, Source: "yt1", AuthorKey: &k, JSON: []byte(fmt.Sprintf(
		`{"type":"msg","id":%q,"kind":"chat","author":{"name":"Flux Pen","color":null,"roles":[],"key":"UCx9"},`+
			`"parts":[{"t":"text","v":"is that the 2019 board again?"}],"source":"yt1","platform":"youtube","channel":"UCq3","ts":1796674563000}`, id))}
}

// The hello carries the manifest's id, the build's version, API 1, the
// address Chatwright serves on and what it offers; the token goes in the
// Authorization header, nowhere else.
func TestHello(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	r.connected()
	calls := r.engine.Calls()
	if len(calls) == 0 || calls[0].Method != "plugin.hello" {
		t.Fatalf("first call = %+v", calls)
	}
	var p map[string]any
	json.Unmarshal(calls[0].Params, &p)
	got, _ := json.Marshal(p)
	want := `{"api":"1","base_url":"http://127.0.0.1:3131","id":"chatwright","provides":{"docks":["dock"],"sources":["overlay"]},"version":"1.9.0"}`
	if string(got) != want {
		t.Errorf("hello = %s\nwant    %s", got, want)
	}
	if a := r.engine.Auth(); len(a) == 0 || a[0] != "Bearer "+secret {
		t.Errorf("Authorization = %q", a)
	}
}

// A feed message reaches the engine as the ChatMessage clients will hear.
func TestPublishChat(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	r.connected()
	p := r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) })
	if p["event"] != "chat.message" {
		t.Fatalf("event = %v", p["event"])
	}
	data, _ := json.Marshal(p["data"])
	var m map[string]any
	json.Unmarshal(data, &m)
	delete(m, "id")
	got, _ := json.Marshal(m)
	want := `{"at":"2026-12-07T20:15:42.120Z","channel":"iammrcupp","kind":"chat","parts":[{"text":"that cap is cooked ","type":"text"},{"alt":"Kappa","type":"emote","url":"https://static-cdn.jtvnw.net/emoticons/v2/25/default/dark/1.0"}],"platform":"twitch","user":{"color":"#1E90FF","display":"Solder_Fumes","id":"solder_fumes","login":"solder_fumes","roles":["subscriber","vip"]}}`
	if string(got) != want {
		t.Errorf("data = %s\nwant   %s", got, want)
	}
}

// Only the platforms the engine picked Chatwright for are published, and a
// plugin.providers change takes effect at once.
func TestPublishOnlyForProvidedSlots(t *testing.T) {
	r := newRig(t, Attached, []string{"chat.twitch"}, nil)
	c := r.connected()
	r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) })
	r.feed.Publish(youtubeMsg("yt-1"))
	r.feed.Publish(twitchMsg("tw-marker"))
	call, ok := r.engine.NextCall("chat.publish", 2*time.Second)
	if !ok || !strings.Contains(string(call.Params), "tw-marker") {
		t.Fatalf("expected only the Twitch marker, got %s", call.Params)
	}
	c.Event("plugin.providers", map[string]any{"providing": allChat})
	waitFor(t, "providing chat.youtube", func() bool { return r.ad.may("chat:publish", "chat.youtube") })
	r.feed.Publish(youtubeMsg("yt-2"))
	call, ok = r.engine.NextCall("chat.publish", 2*time.Second)
	if !ok || !strings.Contains(string(call.Params), "yt-2") {
		t.Fatalf("YouTube after the change: %s", call.Params)
	}
}

// Removals and clears follow the messages.
func TestPublishRemovals(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	r.connected()
	r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) })
	r.feed.Remove("tw-0") // may or may not be the one that landed; a later id surely did
	r.feed.Publish(twitchMsg("del-me"))
	// wait for del-me itself: calls left over from the burst above may
	// still be ahead of it on a slow machine
	for {
		c, ok := r.engine.NextCall("chat.publish", 2*time.Second)
		if !ok {
			t.Fatal("del-me was never published")
		}
		if strings.Contains(string(c.Params), `"id":"del-me"`) {
			break
		}
	}
	r.feed.Remove("del-me")
	r.feed.Remove("never-seen") // not one of ours: nothing to say
	r.feed.RemoveAuthor("yt1", "UCx9")
	r.feed.ClearSource("tw1")
	r.feed.ClearAll()
	var got []string
	for len(got) < 4 {
		c, ok := r.engine.NextCall("chat.publish", 2*time.Second)
		if !ok {
			break
		}
		if strings.Contains(string(c.Params), `"tw-`) {
			continue // the first Remove, if it found its message
		}
		got = append(got, string(c.Params))
	}
	want := []string{
		`{"event":"chat.delete","data":{"platform":"twitch","id":"del-me"}}`,
		`{"event":"chat.delete-user","data":{"platform":"youtube","user":{"id":"UCx9"}}}`,
		`{"event":"chat.clear","data":{"platform":"twitch"}}`,
		`{"event":"chat.clear","data":{}}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// The engine going away doesn't stop Chatwright: it reconnects and says
// hello again.
func TestReconnects(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	c := r.connected()
	c.Drop()
	r.connected()
	r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) })
}

// A refused hello is logged once, not on every retry, and retried.
func TestRefusedHelloLoggedOnce(t *testing.T) {
	r := newRig(t, Attached, allChat, func(o *Options) {})
	r.engine.Refuse(&castwrighttest.HelloError{Code: 409, Message: "version isn't the manifest's"})
	// the first connection may have been accepted before Refuse: drop it
	if c, ok := r.engine.WaitConnected(500 * time.Millisecond); ok {
		c.Drop()
	}
	waitFor(t, "several refused hellos", func() bool {
		n := 0
		for _, c := range r.engine.Calls() {
			if c.Method == "plugin.hello" {
				n++
			}
		}
		return n >= 4
	})
	n := 0
	for _, l := range r.allLogs() {
		if strings.Contains(l, "version isn't the manifest's") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("logged %d times: %q", n, r.allLogs())
	}
	r.engine.Refuse(nil)
	r.connected()
}

// Managed: plugin.shutdown stops Chatwright.
func TestShutdownManaged(t *testing.T) {
	r := newRig(t, Managed, allChat, nil)
	c := r.connected()
	start := time.Now()
	c.Event("plugin.shutdown", map[string]any{"reason": "engine-exit", "grace_ms": 2000})
	select {
	case <-r.stopped:
	case <-time.After(2 * time.Second):
		t.Fatal("no Shutdown within 2 s")
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
	select {
	case <-r.ad.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("adapter still running")
	}
}

// Attached: plugin.shutdown means the engine is going; Chatwright isn't.
// It carries on and connects again when the engine is back.
func TestShutdownAttached(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	c := r.connected()
	c.Event("plugin.shutdown", map[string]any{"reason": "restart", "grace_ms": 2000})
	r.connected()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.stops != 0 {
		t.Error("an attached copy was stopped")
	}
}

// Managed, with the engine gone for good, Chatwright goes too.
func TestManagedGivesUp(t *testing.T) {
	r := newRig(t, Managed, allChat, func(o *Options) { o.GiveUp = 300 * time.Millisecond })
	r.connected()
	r.engine.Close()
	select {
	case <-r.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("still running with the engine gone")
	}
}

// Events the adapter doesn't know (a later v1's) don't end the connection,
// and an action it doesn't offer gets an error, not silence.
func TestUnknownEventsAndActions(t *testing.T) {
	r := newRig(t, Attached, allChat, nil)
	c := r.connected()
	c.Event("plugin.something-new", map[string]any{"x": 1})
	c.Event("plugin.providers", map[string]any{"providing": allChat, "extra": true})
	c.Event("plugin.action", map[string]any{"call_id": "c-1", "action": "nope", "params": map[string]any{}, "timeout_ms": 5000})
	call, ok := r.engine.NextCall("plugin.action.result", 2*time.Second)
	if !ok {
		t.Fatal("no plugin.action.result")
	}
	if got := string(call.Params); got != `{"call_id":"c-1","error":{"code":404,"message":"Chatwright offers no action called nope"}}` {
		t.Errorf("result = %s", got)
	}
	r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) })
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The manifest that ships in the release archives says what the adapter
// says: its id, API and placeholder version, and every source and dock
// the hello offers.
func TestManifestMatchesTheAdapter(t *testing.T) {
	b, err := os.ReadFile("../../castwright/castwright-plugin.toml")
	if err != nil {
		t.Fatal(err)
	}
	m := string(b)
	for _, line := range []string{`id = "` + ID + `"`, `api = "` + API + `"`, `version = "` + DevVersion + `"`, `health = "/healthz"`} {
		if !strings.Contains(m, "\n"+line+"\n") && !strings.Contains(m, "\n"+line) {
			t.Errorf("manifest lacks %s", line)
		}
	}
	// a key's value: one line, or up to the closing bracket's own line
	section := func(key string) string {
		i := strings.Index(m, "\n"+key+" = [")
		if i < 0 {
			return ""
		}
		rest := m[i+1:]
		line, _, _ := strings.Cut(rest, "\n")
		if strings.HasSuffix(line, "[") {
			body, _, _ := strings.Cut(rest, "\n]")
			return body
		}
		return line
	}
	sources, docks, actions := Provides(true)
	for key, ids := range map[string][]string{"sources": sources, "docks": docks, "actions": actions} {
		s := section(key)
		for _, id := range ids {
			if !strings.Contains(s, `id = "`+id+`"`) {
				t.Errorf("manifest's %s lacks %q: %q", key, id, s)
			}
		}
	}
}
