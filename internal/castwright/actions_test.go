package castwright

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/hub"
	"github.com/castwright/chatwright/internal/server"
	"github.com/castwright/chatwright/internal/targets"
)

// fakeControls records what the actions asked for.
type fakeControls struct {
	mu       sync.Mutex
	replies  []server.Reply
	outcomes map[string]server.Outcome
	refuse   *server.ReplyRefused
	cleared  []string
	picks    []string
	panicky  bool
}

func (f *fakeControls) Reply(_ context.Context, r server.Reply) ([]string, []server.Outcome, *server.ReplyRefused) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.panicky {
		panic("boom")
	}
	f.replies = append(f.replies, r)
	if f.refuse != nil {
		return nil, nil, f.refuse
	}
	wanted := []string{r.Target}
	if r.Target == "both" {
		wanted = []string{"twitch", "youtube"}
	}
	var out []server.Outcome
	for _, p := range wanted {
		o, ok := f.outcomes[p]
		if !ok {
			o = server.Outcome{OK: true, ID: p + "-1"}
		}
		out = append(out, o)
	}
	return wanted, out, nil
}

func (f *fakeControls) Platforms() server.Platforms {
	as, tgt, key := "iammrcupp", "#iammrcupp", "0a1b:iammrcupp"
	return server.Platforms{
		Twitch: server.PlatformStatus{Available: true, SignedIn: true, As: &as, Connected: true, Target: &tgt, TargetKey: &key,
			Choices: []targets.Choice{{ID: "0a1b", Label: "#iammrcupp"}}, MaxLength: 500},
		YouTube: server.PlatformStatus{Available: true, Detail: "Not signed in to YouTube — open /setup.", Choices: []targets.Choice{}, MaxLength: 200},
	}
}

func (f *fakeControls) PickTarget(platform, source string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.picks = append(f.picks, platform+"/"+source)
	return source == "0a1b"
}

func (f *fakeControls) Clear(platform string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleared = append(f.cleared, platform)
}

func run(t *testing.T, c Controls, action, params string) string {
	t.Helper()
	res, err := runAction(context.Background(), c, action, json.RawMessage(params))
	var b []byte
	if err != nil {
		b, _ = json.Marshal(map[string]any{"error": err})
	} else {
		b, _ = json.Marshal(map[string]any{"result": res})
	}
	return string(b)
}

func TestChatSend(t *testing.T) {
	f := &fakeControls{}
	if got := run(t, f, "chat.send", `{"platform":"both","text":"hi"}`); got != `{"result":{"results":{"twitch":{"ok":true,"id":"twitch-1"},"youtube":{"ok":true,"id":"youtube-1"}},"sent":2}}` {
		t.Errorf("both: %s", got)
	}
	if r := f.replies[0]; r.CheckTarget || r.Target != "both" || r.Text != "hi" {
		t.Errorf("no target given, so no check: %+v", r)
	}
	run(t, f, "chat.send", `{"platform":"twitch","text":"hi","target":{"twitch":"0a1b:iammrcupp"}}`)
	if r := f.replies[1]; !r.CheckTarget || r.Expect["twitch"] == nil || *r.Expect["twitch"] != "0a1b:iammrcupp" {
		t.Errorf("target given: %+v", r)
	}
}

// A refused send is an error with the dock's reason, and the outcome of each
// platform in data. One of two landing is a result.
func TestChatSendRefused(t *testing.T) {
	f := &fakeControls{outcomes: map[string]server.Outcome{
		"youtube": {Code: "not_signed_in", Reason: "Not signed in to YouTube — open /setup."},
	}}
	if got := run(t, f, "chat.send", `{"platform":"youtube","text":"hi"}`); got != `{"error":{"code":409,"message":"Not signed in to YouTube — open /setup.","data":{"results":{"youtube":{"ok":false,"code":"not_signed_in","reason":"Not signed in to YouTube — open /setup."}}}}}` {
		t.Errorf("refused: %s", got)
	}
	if got := run(t, f, "chat.send", `{"platform":"both","text":"hi"}`); !strings.HasPrefix(got, `{"result":{"results":`) || !strings.Contains(got, `"sent":1`) {
		t.Errorf("half sent: %s", got)
	}
	f.outcomes["twitch"] = server.Outcome{Code: "rate_limited", Reason: "Slow down.", RetryAfter: 3}
	if got := run(t, f, "chat.send", `{"platform":"both","text":"hi"}`); !strings.HasPrefix(got, `{"error":{"code":429,"message":"Twitch: Slow down. YouTube: Not signed in`) {
		t.Errorf("neither: %s", got)
	}
	f.refuse = &server.ReplyRefused{Message: "Too long for YouTube — 200 characters at most, this is 300. Nothing was sent.", Code: "too_long", Platform: "youtube", Limit: 200, Length: 300}
	if got := run(t, f, "chat.send", `{"platform":"both","text":"hi"}`); got != `{"error":{"code":400,"message":"Too long for YouTube — 200 characters at most, this is 300. Nothing was sent.","data":{"code":"too_long","length":300,"limit":200,"platform":"youtube"}}}` {
		t.Errorf("too long: %s", got)
	}
	for _, bad := range []string{`{}`, `{"platform":"twitch"}`, `[]`} {
		if got := run(t, f, "chat.send", bad); !strings.HasPrefix(got, `{"error":{"code":400`) {
			t.Errorf("%s: %s", bad, got)
		}
	}
}

func TestSendStatus(t *testing.T) {
	for code, want := range map[string]int{"sending_disabled": 409, "not_signed_in": 409, "no_target": 409, "target_changed": 409, "unavailable": 503, "rate_limited": 429, "error": 502, "liveChatDisabled": 502, "quota_exhausted": 502} {
		if got := sendStatus(server.Outcome{Code: code}); got != want {
			t.Errorf("%s: %d, want %d", code, got, want)
		}
	}
}

func TestChatClearAndTargets(t *testing.T) {
	f := &fakeControls{}
	if got := run(t, f, "chat.clear", `{}`); got != `{"result":{"cleared":"both"}}` {
		t.Errorf("clear: %s", got)
	}
	if got := run(t, f, "chat.clear", `null`); got != `{"result":{"cleared":"both"}}` {
		t.Errorf("clear null: %s", got)
	}
	if got := run(t, f, "chat.clear", `{"platform":"youtube"}`); got != `{"result":{"cleared":"youtube"}}` {
		t.Errorf("clear youtube: %s", got)
	}
	if strings.Join(f.cleared, ",") != ",,youtube" {
		t.Errorf("cleared %q", f.cleared)
	}
	if got := run(t, f, "chat.clear", `{"platform":"kick"}`); !strings.HasPrefix(got, `{"error":{"code":400`) {
		t.Errorf("clear kick: %s", got)
	}

	want := `{"result":{"twitch":{"signed_in":true,"as":"iammrcupp","target":"#iammrcupp","key":"0a1b:iammrcupp","choices":[{"source":"0a1b","label":"#iammrcupp"}],"max_length":500},` +
		`"youtube":{"signed_in":false,"as":null,"target":null,"key":null,"choices":[],"max_length":200,"note":"Not signed in to YouTube — open /setup."}}}`
	if got := run(t, f, "chat.target.get", `{}`); got != want {
		t.Errorf("get:\n%s\nwant\n%s", got, want)
	}
	if got := run(t, f, "chat.target.set", `{"platform":"twitch","source":"0a1b"}`); got != want {
		t.Errorf("set: %s", got)
	}
	if got := run(t, f, "chat.target.set", `{"platform":"twitch","source":"nope"}`); got != `{"error":{"code":400,"message":"No such source for that platform."}}` {
		t.Errorf("set nope: %s", got)
	}
	if got := run(t, f, "chat.target.set", `{"platform":"twitch"}`); !strings.HasPrefix(got, `{"error":{"code":400`) {
		t.Errorf("set without a source: %s", got)
	}
	if got := run(t, f, "chat.nope", `{}`); got != `{"error":{"code":404,"message":"Chatwright offers no action called chat.nope"}}` {
		t.Errorf("unknown: %s", got)
	}
}

// Round trips over the socket: the hello offers the actions, each call is
// answered with its call_id, a refused send is an error, and a panic is a
// 500 rather than the end of Chatwright.
func TestActionsOverTheSocket(t *testing.T) {
	f := &fakeControls{outcomes: map[string]server.Outcome{"youtube": {Code: "not_signed_in", Reason: "Not signed in to YouTube — open /setup."}}}
	r := newRig(t, Attached, allChat, func(o *Options) { o.Controls = f })
	c := r.connected()
	var hello map[string]any
	json.Unmarshal(r.engine.Calls()[0].Params, &hello)
	if got, _ := json.Marshal(hello["provides"]); string(got) != `{"actions":["chat.send","chat.clear","chat.target.get","chat.target.set"],"docks":["dock"],"sources":["overlay"]}` {
		t.Errorf("provides = %s", got)
	}

	call := func(id, action, params string) string {
		t.Helper()
		var p any
		json.Unmarshal([]byte(params), &p)
		c.Event("plugin.action", map[string]any{"call_id": id, "action": action, "params": p, "timeout_ms": 5000})
		for {
			res, ok := r.engine.NextCall("plugin.action.result", 3*time.Second)
			if !ok {
				t.Fatalf("no answer to %s", id)
			}
			if strings.Contains(string(res.Params), `"call_id":"`+id+`"`) {
				return string(res.Params)
			}
		}
	}
	if got := call("c-1", "chat.send", `{"platform":"twitch","text":"BRB"}`); got != `{"call_id":"c-1","result":{"results":{"twitch":{"ok":true,"id":"twitch-1"}},"sent":1}}` {
		t.Errorf("send: %s", got)
	}
	if got := call("c-2", "chat.send", `{"platform":"youtube","text":"BRB"}`); !strings.HasPrefix(got, `{"call_id":"c-2","error":{"code":409,"message":"Not signed in to YouTube`) {
		t.Errorf("refused send: %s", got)
	}
	if got := call("c-3", "chat.clear", `{}`); got != `{"call_id":"c-3","result":{"cleared":"both"}}` {
		t.Errorf("clear: %s", got)
	}
	f.mu.Lock()
	f.panicky = true
	f.mu.Unlock()
	if got := call("c-4", "chat.send", `{"platform":"twitch","text":"x"}`); got != `{"call_id":"c-4","error":{"code":500,"message":"Chatwright failed to run chat.send"}}` {
		t.Errorf("panic: %s", got)
	}
	r.expectPublish(func(i int) hub.Msg { return twitchMsg(fmt.Sprintf("tw-%d", i)) }) // still connected
}

// Without actions:provide in the grant, an action is refused, not run.
func TestActionsNeedTheGrant(t *testing.T) {
	f := &fakeControls{}
	r := newRig(t, Attached, allChat, func(o *Options) { o.Controls = f })
	c := r.connected()
	waitFor(t, "the grant", func() bool { return r.ad.may("actions:provide", "") })
	r.ad.mu.Lock()
	delete(r.ad.granted, "actions:provide")
	r.ad.mu.Unlock()
	c.Event("plugin.action", map[string]any{"call_id": "c-1", "action": "chat.clear", "params": map[string]any{}, "timeout_ms": 5000})
	res, ok := r.engine.NextCall("plugin.action.result", 3*time.Second)
	if !ok || !strings.Contains(string(res.Params), `"code":403`) {
		t.Fatalf("got %s", res.Params)
	}
	if len(f.cleared) != 0 {
		t.Error("the action ran")
	}
}
