package server

// Channel actions (#109): the /api/act routes and the Act dispatcher.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/castwright/chatwright/internal/actions"
	"github.com/castwright/chatwright/internal/hub"
)

type fakeSettings struct {
	mu sync.Mutex
	on map[string]bool
}

func (f *fakeSettings) ActionOn(p string) bool { f.mu.Lock(); defer f.mu.Unlock(); return f.on[p] }
func (f *fakeSettings) SetAction(p string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on[p] = on
}

type fakeModerator struct {
	mu     sync.Mutex
	got    []Action
	answer func(Action) (SendResult, error)
	status ActionStatus
	modes  func(Subject) (ChatModes, SendResult, error)
	read   []Subject
}

func (f *fakeModerator) ReadModes(_ context.Context, sub Subject) (ChatModes, SendResult, error) {
	f.mu.Lock()
	f.read = append(f.read, sub)
	f.mu.Unlock()
	if f.modes != nil {
		return f.modes(sub)
	}
	return ChatModes{Slow: 30, Followers: -1, EmoteOnly: true}, SendResult{OK: true}, nil
}

func (f *fakeModerator) Act(_ context.Context, a Action) (SendResult, error) {
	f.mu.Lock()
	f.got = append(f.got, a)
	f.mu.Unlock()
	if f.answer != nil {
		return f.answer(a)
	}
	return SendResult{OK: true}, nil
}
func (f *fakeModerator) ActionStatus() ActionStatus { return f.status }

// actRig: a Twitch source "tw1" on examplechannel, a YouTube source "yt1",
// one message from each in the index, and a Shared Chat message read by tw1
// and tw2.
type actRig struct {
	*api
	settings *fakeSettings
	mods     map[string]*fakeModerator
}

func newActRig(on ...string) *actRig {
	settings := &fakeSettings{on: map[string]bool{}}
	for _, p := range on {
		settings.on[p] = true
	}
	refs := actions.NewIndex(10)
	msg := func(platform, id, source, author string, r hub.Ref) {
		refs.Add(platform, hub.Msg{ID: id, Source: source, AuthorKey: &author, Ref: &r})
	}
	msg("twitch", "tw:m1", "tw1", "viewer", hub.Ref{UserID: "42", NativeID: "m1", RoomID: "100"})
	msg("twitch", "tw:shared", "tw1", "guest", hub.Ref{UserID: "77", NativeID: "own-1", RoomID: "100"})
	msg("twitch", "tw:shared", "tw2", "guest", hub.Ref{UserID: "77", NativeID: "own-2", RoomID: "200"})
	msg("youtube", "yt:v1", "yt1", "UCaaaaaaaaaaaaaaaaaaaaaa", hub.Ref{NativeID: "Chw1"})
	msg("twitch", "tw:gone", "removed", "x", hub.Ref{UserID: "1", NativeID: "g"})
	srcs := map[string][2]string{"tw1": {"twitch", "examplechannel"}, "tw2": {"twitch", "partner"}, "yt1": {"youtube", "Example Channel"}}
	mods := map[string]*fakeModerator{"twitch": {status: ActionStatus{SignedIn: true}}, "youtube": {status: ActionStatus{SignedIn: true}}}
	return &actRig{
		api: startAPI(Options{
			Actions:    settings,
			Refs:       refs,
			Moderators: map[string]Moderator{"twitch": mods["twitch"], "youtube": mods["youtube"]},
			Source: func(id string) (string, string, bool) {
				s, ok := srcs[id]
				return s[0], s[1], ok
			},
		}),
		settings: settings, mods: mods,
	}
}

func (r *actRig) act(platform, name string, body map[string]any) (int, map[string]any) {
	return r.post("/api/act/"+platform+"/"+name, body, nil)
}

func (r *actRig) last(p string) Action {
	m := r.mods[p]
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.got) == 0 {
		return Action{}
	}
	return m.got[len(m.got)-1]
}

func (r *actRig) calls() int {
	n := 0
	for _, m := range r.mods {
		m.mu.Lock()
		n += len(m.got)
		m.mu.Unlock()
	}
	return n
}

// Off by default: every action answers actions_off and nothing reaches the
// platform, even a well-formed one.
func TestActOffByDefault(t *testing.T) {
	r := newActRig()
	for _, c := range []struct{ p, a string }{{"twitch", "ban"}, {"twitch", "raid"}, {"youtube", "delete"}} {
		code, out := r.act(c.p, c.a, map[string]any{"message": "tw:m1", "to": "someone"})
		if code != 403 || out["code"] != "actions_off" || !strings.Contains(fmt.Sprint(out["error"]), "/setup") {
			t.Errorf("%s/%s: %d %v", c.p, c.a, code, out)
		}
	}
	if r.calls() != 0 {
		t.Fatal("an action reached the platform while off")
	}
	// on for Twitch only
	r.settings.SetAction("twitch", true)
	if code, out := r.act("twitch", "delete", map[string]any{"message": "tw:m1"}); code != 200 || out["result"].(map[string]any)["ok"] != true {
		t.Errorf("twitch on: %d %v", code, out)
	}
	if code, out := r.act("youtube", "delete", map[string]any{"message": "yt:v1"}); code != 403 || out["code"] != "actions_off" {
		t.Errorf("youtube still off: %d %v", code, out)
	}
}

// The same gate as /api/send: no token, a wrong token, cross-origin or off
// loopback is refused before the opt-in is even looked at.
func TestActIsGatedLikeSend(t *testing.T) {
	r := newActRig("twitch")
	for _, c := range []struct {
		name    string
		headers map[string]string
	}{
		{"no token", map[string]string{"X-Dock-Token": ""}},
		{"wrong token", map[string]string{"X-Dock-Token": "nope"}},
		{"cross-origin", map[string]string{"Origin": "http://evil.example"}},
		{"no origin", map[string]string{"Origin": ""}},
		{"foreign host", map[string]string{"Host": "evil.example:3131"}},
	} {
		code, _ := r.post("/api/act/twitch/delete", map[string]any{"message": "tw:m1"}, c.headers)
		if code < 400 {
			t.Errorf("%s: %d", c.name, code)
		}
	}
	code, _ := r.do(http.MethodGet, "/api/act/state", nil, "")
	if code != 403 {
		t.Errorf("state without a token: %d", code)
	}
	code, _ = r.post("/api/act/settings", map[string]any{"twitch": true}, map[string]string{"X-Dock-Token": ""})
	if code != 403 {
		t.Errorf("settings without a token: %d", code)
	}
	if r.calls() != 0 {
		t.Fatal("a refused request reached the platform")
	}
}

// A message resolves to its source and the platform's own IDs; a Shared
// Chat message goes to the source the dock names, else the first that read
// it; an unknown or evicted one says to use the name.
func TestActResolvesTheMessage(t *testing.T) {
	r := newActRig("twitch", "youtube")
	r.act("twitch", "delete", map[string]any{"message": "tw:m1"})
	if got, want := r.last("twitch").Subject, (Subject{Source: "tw1", Channel: "examplechannel", UserKey: "viewer", UserID: "42", MessageID: "m1", RoomID: "100"}); got != want {
		t.Errorf("m1: %+v", got)
	}
	r.act("twitch", "delete", map[string]any{"message": "tw:shared", "source": "tw2"})
	if got := r.last("twitch").Subject; got.Source != "tw2" || got.MessageID != "own-2" || got.RoomID != "200" || got.Channel != "partner" {
		t.Errorf("shared in tw2: %+v", got)
	}
	r.act("twitch", "timeout", map[string]any{"message": "tw:shared", "seconds": 60})
	if got := r.last("twitch").Subject; got.Source != "tw1" || got.MessageID != "own-1" {
		t.Errorf("shared, no source: %+v", got)
	}
	r.act("youtube", "ban", map[string]any{"message": "yt:v1"})
	if got := r.last("youtube").Subject; got.UserID != "UCaaaaaaaaaaaaaaaaaaaaaa" || got.MessageID != "Chw1" || got.DataAPI {
		t.Errorf("youtube: %+v", got)
	}
	n := r.calls()
	for _, c := range []struct{ p, id string }{{"twitch", "tw:nope"}, {"twitch", "yt:v1"}, {"twitch", "tw:gone"}, {"youtube", "tw:m1"}} {
		code, out := r.act(c.p, "delete", map[string]any{"message": c.id})
		if code != 404 || out["code"] != "unknown_message" {
			t.Errorf("%s %s: %d %v", c.p, c.id, code, out)
		}
	}
	if r.calls() != n {
		t.Fatal("an unknown message reached the platform")
	}
}

// Without a message: a source of that platform and a user as the platform
// names them. A known Twitch login carries its user ID.
func TestActByName(t *testing.T) {
	r := newActRig("twitch", "youtube")
	if code, out := r.act("twitch", "ban", map[string]any{"source": "tw1", "user": "Viewer", "reason": "  spam  "}); code != 200 {
		t.Fatalf("%d %v", code, out)
	}
	if a := r.last("twitch"); a.Subject != (Subject{Source: "tw1", Channel: "examplechannel", UserKey: "Viewer", UserID: "42"}) || a.Reason != "spam" {
		t.Errorf("by login: %+v", a)
	}
	r.act("twitch", "unban", map[string]any{"source": "tw1", "user": "stranger"})
	if a := r.last("twitch"); a.Subject.UserKey != "stranger" || a.Subject.UserID != "" {
		t.Errorf("unknown login: %+v", a)
	}
	r.act("youtube", "timeout", map[string]any{"source": "yt1", "user": "UCbbbbbbbbbbbbbbbbbbbbbb", "seconds": 300})
	if a := r.last("youtube"); a.Subject.UserID != "UCbbbbbbbbbbbbbbbbbbbbbb" || a.Seconds != 300 {
		t.Errorf("youtube by channel: %+v", a)
	}
	n := r.calls()
	for _, c := range []struct {
		p, a string
		body map[string]any
	}{
		{"twitch", "ban", map[string]any{"source": "yt1", "user": "viewer"}},        // another platform's source
		{"twitch", "ban", map[string]any{"source": "nope", "user": "viewer"}},       // no such source
		{"twitch", "ban", map[string]any{"source": "tw1", "user": "not a login!"}},  // not a login
		{"youtube", "ban", map[string]any{"source": "yt1", "user": "Example Name"}}, // not a channel ID
		{"twitch", "delete", map[string]any{"source": "tw1", "user": "viewer"}},     // delete needs a message
		{"twitch", "ban", map[string]any{}},
		{"twitch", "ban", map[string]any{"message": ""}},
	} {
		if code, out := r.act(c.p, c.a, c.body); code != 400 || out["code"] != "bad_request" {
			t.Errorf("%s/%s %v: %d %v", c.p, c.a, c.body, code, out)
		}
	}
	if r.calls() != n {
		t.Fatal("a bad request reached the platform")
	}
}

// Each action's arguments are checked before anything is sent.
func TestActArguments(t *testing.T) {
	r := newActRig("twitch", "youtube")
	m := map[string]any{"message": "tw:m1"}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range m {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	bad := []struct {
		p, a string
		body map[string]any
	}{
		{"twitch", "timeout", with(nil)},
		{"twitch", "timeout", with(map[string]any{"seconds": 0})},
		{"twitch", "timeout", with(map[string]any{"seconds": 1.5})},
		{"twitch", "timeout", with(map[string]any{"seconds": "60"})},
		{"twitch", "timeout", with(map[string]any{"seconds": 1209601})},
		{"youtube", "timeout", map[string]any{"message": "yt:v1", "seconds": 86401}},
		{"twitch", "ban", with(map[string]any{"reason": strings.Repeat("x", 501)})},
		{"twitch", "ban", with(map[string]any{"reason": 5})},
		{"twitch", "warn", with(nil)},
		{"twitch", "warn", with(map[string]any{"reason": "   "})},
		{"twitch", "clear-chat", map[string]any{}},
		{"twitch", "modes", map[string]any{"source": "tw1"}},
		{"twitch", "modes", map[string]any{"source": "tw1", "slow": 2}},
		{"twitch", "modes", map[string]any{"source": "tw1", "slow": 121}},
		{"twitch", "modes", map[string]any{"source": "tw1", "followers": -2}},
		{"twitch", "modes", map[string]any{"source": "tw1", "subs": "yes"}},
		{"twitch", "raid", map[string]any{}},
		{"twitch", "raid", map[string]any{"to": "two words"}},
		{"twitch", "shoutout", map[string]any{"to": "someone"}}, // no source
		{"twitch", "announce", map[string]any{"source": "tw1", "text": " "}},
		{"twitch", "announce", map[string]any{"source": "tw1", "text": strings.Repeat("x", 501)}},
		{"twitch", "announce", map[string]any{"source": "tw1", "text": "hi", "color": "red"}},
	}
	for _, c := range bad {
		if code, out := r.act(c.p, c.a, c.body); code != 400 || out["code"] != "bad_request" {
			t.Errorf("%s/%s %v: %d %v", c.p, c.a, c.body, code, out)
		}
	}
	if r.calls() != 0 {
		t.Fatal("a bad request reached the platform")
	}
	good := []struct {
		p, a  string
		body  map[string]any
		check func(Action) bool
	}{
		{"twitch", "timeout", with(map[string]any{"seconds": 600, "reason": "calm down"}), func(a Action) bool { return a.Seconds == 600 && a.Reason == "calm down" }},
		{"twitch", "warn", with(map[string]any{"reason": "rule 2"}), func(a Action) bool { return a.Reason == "rule 2" }},
		{"twitch", "clear-chat", map[string]any{"source": "tw1"}, func(a Action) bool { return a.Subject.Channel == "examplechannel" }},
		{"twitch", "modes", map[string]any{"source": "tw1", "slow": 0, "followers": -1, "emoteOnly": true}, func(a Action) bool {
			return *a.Modes.Slow == 0 && *a.Modes.Followers == -1 && *a.Modes.EmoteOnly && a.Modes.Subs == nil && a.Modes.Unique == nil
		}},
		{"twitch", "raid", map[string]any{"to": "friend_1"}, func(a Action) bool { return a.To == "friend_1" }},
		{"twitch", "raid-cancel", map[string]any{}, func(a Action) bool { return a.Name == "raid-cancel" }},
		{"twitch", "shoutout", map[string]any{"source": "tw1", "to": "friend_1"}, func(a Action) bool { return a.To == "friend_1" && a.Subject.Source == "tw1" }},
		{"twitch", "shoutout", map[string]any{"message": "tw:m1"}, func(a Action) bool { return a.To == "viewer" && a.Subject.Source == "tw1" }},
		{"twitch", "announce", map[string]any{"source": "tw1", "text": " hello\nall ", "color": "purple"}, func(a Action) bool { return a.Text == "hello all" && a.Color == "purple" }},
	}
	for _, c := range good {
		code, out := r.act(c.p, c.a, c.body)
		if code != 200 || !c.check(r.last(c.p)) {
			t.Errorf("%s/%s: %d %v, got %+v", c.p, c.a, code, out, r.last(c.p))
		}
	}
	// a platform's own action list: no raids on YouTube, no unknown actions
	for _, c := range []struct{ p, a string }{{"youtube", "raid"}, {"youtube", "warn"}, {"twitch", "nuke"}} {
		if code, out := r.act(c.p, c.a, map[string]any{}); code != 404 || out["code"] != "not_found" {
			t.Errorf("%s/%s: %d %v", c.p, c.a, code, out)
		}
	}
}

// The platform's answer comes back as a result, like a reply's; an error
// or a panic is logged and never shown.
func TestActResults(t *testing.T) {
	r := newActRig("twitch")
	var logged []string
	r.srv.opts.Log = func(kind string, what any) { logged = append(logged, fmt.Sprint(kind, ": ", what)) }
	tw := r.mods["twitch"]
	tw.answer = func(Action) (SendResult, error) {
		return SendResult{Code: "rate_limited", Reason: "Slow down.", RetryAfter: 7}, nil
	}
	_, out := r.act("twitch", "delete", map[string]any{"message": "tw:m1"})
	if !reflect.DeepEqual(out, map[string]any{"result": map[string]any{"ok": false, "code": "rate_limited", "reason": "Slow down.", "retryAfter": float64(7)}}) {
		t.Errorf("rate limited: %v", out)
	}
	tw.answer = func(Action) (SendResult, error) { return SendResult{}, errors.New("FAKE_TOKEN_x") }
	_, out = r.act("twitch", "delete", map[string]any{"message": "tw:m1"})
	tw.answer = func(Action) (SendResult, error) { panic("FAKE_TOKEN_y") }
	_, out2 := r.act("twitch", "delete", map[string]any{"message": "tw:m1"})
	for _, o := range []map[string]any{out, out2} {
		if !reflect.DeepEqual(o, map[string]any{"result": map[string]any{"ok": false, "code": "error", "reason": "Couldn't reach Twitch."}}) {
			t.Errorf("error: %v", o)
		}
	}
	if len(logged) != 2 || !strings.HasPrefix(logged[0], "act:twitch:delete: ") {
		t.Errorf("logged %v", logged)
	}
	// no moderator for the platform yet: unsupported, not an error
	r.srv.opts.Moderators = nil
	_, out = r.act("twitch", "delete", map[string]any{"message": "tw:m1"})
	if res := out["result"].(map[string]any); res["code"] != "unsupported" {
		t.Errorf("no moderator: %v", out)
	}
	// a copy that doesn't own sending doesn't act either
	r.srv.opts.Disabled = func() string { return "Another copy is sending." }
	if code, out := r.act("twitch", "delete", map[string]any{"message": "tw:m1"}); code != 409 || out["code"] != "sending_disabled" {
		t.Errorf("disabled: %d %v", code, out)
	}
}

// /api/act/state and /api/act/settings.
func TestActStateAndSettings(t *testing.T) {
	r := newActRig()
	r.mods["twitch"].status = ActionStatus{SignedIn: true, Missing: []string{"moderator:manage:banned_users"}}
	tok := map[string]string{"X-Dock-Token": "tok-123"}
	code, out := r.do(http.MethodGet, "/api/act/state", tok, "")
	tw := out["twitch"].(map[string]any)
	if code != 200 || tw["enabled"] != false || tw["signedIn"] != true || !reflect.DeepEqual(tw["missing"], []any{"moderator:manage:banned_users"}) || len(tw["actions"].([]any)) != 11 {
		t.Fatalf("state: %d %v", code, out)
	}
	if yt := out["youtube"].(map[string]any); !reflect.DeepEqual(yt["actions"], []any{"delete", "timeout", "ban", "unban"}) || !reflect.DeepEqual(yt["missing"], []any{}) {
		t.Errorf("youtube: %v", yt)
	}
	code, out = r.post("/api/act/settings", map[string]any{"twitch": true}, nil)
	if code != 200 || out["twitch"].(map[string]any)["enabled"] != true || out["youtube"].(map[string]any)["enabled"] != false {
		t.Fatalf("settings: %d %v", code, out)
	}
	if !r.settings.ActionOn("twitch") {
		t.Error("not saved")
	}
	r.post("/api/act/settings", map[string]any{"twitch": false, "youtube": true}, nil)
	if r.settings.ActionOn("twitch") || !r.settings.ActionOn("youtube") {
		t.Errorf("both: %v", r.settings.on)
	}
	for _, body := range []any{map[string]any{}, map[string]any{"kick": true}, map[string]any{"twitch": "yes"}} {
		if code, out := r.post("/api/act/settings", body, nil); code != 400 {
			t.Errorf("%v: %d %v", body, code, out)
		}
	}
	// a build with no moderators lists no actions
	bare := startAPI(Options{Actions: r.settings})
	_, out = bare.do(http.MethodGet, "/api/act/state", tok, "")
	if !reflect.DeepEqual(out["youtube"], map[string]any{"enabled": true, "signedIn": false, "missing": []any{}, "actions": []any{}}) {
		t.Errorf("bare: %v", out)
	}
}

type statingSender struct {
	*fakeSender
	st ActionStatus
}

func (s statingSender) ActionStatus() ActionStatus { return s.st }

// Before a platform's actions are built, its sender can still say what the
// sign-in lacks, so /setup and the dock can ask for it now; the action list
// stays empty.
func TestActStateFromTheSender(t *testing.T) {
	missing := []string{"channel:manage:raids"}
	a := startAPI(Options{
		Actions: &fakeSettings{on: map[string]bool{"twitch": true}},
		Senders: map[string]Sender{"twitch": statingSender{newFakeSender(), ActionStatus{SignedIn: true, Missing: missing}}},
	})
	_, out := a.do(http.MethodGet, "/api/act/state", map[string]string{"X-Dock-Token": "tok-123"}, "")
	if !reflect.DeepEqual(out["twitch"], map[string]any{"enabled": true, "signedIn": true, "missing": []any{"channel:manage:raids"}, "actions": []any{}}) {
		t.Fatalf("state: %v", out)
	}
	a.srv.opts.Disabled = func() string { return "Another copy is sending." }
	_, out = a.do(http.MethodGet, "/api/act/state", map[string]string{"X-Dock-Token": "tok-123"}, "")
	if out["twitch"].(map[string]any)["signedIn"] != false {
		t.Fatalf("disabled: %v", out)
	}
}

// A platform that has some of its actions so far lists only those, in the
// dock's order.
func TestActStateListsOnlyBuiltActions(t *testing.T) {
	r := newActRig("twitch")
	r.mods["twitch"].status = ActionStatus{SignedIn: true, Actions: []string{"modes", "ban", "delete"}}
	_, out := r.do(http.MethodGet, "/api/act/state", map[string]string{"X-Dock-Token": "tok-123"}, "")
	if got := out["twitch"].(map[string]any)["actions"]; !reflect.DeepEqual(got, []any{"delete", "ban", "modes"}) {
		t.Fatalf("actions %v", got)
	}
}

// A raid counting down is in the state for the dock's Cancel button; with
// none, there's no raid key at all.
func TestActStateShowsAPendingRaid(t *testing.T) {
	r := newActRig("twitch")
	r.mods["twitch"].status = ActionStatus{SignedIn: true, Raid: &Raid{To: "friend", StartedAt: "2026-12-20T10:00:00Z", EndsAt: "2026-12-20T10:01:30Z"}}
	_, out := r.do(http.MethodGet, "/api/act/state", map[string]string{"X-Dock-Token": "tok-123"}, "")
	if got := out["twitch"].(map[string]any)["raid"]; !reflect.DeepEqual(got, map[string]any{"to": "friend", "startedAt": "2026-12-20T10:00:00Z", "endsAt": "2026-12-20T10:01:30Z"}) {
		t.Errorf("raid %v", got)
	}
	if _, ok := out["youtube"].(map[string]any)["raid"]; ok {
		t.Error("youtube has a raid key")
	}
}

// A Twitch source's chat settings, behind the gate and the opt-in; a source
// that isn't one of yours, or a platform's refusal, says so.
func TestReadModes(t *testing.T) {
	tok := map[string]string{"X-Dock-Token": "tok-123"}
	r := newActRig()
	if code, out := r.do(http.MethodGet, "/api/act/twitch/modes?source=tw1", tok, ""); code != 403 || out["code"] != "actions_off" {
		t.Errorf("off: %d %v", code, out)
	}
	if code, out := r.do(http.MethodGet, "/api/act/twitch/modes?source=tw1", map[string]string{}, ""); code != 403 || out["code"] != "no_token" {
		t.Errorf("no token: %d %v", code, out)
	}
	r = newActRig("twitch")
	code, out := r.do(http.MethodGet, "/api/act/twitch/modes?source=tw2", tok, "")
	want := map[string]any{"modes": map[string]any{"slow": float64(30), "followers": float64(-1), "subs": false, "emoteOnly": true, "unique": false}}
	if code != 200 || !reflect.DeepEqual(out, want) {
		t.Errorf("read: %d %v", code, out)
	}
	if got := r.mods["twitch"].read; len(got) != 1 || got[0] != (Subject{Source: "tw2", Channel: "partner"}) {
		t.Errorf("asked about %+v", got)
	}
	for _, src := range []string{"", "yt1", "nope"} {
		if code, out := r.do(http.MethodGet, "/api/act/twitch/modes?source="+src, tok, ""); code != 400 || out["code"] != "bad_request" {
			t.Errorf("source %q: %d %v", src, code, out)
		}
	}
	r.mods["twitch"].modes = func(Subject) (ChatModes, SendResult, error) {
		return ChatModes{}, SendResult{Code: "rate_limited", Reason: "Twitch rate limit hit — holding off.", RetryAfter: 9}, nil
	}
	code, out = r.do(http.MethodGet, "/api/act/twitch/modes?source=tw1", tok, "")
	if code != 200 || out["result"].(map[string]any)["code"] != "rate_limited" || out["modes"] != nil {
		t.Errorf("refused: %d %v", code, out)
	}
	r.mods["twitch"].modes = func(Subject) (ChatModes, SendResult, error) { panic("boom") }
	if code, out := r.do(http.MethodGet, "/api/act/twitch/modes?source=tw1", tok, ""); code != 200 || out["result"].(map[string]any)["code"] != "error" {
		t.Errorf("panic: %d %v", code, out)
	}
}

// A YouTube action knows the broadcast its source is on; the state says what
// actions cost.
func TestActYouTubeVideoAndQuota(t *testing.T) {
	r := newActRig("youtube", "twitch")
	r.srv.opts.SourceVideo = func(id string) (string, string) { return "video-of-" + id, "owner-of-" + id }
	r.mods["youtube"].status = ActionStatus{SignedIn: true, Quota: &ActionQuota{Costs: map[string]int{"ban": 200}, Daily: 10000, UsedToday: 40}}
	r.act("youtube", "ban", map[string]any{"message": "yt:v1"})
	if got := r.last("youtube").Subject; got.VideoID != "video-of-yt1" || got.OwnerID != "owner-of-yt1" {
		t.Errorf("by message: %+v", got)
	}
	r.act("youtube", "timeout", map[string]any{"source": "yt1", "user": "UCaaaaaaaaaaaaaaaaaaaaaa", "seconds": 300})
	if got := r.last("youtube").Subject; got.VideoID != "video-of-yt1" || got.OwnerID != "owner-of-yt1" {
		t.Errorf("by user: %+v", got)
	}
	r.act("twitch", "ban", map[string]any{"message": "tw:m1"})
	if got := r.last("twitch").Subject.VideoID; got != "" {
		t.Errorf("twitch: %q", got)
	}
	_, out := r.do(http.MethodGet, "/api/act/state", map[string]string{"X-Dock-Token": "tok-123"}, "")
	want := map[string]any{"costs": map[string]any{"ban": float64(200)}, "daily": float64(10000), "usedToday": float64(40), "exhausted": false}
	if got := out["youtube"].(map[string]any)["quota"]; !reflect.DeepEqual(got, want) {
		t.Errorf("quota %v", got)
	}
	if _, has := out["twitch"].(map[string]any)["quota"]; has {
		t.Error("twitch has a quota key")
	}
}
