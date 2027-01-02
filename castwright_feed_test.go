package main

// The engine's YouTube chat feed (castwright/castwright#529) from the
// outside: the real binary reads a fake YouTube until the fake engine's
// feed says it's reading, publishes the feed's lines instead of the chat
// page's, then goes back to the chat page's when the feed stops.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/castwright/castwrighttest"
	"github.com/castwright/chatwright/internal/golden"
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
	var later atomic.Bool
	// One line on the chat page, sent at 20:00:00, and later one more.
	const scraped = `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"N","timeoutMs":1000}}],` +
		`"actions":[{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":"ChwKGkNQX1NjcmFwZWQx","timestampUsec":"1796760000000000",` +
		`"message":{"runs":[{"text":"from the chat page"}]},"authorName":{"simpleText":"@scraped"},"authorExternalChannelId":"UCscraped"}}}}]}}}`
	// Sent at 20:00:08, after the feed's last line.
	scrapedLater := strings.NewReplacer("ChwKGkNQX1NjcmFwZWQx", "ChwKGkNQX1NjcmFwZWQy", "1796760000000000", "1796760008000000").Replace(scraped)
	yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			w.Write(watch)
		case r.URL.Path == "/live_chat":
			w.Write(chat)
		case r.URL.Path == "/oembed":
			io.WriteString(w, `{"author_name":"Example Channel"}`)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
			if later.Load() {
				io.WriteString(w, scrapedLater)
				return
			}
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
	a := startArgs(t, dir, nil, "CHATWRIGHT_YOUTUBE_ORIGIN="+yt.URL,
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
	// The chat page's lines aren't shown while the feed has the chat. (It's
	// still read, for removals only: TestAMessageRemovedOnYouTube….)
	conn.Event("chat.youtube.message", line("LCC.live", "2026-12-08T20:00:05Z", "pushed"))
	if id := published(); id != "yt:LCC.live" {
		t.Fatalf("live: %s", id)
	}
	later.Store(true)
	if c, ok := engine.NextCall("chat.publish", 4*time.Second); ok {
		t.Errorf("a line from the chat page was shown while the feed had the chat: %s", c.Params)
	}
	// Off air: the chat page again.
	conn.Event("chat.youtube.feed", map[string]any{"state": "stopped", "video": "AAAAAAAAAAA", "expect_s": 0})
	if id := published(); id != "yt:ChwKGkNQX1NjcmFwZWQy" {
		t.Fatalf("after the feed stopped: %s", id)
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

// castwright#555, as it happened on 2026-12-16: Chatwright's list reads one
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
	var polls atomic.Int64 // of the configured source's chat page
	const quiet = `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"CHAT_%s","timeoutMs":1000}}],"actions":[]}}}`
	yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			io.WriteString(w, watchPageFor(string(watch), r.URL.Query().Get("v")))
		case r.URL.Path == "/oembed":
			io.WriteString(w, `{"author_name":"Example Channel"}`)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
			on := polledVideo(r)
			if on == "AAAAAAAAAAA" {
				polls.Add(1)
			}
			fmt.Fprintf(w, quiet, on)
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
	a := startArgs(t, dir, nil, "CHATWRIGHT_YOUTUBE_ORIGIN="+yt.URL,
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

// #255 on the real binary: the engine goes live on an Unlisted broadcast the
// configured channel's page doesn't show. The overlay's viewer bar counts the
// engine's broadcast, with the interface key from that broadcast's watch page,
// as soon as the engine says it's live.
func TestViewerBarCountsTheEnginesUnlistedBroadcast(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
	if err != nil {
		t.Fatal(err)
	}
	const unlisted = "G5unlisted1"
	const meta = `{"responseContext":{},"actions":[{"updateViewershipAction":{"viewCount":{"videoViewCountRenderer":` +
		`{"isLive":true,"viewCount":{"simpleText":"17 watching now"},"originalViewCount":"17"}}}}]}`
	var asked atomic.Value
	asked.Store("")
	yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch" && r.URL.Query().Get("v") == unlisted:
			w.Write(watch)
		case r.URL.Path == "/youtubei/v1/updated_metadata":
			b, _ := io.ReadAll(r.Body)
			asked.Store(r.URL.Query().Get("key") + " " + string(b))
			if r.URL.Query().Get("key") != "AIzaFAKEKEYfakekeyfakekeyfakekey00000" || !strings.Contains(string(b), unlisted) {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, meta)
		default: // the channel's page shows no live broadcast
			http.NotFound(w, r)
		}
	}))
	defer yt.Close()

	engine := castwrighttest.New(pluginToken,
		[]string{"chat:publish", "chat:feed:youtube", "actions:provide", "sources:provide", "docks:provide"},
		[]string{"chat.youtube"})
	defer engine.Close()
	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t),
		"sources": []any{map[string]any{"id": "y1", "url": "https://www.youtube.com/@yolo.repair"}}})
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(pluginToken), 0o600)
	a := startArgs(t, dir, nil, "CHATWRIGHT_YOUTUBE_ORIGIN="+yt.URL,
		"CASTWRIGHT_API="+engine.URL, "CASTWRIGHT_PLUGIN_TOKEN_FILE="+tokenFile, "CASTWRIGHT_PLUGIN_API=1")
	conn, ok := engine.WaitConnected(10 * time.Second)
	if !ok {
		t.Fatalf("no hello:\n%s", a.out.String())
	}
	events := viewerEvents(t, a.port)
	if e := events.next(t); !strings.Contains(e, `"youtube":{"state":"offline"`) {
		t.Fatalf("before the engine: %s", e)
	}
	conn.Event("chat.youtube.feed", map[string]any{"state": "reading", "video": unlisted, "expect_s": 80,
		"channel": map[string]any{"id": "UC-cupp", "title": "IamMrCupp"}})
	want := `"youtube":{"state":"live","count":17,"note":""}`
	deadline := time.Now().Add(10 * time.Second) // well inside the 30 s poll: the change asked
	for {
		if time.Now().After(deadline) {
			t.Fatalf("the bar never counted the engine's broadcast; last asked %q\n%s", asked.Load(), a.out.String())
		}
		if e := events.next(t); strings.Contains(e, want) {
			break
		}
	}
}

type eventLines chan string

// viewerEvents connects a page and hands over each viewers event's data.
func viewerEvents(t *testing.T, port int) eventLines {
	t.Helper()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/events", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	out := make(eventLines, 16)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if line := sc.Text(); strings.HasPrefix(line, `data: {"type":"viewers"`) {
				out <- line[6:]
			}
		}
	}()
	return out
}

func (e eventLines) next(t *testing.T) string {
	t.Helper()
	select {
	case l, ok := <-e:
		if !ok {
			t.Fatal("event stream ended")
		}
		return l
	case <-time.After(15 * time.Second):
		t.Fatal("no viewers event in 15 s")
	}
	return ""
}
