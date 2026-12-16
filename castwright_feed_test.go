package main

// The engine's YouTube chat feed (castwright/castwright#529) from the
// outside: the real binary reads a fake YouTube until the fake engine's
// feed says it's reading, publishes the feed's lines instead and stops
// polling, then goes back to polling when the feed stops.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/castwright/duplexchat/internal/castwright/castwrighttest"
	"github.com/castwright/duplexchat/internal/golden"
)

func TestCastwrightYouTubeFeedFromTheBinary(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := os.ReadFile(golden.Path("youtube", "pages", "live-chat.html"))
	var polls atomic.Int64
	// One line on the chat page, sent at 20:00:00; after that, nothing new.
	const scraped = `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"N","timeoutMs":1000}}],` +
		`"actions":[{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":"ChwKGkNQX1NjcmFwZWQx","timestampUsec":"1796760000000000",` +
		`"message":{"runs":[{"text":"from the chat page"}]},"authorName":{"simpleText":"@scraped"},"authorExternalChannelId":"UCscraped"}}}}]}}}`
	yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			w.Write(watch)
		case r.URL.Path == "/live_chat":
			w.Write(chat)
		case r.URL.Path == "/oembed":
			io.WriteString(w, `{"author_name":"Example Channel"}`)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
			polls.Add(1)
			io.WriteString(w, scraped)
		default:
			http.NotFound(w, r)
		}
	}))
	defer yt.Close()

	engine := castwrighttest.New(pluginToken,
		[]string{"chat:publish", "chat:feed:youtube", "actions:provide", "sources:provide", "docks:provide"},
		[]string{"chat.youtube"})
	defer engine.Close()
	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t), "sources": youtubeSources()})
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(pluginToken), 0o600)
	a := startArgs(t, dir, nil, "DUPLEXCHAT_YOUTUBE_ORIGIN="+yt.URL,
		"CASTWRIGHT_API="+engine.URL, "CASTWRIGHT_PLUGIN_TOKEN_FILE="+tokenFile, "CASTWRIGHT_PLUGIN_API=1")
	conn, ok := engine.WaitConnected(10 * time.Second)
	if !ok {
		t.Fatalf("no hello:\n%s", a.out.String())
	}
	published := func() string {
		var c castwrighttest.Call
		for { // the chat page's seeded lines first
			var ok bool
			if c, ok = engine.NextCall("chat.publish", 10*time.Second); !ok {
				t.Fatalf("nothing published:\n%s", a.out.String())
			}
			if !strings.Contains(string(c.Params), "SEED_") {
				break
			}
		}
		var p struct {
			Data struct {
				ID    string `json:"id"`
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"data"`
		}
		json.Unmarshal(c.Params, &p)
		return p.Data.ID
	}
	if id := published(); id != "yt:ChwKGkNQX1NjcmFwZWQx" {
		t.Fatalf("first: %s", id)
	}
	line := func(id, at, text string) map[string]any {
		return map[string]any{"id": id, "at": at, "platform": "youtube", "video": "AAAAAAAAAAA",
			"user":  map[string]any{"id": "UCfeed", "display": "Feed", "roles": []string{"member"}},
			"parts": []any{map[string]any{"type": "text", "text": text}}, "kind": "chat", "type": "textMessageEvent"}
	}
	// The engine's first open: YouTube's backlog (the scraped line again,
	// under the Data API's id) and one line the chat page hasn't given yet.
	conn.Event("chat.youtube.message", line("LCC.backlog", "2026-12-08T20:00:00Z", "from the chat page"))
	conn.Event("chat.youtube.message", line("LCC.new", "2026-12-08T20:00:02Z", "only in the feed"))
	conn.Event("chat.youtube.feed", map[string]any{"state": "reading", "video": "AAAAAAAAAAA", "expect_s": 80})
	if id := published(); id != "yt:LCC.new" {
		t.Fatalf("after the hand-over: %s (the backlog line is the scraped one again)", id)
	}
	// The chat page isn't asked while the feed has the chat.
	time.Sleep(1500 * time.Millisecond)
	before := polls.Load()
	conn.Event("chat.youtube.message", line("LCC.live", "2026-12-08T20:00:05Z", "pushed"))
	if id := published(); id != "yt:LCC.live" {
		t.Fatalf("live: %s", id)
	}
	time.Sleep(2500 * time.Millisecond)
	if n := polls.Load(); n != before {
		t.Errorf("the chat page was polled %d times while the feed had the chat", n-before)
	}
	// Off air: the chat page again.
	conn.Event("chat.youtube.feed", map[string]any{"state": "stopped", "video": "AAAAAAAAAAA", "expect_s": 0})
	deadline := time.Now().Add(10 * time.Second)
	for polls.Load() == before {
		if time.Now().After(deadline) {
			t.Fatalf("the chat page wasn't polled again:\n%s", a.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	out := a.out.String()
	for _, want := range []string{"taking it from Castwright's feed", "reading the chat page again"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, pluginToken) {
		t.Error("the token was printed")
	}
}

// castwright#555, as it happened on 2026-12-16: duplexchat's list reads one
// channel's broadcast (AAAAAAAAAAA), the engine goes live on another
// channel's Unlisted broadcast that no source reads. Its chat used to be
// dropped; now it's published, and the configured source's chat page waits
// while the engine is live on YouTube.
func TestCastwrightFeedFollowsTheEnginesUnlistedBroadcastFromTheBinary(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := os.ReadFile(golden.Path("youtube", "pages", "live-chat.html"))
	var polls atomic.Int64
	const quiet = `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"N","timeoutMs":1000}}],"actions":[]}}}`
	yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			w.Write(watch)
		case r.URL.Path == "/live_chat":
			w.Write(chat)
		case r.URL.Path == "/oembed":
			io.WriteString(w, `{"author_name":"Example Channel"}`)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
			polls.Add(1)
			io.WriteString(w, quiet)
		default:
			http.NotFound(w, r)
		}
	}))
	defer yt.Close()

	engine := castwrighttest.New(pluginToken,
		[]string{"chat:publish", "chat:feed:youtube", "actions:provide", "sources:provide", "docks:provide"},
		[]string{"chat.youtube"})
	defer engine.Close()
	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t), "sources": youtubeSources()})
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(pluginToken), 0o600)
	a := startArgs(t, dir, nil, "DUPLEXCHAT_YOUTUBE_ORIGIN="+yt.URL,
		"CASTWRIGHT_API="+engine.URL, "CASTWRIGHT_PLUGIN_TOKEN_FILE="+tokenFile, "CASTWRIGHT_PLUGIN_API=1")
	conn, ok := engine.WaitConnected(10 * time.Second)
	if !ok {
		t.Fatalf("no hello:\n%s", a.out.String())
	}
	// The configured source is reading its own broadcast.
	deadline := time.Now().Add(10 * time.Second)
	for polls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("the configured source never polled:\n%s", a.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	const unlisted = "G5unlisted1"
	conn.Event("chat.youtube.feed", map[string]any{"state": "reading", "video": unlisted, "expect_s": 80,
		"channel": map[string]any{"id": "UC-cupp", "title": "IamMrCupp"}})
	conn.Event("chat.youtube.message", map[string]any{"id": "LCC.u1", "at": "2026-12-16T08:10:00Z",
		"platform": "youtube", "video": unlisted,
		"user":  map[string]any{"id": "UCaaron", "display": "Aaron", "roles": []string{"broadcaster"}},
		"parts": []any{map[string]any{"type": "text", "text": "can you see this"}}, "kind": "chat", "type": "textMessageEvent"})
	for {
		c, ok := engine.NextCall("chat.publish", 10*time.Second)
		if !ok {
			t.Fatalf("the engine's broadcast's chat was never published:\n%s", a.out.String())
		}
		if strings.Contains(string(c.Params), "SEED_") {
			continue
		}
		var p struct {
			Data struct {
				ID       string `json:"id"`
				Platform string `json:"platform"`
			} `json:"data"`
		}
		json.Unmarshal(c.Params, &p)
		if p.Data.ID != "yt:LCC.u1" || p.Data.Platform != "youtube" {
			t.Fatalf("published %s", c.Params)
		}
		break
	}
	// The configured source's chat page waits while the engine is live.
	time.Sleep(1500 * time.Millisecond)
	before := polls.Load()
	time.Sleep(2500 * time.Millisecond)
	if n := polls.Load(); n != before {
		t.Errorf("the other channel's chat page was polled %d times while the engine was live", n-before)
	}
	if out := a.out.String(); !strings.Contains(out, "("+unlisted+" on IamMrCupp)") {
		t.Errorf("no hand-over line naming the engine's broadcast in:\n%s", out)
	}
}
