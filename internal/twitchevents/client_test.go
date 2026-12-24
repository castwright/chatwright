package twitchevents

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/ws/wstest"
)

// --- fakes -------------------------------------------------------------

type fakeToken struct {
	mu       sync.Mutex
	signedIn bool
	scopes   []string
	dead     bool // Authorized answers ErrSignedOut
}

func (f *fakeToken) Self() (string, string, []string, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return "123", "iammrcupp", append([]string(nil), f.scopes...), f.signedIn
}

func (f *fakeToken) Authorized(ctx context.Context, call func(string, string) (oauth.Response, error)) (oauth.Response, error) {
	f.mu.Lock()
	dead := f.dead
	f.mu.Unlock()
	if dead {
		return oauth.Response{}, oauth.ErrSignedOut
	}
	return call("tok", "cid")
}

func allScopes() []string { return []string{"moderator:read:followers", "channel:read:redemptions"} }

// helix is a fake POST /helix/eventsub/subscriptions.
type helix struct {
	mu     sync.Mutex
	srv    *httptest.Server
	calls  []map[string]any
	status map[string][]int // by type: answers in turn, then 202
	header http.Header      // sent with every answer
}

func newHelix(t *testing.T) *helix {
	h := &helix{status: map[string][]int{}, header: http.Header{}}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body map[string]any
		json.Unmarshal(b, &body)
		body["_auth"] = r.Header.Get("Authorization") + " " + r.Header.Get("Client-Id") + " " + r.Method + " " + r.URL.Path
		h.mu.Lock()
		h.calls = append(h.calls, body)
		typ, _ := body["type"].(string)
		code := http.StatusAccepted
		if l := h.status[typ]; len(l) > 0 {
			code, h.status[typ] = l[0], l[1:]
		}
		for k, v := range h.header {
			w.Header()[k] = v
		}
		h.mu.Unlock()
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"message":"answer %d"}`, code)
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *helix) types() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []string
	for _, c := range h.calls {
		out = append(out, fmt.Sprint(c["type"], "@", c["transport"].(map[string]any)["session_id"]))
	}
	return out
}

// rec records what the client publishes and says.
type rec struct {
	mu      sync.Mutex
	lines   []string
	removed []string
	status  []string
	logs    []string
	delays  []time.Duration
}

func (r *rec) add(l *[]string, s string) { r.mu.Lock(); *l = append(*l, s); r.mu.Unlock() }
func (r *rec) get(l *[]string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), *l...)
}
func (r *rec) lastStatus() string {
	s := r.get(&r.status)
	if len(s) == 0 {
		return ""
	}
	return s[len(s)-1]
}

func (r *rec) handlers() app.Handlers {
	return app.Handlers{
		Message: func(f []app.Field) { r.add(&r.lines, string(app.Encode(f))) },
		Remove:  func(id string) { r.add(&r.removed, id) },
	}
}

type setup struct {
	c      *Client
	tok    *fakeToken
	helix  *helix
	rec    *rec
	kinds  atomic.Value // []string
	source atomic.Bool
	dials  atomic.Int32
	now    atomic.Int64 // unix ms
	cancel context.CancelFunc
	done   chan struct{}
}

func newSetup(t *testing.T, url string) *setup {
	s := &setup{tok: &fakeToken{signedIn: true, scopes: allScopes()}, helix: newHelix(t), rec: &rec{}, done: make(chan struct{})}
	s.kinds.Store([]string{"follow", "redemption"}) // hype trains: see hypeSetup
	s.source.Store(true)
	s.now.Store(time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC).UnixMilli())
	s.c = &Client{
		URL: url, APIBase: s.helix.srv.URL, Token: s.tok,
		Handlers: func(login string) (app.Handlers, bool) {
			if login != "iammrcupp" || !s.source.Load() {
				return app.Handlers{}, false
			}
			return s.rec.handlers(), true
		},
		Kinds:  func() []string { return s.kinds.Load().([]string) },
		Status: func(state, detail string) { s.rec.add(&s.rec.status, state+":"+detail) },
		Log:    func(where string, v any) { s.rec.add(&s.rec.logs, fmt.Sprint(v)) },
		Dial: func(ctx context.Context, u string) (Conn, error) {
			s.dials.Add(1)
			return defaultDial(ctx, u)
		},
		After: func(d time.Duration) <-chan time.Time {
			s.rec.mu.Lock()
			s.rec.delays = append(s.rec.delays, d)
			s.rec.mu.Unlock()
			ch := make(chan time.Time, 1)
			ch <- time.Time{}
			return ch
		},
		Now:         func() time.Time { return time.UnixMilli(s.now.Load()).UTC() },
		Rand:        func() float64 { return 0 },
		WelcomeWait: 2 * time.Second,
	}
	return s
}

func (s *setup) start(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go func() { s.c.Run(ctx); close(s.done) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-s.done:
		case <-time.After(5 * time.Second):
			t.Error("Run didn't return after cancel")
		}
	})
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if f() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// --- messages ------------------------------------------------------------

const ts = "2026-12-06T20:00:00.123456789Z"

func welcome(id string, keepalive int) string {
	return fmt.Sprintf(`{"metadata":{"message_id":"w-%s","message_type":"session_welcome","message_timestamp":%q},"payload":{"session":{"id":%q,"status":"connected","keepalive_timeout_seconds":%d,"reconnect_url":null}}}`, id, ts, id, keepalive)
}

func keepaliveMsg() string {
	return `{"metadata":{"message_id":"k","message_type":"session_keepalive","message_timestamp":"` + ts + `"},"payload":{}}`
}

func notification(id, typ, at, event string) string {
	return fmt.Sprintf(`{"metadata":{"message_id":%q,"message_type":"notification","message_timestamp":%q,"subscription_type":%q,"subscription_version":"1"},"payload":{"subscription":{"type":%q},"event":%s}}`, id, at, typ, typ, event)
}

func follow(id, login, name string) string {
	return notification(id, "channel.follow", ts, fmt.Sprintf(`{"user_id":"9%s","user_login":%q,"user_name":%q,"broadcaster_user_id":"123","followed_at":"2026-12-06T19:59:59.5Z"}`, id, login, name))
}

func redemption(id string) string {
	return notification(id, "channel.channel_points_custom_reward_redemption.add", ts, `{"id":"r","user_id":"77","user_login":"viewer","user_name":"Viewer","user_input":"hello","status":"unfulfilled","reward":{"id":"x","title":"Hydrate","cost":500,"prompt":"drink"},"redeemed_at":"2026-12-06T19:59:58Z"}`)
}

// builtin is an automatic reward redemption, shaped like the v2 example in
// Twitch's EventSub reference.
func builtin(id, rewardType, message string) string {
	return notification(id, "channel.channel_points_automatic_reward_redemption.add", ts, `{"broadcaster_user_id":"123","broadcaster_user_name":"Me","broadcaster_user_login":"me","user_id":"77","user_name":"Viewer","user_login":"viewer","id":"b","reward":{"type":"`+rewardType+`","channel_points":100,"emote":null},"message":`+message+`,"redeemed_at":"2026-12-06T19:59:57Z"}`)
}

func reconnectMsg(url string) string {
	return fmt.Sprintf(`{"metadata":{"message_id":"rc","message_type":"session_reconnect","message_timestamp":%q},"payload":{"session":{"id":"s1","status":"reconnecting","keepalive_timeout_seconds":null,"reconnect_url":%q}}}`, ts, url)
}

func revocation(typ, status string) string {
	return fmt.Sprintf(`{"metadata":{"message_id":"rv-%s","message_type":"revocation","message_timestamp":%q,"subscription_type":%q},"payload":{"subscription":{"type":%q,"status":%q}}}`, status, ts, typ, typ, status)
}

// server is a scripted EventSub: each connection runs script with a handle
// to it; the test waits on conns.
type server struct {
	*wstest.Server
	conns chan *wstest.Conn
	hold  chan struct{} // the handler returns (closing the socket) when this closes
}

func newServer(t *testing.T) *server {
	s := &server{conns: make(chan *wstest.Conn, 8), hold: make(chan struct{})}
	s.Server = wstest.NewServer(func(c *wstest.Conn) {
		s.conns <- c
		<-s.hold
	})
	t.Cleanup(func() { close(s.hold); s.Server.Close() })
	return s
}

func (s *server) next(t *testing.T) *wstest.Conn {
	t.Helper()
	select {
	case c := <-s.conns:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no connection")
		return nil
	}
}

// --- tests --------------------------------------------------------------

// welcome → one POST per kind this version shows, with the session's id and
// the right condition; then follows and redemptions show as lines.
func TestSubscribesAndShows(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	if got := strings.Join(s.helix.types(), " "); got != "channel.follow@s1 channel.channel_points_custom_reward_redemption.add@s1 channel.channel_points_automatic_reward_redemption.add@s1" {
		t.Fatalf("subscriptions = %s", got)
	}
	s.helix.mu.Lock()
	f, r, b := s.helix.calls[0], s.helix.calls[1], s.helix.calls[2]
	s.helix.mu.Unlock()
	if fmt.Sprintf("%v %v %v", b["version"], b["condition"], b["transport"]) != "2 map[broadcaster_user_id:123] map[method:websocket session_id:s1]" {
		t.Errorf("built-in redemption request = %v", b)
	}
	if fmt.Sprintf("%v %v %v", f["version"], f["condition"], f["_auth"]) != "2 map[broadcaster_user_id:123 moderator_user_id:123] Bearer tok cid POST /helix/eventsub/subscriptions" {
		t.Errorf("follow request = %v", f)
	}
	if fmt.Sprintf("%v %v %v", r["version"], r["condition"], r["transport"]) != "1 map[broadcaster_user_id:123] map[method:websocket session_id:s1]" {
		t.Errorf("redemption request = %v", r)
	}

	conn.WriteText(follow("f1", "newfan", "NewFan"))
	conn.WriteText(redemption("r1"))
	eventually(t, "two lines", func() bool { return len(s.rec.get(&s.rec.lines)) == 2 })
	lines := s.rec.get(&s.rec.lines)
	want := `{"id":"tw:es:f1","kind":"system","author":{"name":"NewFan","color":null,"roles":[],"key":"newfan"},"parts":[],"system":"NewFan followed!","event":{"platform_id":"f1","at":"2026-12-06T19:59:59.5Z","platform":"twitch","kind":"follow","user":{"id":"9f1","login":"newfan","display":"NewFan"}}}`
	if lines[0] != want {
		t.Errorf("follow line\n got %s\nwant %s", lines[0], want)
	}
	want = `{"id":"tw:es:r1","kind":"system","author":{"name":"Viewer","color":null,"roles":[],"key":"viewer"},"parts":[],"system":"Viewer redeemed Hydrate (500)","event":{"platform_id":"r1","at":"2026-12-06T19:59:58Z","platform":"twitch","kind":"redemption","user":{"id":"77","login":"viewer","display":"Viewer"},"reward":{"id":"x","title":"Hydrate"}}}`
	if lines[1] != want {
		t.Errorf("redemption line\n got %s\nwant %s", lines[1], want)
	}
	// the client never sends a data frame (Twitch closes with 4001)
	if f, err := conn.ReadFrame(100 * time.Millisecond); err == nil && f.Op != wstest.OpPong {
		t.Errorf("client sent %v %q", f.Op, f.Payload)
	}
}

func TestDuplicateAndStaleDropped(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	conn.WriteText(redemption("r1"))
	conn.WriteText(redemption("r1"))
	conn.WriteText(notification("old", "channel.channel_points_custom_reward_redemption.add", "2026-12-06T19:49:59Z", `{"user_login":"x","user_name":"X","reward":{"title":"T","cost":1}}`))
	conn.WriteText(notification("fresh", "channel.channel_points_custom_reward_redemption.add", "2026-12-06T19:50:01Z", `{"user_login":"y","user_name":"Y","reward":{"title":"T","cost":1}}`))
	conn.WriteText(`not json`)
	conn.WriteText(notification("u", "channel.unknown", ts, `{}`))
	eventually(t, "the fresh one", func() bool { return len(s.rec.get(&s.rec.lines)) == 2 })
	time.Sleep(50 * time.Millisecond)
	l := s.rec.get(&s.rec.lines)
	if len(l) != 2 || !strings.Contains(l[0], `"tw:es:r1"`) || !strings.Contains(l[1], `"tw:es:fresh"`) {
		t.Fatalf("lines = %v", l)
	}
}

// Twitch's built-in rewards show as redemption lines with the reward's
// name and cost, and the typed event carries that name as its reward. The viewer's message isn't repeated (IRC shows it), a
// redelivery shows once, and a type Twitch adds later still reads.
func TestBuiltinRewards(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	msg := `{"text":"Hello world! VoHiYo","fragments":[{"type":"text","text":"Hello world! ","emote":null},{"type":"emote","text":"VoHiYo","emote":{"id":"81274"}}]}`
	conn.WriteText(builtin("b1", "send_highlighted_message", msg))
	conn.WriteText(builtin("b1", "send_highlighted_message", msg))
	conn.WriteText(builtin("b2", "single_message_bypass_sub_mode", msg))
	conn.WriteText(builtin("b3", "random_sub_emote_unlock", "null"))
	conn.WriteText(builtin("b4", "chosen_sub_emote_unlock", "null"))
	conn.WriteText(builtin("b5", "chosen_modified_sub_emote_unlock", "null"))
	conn.WriteText(builtin("b6", "gigantify_an_emote", "null"))
	eventually(t, "six lines", func() bool { return len(s.rec.get(&s.rec.lines)) == 6 })
	time.Sleep(50 * time.Millisecond)
	l := s.rec.get(&s.rec.lines)
	want := `{"id":"tw:es:b1","kind":"system","author":{"name":"Viewer","color":null,"roles":[],"key":"viewer"},"parts":[],"system":"Viewer redeemed Highlight My Message (100)","event":{"platform_id":"b1","at":"2026-12-06T19:59:57Z","platform":"twitch","kind":"redemption","user":{"id":"77","login":"viewer","display":"Viewer"},"reward":{"title":"Highlight My Message"}}}`
	if len(l) != 6 || l[0] != want {
		t.Fatalf("lines = %v\nwant first %s", l, want)
	}
	for i, name := range []string{"Send a Message in Sub-Only Mode", "Unlock a Random Sub Emote", "Choose an Emote to Unlock", "Modify a Single Emote", "Gigantify An Emote"} {
		if !strings.Contains(l[i+1], `"system":"Viewer redeemed `+name+` (100)"`) {
			t.Errorf("line %d = %s, want %q", i+1, l[i+1], name)
		}
		if !strings.Contains(l[i+1], `"reward":{"title":"`+name+`"}`) {
			t.Errorf("line %d = %s, want the event's reward titled %q", i+1, l[i+1], name)
		}
	}
	for _, line := range l {
		if strings.Contains(line, "Hello world") {
			t.Errorf("message repeated: %s", line)
		}
	}
}

// A redemption's reward is cut to Castwright's limits, and left out when
// Twitch names nothing, so the engine never refuses the event over it.
func TestRewardLimits(t *testing.T) {
	if r := reward("", ""); r != nil {
		t.Errorf("empty reward = %+v, want nil", r)
	}
	long := strings.Repeat("é", app.MaxEventName+5)
	r := reward(strings.Repeat("i", app.MaxEventPlatformID+5), long)
	if r == nil || utf8.RuneCountInString(r.Title) != app.MaxEventName || utf8.RuneCountInString(r.ID) != app.MaxEventPlatformID {
		t.Fatalf("reward = %+v", r)
	}
	ev := app.Event{At: "2026-12-06T20:00:00Z", Platform: "twitch", Kind: app.KindRedemption, User: app.EventUser{Display: "V"}, Reward: r}
	if err := ev.Validate(); err != nil {
		t.Errorf("cut reward doesn't validate: %v", err)
	}
}

func TestBuiltinName(t *testing.T) {
	for typ, want := range map[string]string{
		"send_highlighted_message": "Highlight My Message",
		"some_new_reward":          "Some New Reward",
		"celebration":              "Celebration",
		"__odd__name_":             "Odd Name",
		"":                         "a built-in reward",
	} {
		if got := builtinName(typ); got != want {
			t.Errorf("builtinName(%q) = %q, want %q", typ, got, want)
		}
	}
}

// The dedup ring keeps the last 500 ids.
func TestDedupRing(t *testing.T) {
	c := &Client{}
	for i := 0; i < dedupSize; i++ {
		if c.dup(fmt.Sprint(i)) {
			t.Fatal("new id reads as seen")
		}
	}
	if !c.dup("0") || !c.dup("499") {
		t.Fatal("seen ids not remembered")
	}
	c.dup("500") // pushes "0" out
	if c.dup("0") {
		t.Fatal("oldest id should have been forgotten")
	}
	if len(c.seenRing) != dedupSize || len(c.seen) != dedupSize {
		t.Fatalf("ring %d, map %d", len(c.seenRing), len(c.seen))
	}
}

// More than 5 follows in 10 s collapse into one line that counts up, each
// count replacing the last; after a quiet 10 s follows show one by one.
func TestFollowFlood(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	for i := 1; i <= 8; i++ {
		conn.WriteText(follow(fmt.Sprint("f", i), fmt.Sprint("bot", i), fmt.Sprint("Bot", i)))
		n := i
		eventually(t, "a line", func() bool { return len(s.rec.get(&s.rec.lines)) == n })
		s.now.Add(1000)
	}
	l := s.rec.get(&s.rec.lines)
	for i := 0; i < 5; i++ {
		if !strings.Contains(l[i], fmt.Sprintf(`"Bot%d followed!"`, i+1)) {
			t.Errorf("line %d = %s", i, l[i])
		}
	}
	for i, want := range []string{"+1 new follower", "+2 new followers", "+3 new followers"} {
		if !strings.Contains(l[5+i], `"id":"tw:es:follows:f6:`+fmt.Sprint(i+1)+`"`) || !strings.Contains(l[5+i], `"system":"`+want+`"`) || strings.Contains(l[5+i], `"event"`) {
			t.Errorf("flood line %d = %s", i, l[5+i])
		}
	}
	if got := strings.Join(s.rec.get(&s.rec.removed), " "); got != "tw:es:follows:f6:1 tw:es:follows:f6:2" {
		t.Errorf("removed = %s", got)
	}
	s.now.Add(11000)
	conn.WriteText(follow("f9", "real", "Real"))
	eventually(t, "a line of its own", func() bool { return len(s.rec.get(&s.rec.lines)) == 9 })
	if l := s.rec.get(&s.rec.lines); !strings.Contains(l[8], `"Real followed!"`) {
		t.Errorf("after the flood = %s", l[8])
	}
}

// A missing scope isn't asked for; a 403 turns that kind off; the others
// carry on and the status says which.
func TestPartialPermissions(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.tok.scopes = []string{"channel:read:redemptions"}
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return strings.HasPrefix(s.rec.lastStatus(), "live:") })
	if got := s.rec.lastStatus(); got != "live:follows: needs permission on /setup" {
		t.Errorf("status = %s", got)
	}
	if got := strings.Join(s.helix.types(), " "); got != "channel.channel_points_custom_reward_redemption.add@s1 channel.channel_points_automatic_reward_redemption.add@s1" {
		t.Errorf("subscriptions = %s", got)
	}

	srv2 := newServer(t)
	s2 := newSetup(t, srv2.URL)
	s2.helix.status["channel.follow"] = []int{403}
	s2.helix.status["channel.channel_points_custom_reward_redemption.add"] = []int{409}
	s2.start(t)
	c2 := srv2.next(t)
	c2.WriteText(welcome("s2", 30))
	eventually(t, "live", func() bool { return strings.HasPrefix(s2.rec.lastStatus(), "live:") })
	if got := s2.rec.lastStatus(); got != "live:follows: needs permission on /setup" {
		t.Errorf("403 status = %s", got)
	}
	c2.WriteText(follow("f1", "a", "A"))
	c2.WriteText(redemption("r1"))
	eventually(t, "the redemption", func() bool { return len(s2.rec.get(&s2.rec.lines)) == 1 })
	if l := s2.rec.get(&s2.rec.lines); !strings.Contains(l[0], "redeemed") {
		t.Errorf("lines = %v", l)
	}
}

// Nothing subscribed: close and wait for a change, no reconnect loop.
func TestNothingSubscribedGoesIdle(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.helix.status["channel.follow"] = []int{403}
	s.helix.status["channel.channel_points_custom_reward_redemption.add"] = []int{400}
	s.helix.status["channel.channel_points_automatic_reward_redemption.add"] = []int{400}
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "error", func() bool { return strings.HasPrefix(s.rec.lastStatus(), "error:") })
	if got := s.rec.lastStatus(); got != "error:follows: needs permission on /setup; redemptions: Twitch refused it (400)" {
		t.Errorf("status = %s", got)
	}
	if f, err := conn.ReadFrame(2 * time.Second); err != nil || f.Op != wstest.OpClose {
		t.Errorf("want a close, got %v %v", f, err)
	}
	s.c.Kick() // nothing changed: still idle
	time.Sleep(100 * time.Millisecond)
	if n := s.dials.Load(); n != 1 {
		t.Errorf("dials = %d, want 1", n)
	}
	if l := s.rec.get(&s.rec.logs); len(l) != 2 || !strings.Contains(l[0], "400 answer 400") || !strings.Contains(l[1], "automatic_reward_redemption.add: 400") {
		t.Errorf("logs = %v", l)
	}
	// a new sign-in with fewer scopes is a change: it starts again
	s.tok.mu.Lock()
	s.tok.scopes = []string{"channel:read:redemptions"}
	s.tok.mu.Unlock()
	s.c.Kick()
	srv.next(t).WriteText(welcome("s2", 30))
	eventually(t, "the second try", func() bool { return len(s.helix.types()) == 5 })
}

// A sign-in that dies while subscribing: expired, idle until it changes.
func TestSignInExpired(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.tok.dead = true
	s.start(t)
	srv.next(t).WriteText(welcome("s1", 30))
	eventually(t, "expired", func() bool { return s.rec.lastStatus() == "error:"+expiredDetail })
	s.tok.mu.Lock()
	s.tok.signedIn, s.tok.dead = false, false
	s.tok.mu.Unlock()
	s.c.Kick()
	eventually(t, "signed out", func() bool { return s.rec.lastStatus() == "offline:sign in to Twitch on /setup" })
	if n := s.dials.Load(); n != 1 {
		t.Errorf("dials = %d, want 1", n)
	}
}

// session_reconnect: the new connection opens while the old one is still
// read; the old closes on the new welcome; nothing is resubscribed; an event
// sent on both shows once.
func TestReconnect(t *testing.T) {
	a := newServer(t)
	b := newServer(t)
	s := newSetup(t, a.URL)
	s.start(t)
	ca := a.next(t)
	ca.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	ca.WriteText(reconnectMsg(b.URL))
	cb := b.next(t)
	ca.WriteText(redemption("r1")) // the old one still delivers
	eventually(t, "a line from the old connection", func() bool { return len(s.rec.get(&s.rec.lines)) == 1 })
	cb.WriteText(welcome("s2", 30))
	if f, err := ca.ReadFrame(2 * time.Second); err != nil || f.Op != wstest.OpClose {
		t.Fatalf("old connection: want a close, got %v %v", f, err)
	}
	cb.WriteText(redemption("r1"))
	cb.WriteText(redemption("r2"))
	eventually(t, "r2", func() bool { return len(s.rec.get(&s.rec.lines)) == 2 })
	if got := len(s.helix.types()); got != 3 {
		t.Errorf("subscriptions = %v, want the first three only", s.helix.types())
	}
	if n := s.dials.Load(); n != 2 {
		t.Errorf("dials = %d", n)
	}
	if st := s.rec.get(&s.rec.status); strings.Join(st, "|") != "connecting:|live:" {
		t.Errorf("status = %v", st)
	}
}

// A reconnect URL that can't be reached: start over and resubscribe.
func TestReconnectDialFails(t *testing.T) {
	a := newServer(t)
	s := newSetup(t, a.URL)
	s.start(t)
	ca := a.next(t)
	ca.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	ca.WriteText(reconnectMsg("ws://127.0.0.1:1/ws"))
	a.next(t).WriteText(welcome("s3", 30))
	eventually(t, "resubscribed", func() bool { return len(s.helix.types()) == 6 })
	if got := strings.Join(s.helix.types()[3:], " "); got != "channel.follow@s3 channel.channel_points_custom_reward_redemption.add@s3 channel.channel_points_automatic_reward_redemption.add@s3" {
		t.Errorf("resubscribe = %s", got)
	}
}

// Silence past the keepalive: reconnect with backoff, resubscribe; a good
// session resets the backoff.
func TestKeepaliveAndBackoff(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.c.WelcomeWait = 150 * time.Millisecond
	s.start(t)
	c1 := srv.next(t)
	c1.WriteText(welcome("s1", 0)) // keepalive stays at WelcomeWait
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	for i := 0; i < 3; i++ { // keepalives hold it open past the timeout
		time.Sleep(80 * time.Millisecond)
		c1.WriteText(keepaliveMsg())
	}
	if n := s.dials.Load(); n != 1 {
		t.Fatalf("dropped despite keepalives: %d dials", n)
	}
	// silence → a new connection; no welcome on it → another
	c2 := srv.next(t)
	_ = c2
	c3 := srv.next(t)
	c3.WriteText(welcome("s3", 0))
	eventually(t, "resubscribed", func() bool { return len(s.helix.types()) == 6 })
	s.rec.mu.Lock()
	delays := append([]time.Duration(nil), s.rec.delays...)
	s.rec.mu.Unlock()
	if fmt.Sprint(delays) != "[1s 2s]" {
		t.Errorf("backoff = %v, want [1s 2s]", delays)
	}
	if st := s.rec.get(&s.rec.status); !strings.Contains(strings.Join(st, "|"), "connecting:lost the connection (Twitch went quiet); reconnecting") {
		t.Errorf("status = %v", st)
	}
}

// Backoff grows to 30 s and stops there.
func TestBackoffCaps(t *testing.T) {
	s := newSetup(t, "ws://127.0.0.1:1/ws")
	var n atomic.Int32
	s.c.After = func(d time.Duration) <-chan time.Time {
		s.rec.mu.Lock()
		s.rec.delays = append(s.rec.delays, d)
		s.rec.mu.Unlock()
		ch := make(chan time.Time, 1)
		if n.Add(1) < 8 {
			ch <- time.Time{}
		}
		return ch
	}
	s.c.Rand = func() float64 { return 0.5 }
	s.start(t)
	eventually(t, "8 waits", func() bool { return n.Load() >= 8 })
	s.rec.mu.Lock()
	got := fmt.Sprint(s.rec.delays)
	s.rec.mu.Unlock()
	if got != "[1.25s 2.25s 4.25s 8.25s 16.25s 30.25s 30.25s 30.25s]" {
		t.Errorf("delays = %s", got)
	}
}

func TestRevocation(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	conn.WriteText(revocation("channel.follow", "authorization_revoked"))
	eventually(t, "follows off", func() bool {
		return s.rec.lastStatus() == "live:follows: Twitch permission was removed; sign in again on /setup"
	})
	conn.WriteText(follow("f1", "a", "A")) // revoked: not shown even if sent
	conn.WriteText(revocation("channel.channel_points_custom_reward_redemption.add", "version_removed"))
	eventually(t, "custom rewards off", func() bool {
		return s.rec.lastStatus() == "live:follows: Twitch permission was removed; sign in again on /setup; custom rewards: Twitch withdrew this event; Chatwright needs an update"
	})
	conn.WriteText(revocation("channel.channel_points_automatic_reward_redemption.add", "version_removed"))
	eventually(t, "all off", func() bool { return strings.HasPrefix(s.rec.lastStatus(), "error:") })
	if got := s.rec.lastStatus(); got != "error:follows: Twitch permission was removed; sign in again on /setup; redemptions: Twitch withdrew this event; Chatwright needs an update" {
		t.Errorf("status = %s", got)
	}
	if l := s.rec.get(&s.rec.lines); len(l) != 0 {
		t.Errorf("lines = %v", l)
	}
	if l := strings.Join(s.rec.get(&s.rec.logs), "|"); !strings.Contains(l, "needs an update") {
		t.Errorf("logs = %s", l)
	}
	time.Sleep(50 * time.Millisecond)
	if n := s.dials.Load(); n != 1 {
		t.Errorf("reconnected after everything was revoked: %d dials", n)
	}
	for _, st := range []string{"user_removed", "moderator_removed", "chat_user_banned"} {
		if revokedDetail(st) == "" {
			t.Errorf("no words for %s", st)
		}
	}
}

// Twitch's close codes are logged with their meaning and shown; then it
// reconnects.
func TestCloseCodes(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.start(t)
	c1 := srv.next(t)
	c1.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	c1.SendClose(4003, "")
	srv.next(t)
	eventually(t, "logged", func() bool { return len(s.rec.get(&s.rec.logs)) == 1 })
	if l := s.rec.get(&s.rec.logs)[0]; l != "EventSub closed: 4003 connection unused" {
		t.Errorf("log = %s", l)
	}
	if st := strings.Join(s.rec.get(&s.rec.status), "|"); !strings.Contains(st, "connecting:Twitch closed the connection (4003, connection unused); reconnecting") {
		t.Errorf("status = %s", st)
	}
	for code := 4000; code <= 4007; code++ {
		if closeMeaning[code] == "" {
			t.Errorf("no meaning for %d", code)
		}
	}
}

// Off, signed out, no matching source: no connection, and the card says
// why. A Kick that changes nothing keeps a session; one that changes the
// wanted kinds starts over.
func TestWhenItRuns(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.kinds.Store([]string(nil))
	s.start(t)
	eventually(t, "off", func() bool { return s.rec.lastStatus() == "off:" })
	s.kinds.Store([]string{"poll"}) // not in this version
	s.c.Kick()
	time.Sleep(50 * time.Millisecond)
	s.kinds.Store([]string{"follow"})
	s.tok.mu.Lock()
	s.tok.signedIn = false
	s.tok.mu.Unlock()
	s.c.Kick()
	eventually(t, "signed out", func() bool { return s.rec.lastStatus() == "offline:sign in to Twitch on /setup" })
	s.source.Store(false)
	s.tok.mu.Lock()
	s.tok.signedIn = true
	s.tok.mu.Unlock()
	s.c.Kick()
	eventually(t, "no source", func() bool {
		return s.rec.lastStatus() == "offline:add your own channel, twitch.tv/iammrcupp, as a source"
	})
	s.tok.mu.Lock()
	s.tok.scopes = nil
	s.tok.mu.Unlock()
	s.source.Store(true)
	s.c.Kick()
	eventually(t, "no scopes", func() bool {
		return s.rec.lastStatus() == "error:Twitch events need permissions; grant them on /setup"
	})
	if n := s.dials.Load(); n != 0 {
		t.Fatalf("dialled %d times before it could run", n)
	}
	s.tok.mu.Lock()
	s.tok.scopes = allScopes()
	s.tok.mu.Unlock()
	s.c.Kick()
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })

	// the panel forgets the status when the toggle flips; a Kick that
	// changes nothing says it again and keeps the session
	s.rec.add(&s.rec.status, "reset:")
	for i := 0; i < 5; i++ {
		s.c.Kick()
	}
	eventually(t, "restated", func() bool { return s.rec.lastStatus() == "live:" })
	if n := s.dials.Load(); n != 1 {
		t.Fatalf("dials = %d after no-change kicks", n)
	}
	// turning a kind on is a change: a new session subscribes to both
	s.kinds.Store([]string{"follow", "redemption"})
	s.c.Kick()
	if f, err := conn.ReadFrame(2 * time.Second); err != nil || f.Op != wstest.OpClose {
		t.Fatalf("old session: want a close, got %v %v", f, err)
	}
	srv.next(t).WriteText(welcome("s2", 30))
	eventually(t, "both", func() bool { return len(s.helix.types()) == 4 })
	// off: the session ends
	s.kinds.Store([]string(nil))
	s.c.Kick()
	eventually(t, "off again", func() bool { return s.rec.lastStatus() == "off:" })
}

// A panic while showing one event loses that event only.
func TestPanicInHandlerIsContained(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	var calls atomic.Int32
	s.c.Handlers = func(login string) (app.Handlers, bool) {
		return app.Handlers{Message: func(f []app.Field) {
			if calls.Add(1) == 1 {
				panic("boom")
			}
			s.rec.add(&s.rec.lines, string(app.Encode(f)))
		}}, true
	}
	s.start(t)
	conn := srv.next(t)
	conn.WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	conn.WriteText(redemption("r1"))
	conn.WriteText(redemption("r2"))
	eventually(t, "r2", func() bool { return len(s.rec.get(&s.rec.lines)) == 1 })
	if l := s.rec.get(&s.rec.logs); len(l) != 1 || l[0] != "boom" {
		t.Errorf("logs = %v", l)
	}
	if n := s.dials.Load(); n != 1 {
		t.Errorf("dials = %d", n)
	}
}

// 429 while subscribing: wait for Ratelimit-Reset and try once more.
func TestRateLimited(t *testing.T) {
	srv := newServer(t)
	s := newSetup(t, srv.URL)
	s.helix.status["channel.follow"] = []int{429}
	s.helix.header.Set("Ratelimit-Reset", fmt.Sprint(time.UnixMilli(s.now.Load()).Add(3*time.Second).Unix()))
	s.start(t)
	srv.next(t).WriteText(welcome("s1", 30))
	eventually(t, "live", func() bool { return s.rec.lastStatus() == "live:" })
	if got := len(s.helix.types()); got != 4 {
		t.Errorf("calls = %v", s.helix.types())
	}
	s.rec.mu.Lock()
	d := fmt.Sprint(s.rec.delays)
	s.rec.mu.Unlock()
	if d != "[3s]" {
		t.Errorf("waited %s", d)
	}
}

// A reset too far away: reconnect later instead.
func TestRateLimitedTooLong(t *testing.T) {
	c := &Client{Now: func() time.Time { return time.Unix(1000, 0) }}
	r := oauth.Response{Header: http.Header{"Ratelimit-Reset": {"1060"}}}
	if d := c.resetIn(r); d != time.Minute {
		t.Errorf("resetIn = %v", d)
	}
	if d := c.resetIn(oauth.Response{}); d != time.Second {
		t.Errorf("no header = %v", d)
	}
	if d := c.resetIn(oauth.Response{Header: http.Header{"Ratelimit-Reset": {"10"}}}); d != 0 {
		t.Errorf("past = %v", d)
	}
}

// An event that wouldn't pass Castwright's checks still shows, without the
// event object, and is logged.
func TestInvalidEventShowsWithoutObject(t *testing.T) {
	s := newSetup(t, "")
	w := want{h: s.rec.handlers()}
	s.c.init()
	s.c.publish(w, "tw:es:x", app.Author{Name: "N", Roles: []string{}}, "N followed!", app.Event{At: "nope", Platform: "twitch", Kind: app.KindFollow})
	l := s.rec.get(&s.rec.lines)
	if len(l) != 1 || strings.Contains(l[0], `"event"`) || !strings.Contains(l[0], `"system":"N followed!"`) {
		t.Errorf("lines = %v", l)
	}
	if lg := s.rec.get(&s.rec.logs); len(lg) != 1 || !strings.Contains(lg[0], "`at`") {
		t.Errorf("logs = %v", lg)
	}
}

func TestReconnectDetail(t *testing.T) {
	if got := reconnectDetail(nil); got != "reconnecting" {
		t.Error(got)
	}
	if got := reconnectDetail(errors.New("x")); got != "lost the connection (x); reconnecting" {
		t.Error(got)
	}
}
