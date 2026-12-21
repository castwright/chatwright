package main

// Castwright events (#112) from the outside: the real binary reads a fake
// YouTube and publishes its Super Chat and viewer count to a fake engine
// that made Chatwright YouTube's events and viewers provider. No page is
// open: the engine is reason enough to count viewers.

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/castwright/castwrighttest"
	"github.com/castwright/chatwright/internal/golden"
)

// superChatPoll is a live chat poll with one Super Chat in it.
const superChatPoll = `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"N","timeoutMs":1000}}],` +
	`"actions":[{"addChatItemAction":{"item":{"liveChatPaidMessageRenderer":{"id":"ChwKGkNQX0Zha2VTdXBlckNoYXQx","timestampUsec":"1796760000000000",` +
	`"message":{"runs":[{"text":"for the flux budget"}]},"purchaseAmountText":{"simpleText":"$5.00"},` +
	`"authorName":{"simpleText":"@fluxpen"},"authorExternalChannelId":"UCx9b0zW2c4n6m8p0r2t4v6x"}}}}]}}}`

// fakeYouTube serves a live watch page, its chat, a Super Chat in every
// poll and a viewer count.
func fakeYouTube(t *testing.T) string {
	t.Helper()
	watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
	if err != nil {
		t.Fatal(err)
	}
	chat, _ := os.ReadFile(golden.Path("youtube", "pages", "live-chat.html"))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/watch":
			w.Write(watch)
		case r.URL.Path == "/live_chat":
			w.Write(chat)
		case r.URL.Path == "/oembed":
			io.WriteString(w, `{"author_name":"Example Channel"}`)
		case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
			io.WriteString(w, superChatPoll)
		case r.URL.Path == "/youtubei/v1/updated_metadata":
			io.WriteString(w, `{"actions":[{"updateViewershipAction":{"viewCount":{"videoViewCountRenderer":{"isLive":true,"originalViewCount":"321"}}}}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func youtubeSources() []any {
	return []any{map[string]any{"id": "y1", "url": "https://www.youtube.com/watch?v=AAAAAAAAAAA"}}
}

func TestCastwrightEventsFromTheBinary(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	engine := castwrighttest.New(pluginToken,
		[]string{"chat:publish", "events:publish:youtube", "data:write:own", "actions:provide", "sources:provide", "docks:provide"},
		[]string{"chat.youtube", "events.youtube", "viewers.youtube"})
	defer engine.Close()
	dir := t.TempDir()
	writeConfig(t, dir, map[string]any{"port": freePort(t), "sources": youtubeSources()})
	tokenFile := filepath.Join(t.TempDir(), "token")
	os.WriteFile(tokenFile, []byte(pluginToken), 0o600)
	a := startArgs(t, dir, nil, "CHATWRIGHT_YOUTUBE_ORIGIN="+fakeYouTube(t),
		"CASTWRIGHT_API="+engine.URL, "CASTWRIGHT_PLUGIN_TOKEN_FILE="+tokenFile, "CASTWRIGHT_PLUGIN_API=1")
	if _, ok := engine.WaitConnected(10 * time.Second); !ok {
		t.Fatalf("no hello:\n%s", a.out.String())
	}
	ev, ok := engine.NextCall("stream-events.publish", 15*time.Second)
	if !ok {
		t.Fatalf("no stream event:\n%s", a.out.String())
	}
	want := `{"platform_id":"ChwKGkNQX0Zha2VTdXBlckNoYXQx","at":"2026-12-08T20:00:00Z","platform":"youtube","kind":"super_chat",` +
		`"user":{"id":"UCx9b0zW2c4n6m8p0r2t4v6x","display":"@fluxpen"},"amount":{"micros":5000000,"currency":"USD"},"message":"for the flux budget","usd_cents":500}`
	if string(ev.Params) != want {
		t.Errorf("stream-events.publish:\n got %s\nwant %s", ev.Params, want)
	}
	counted := func() (seen []string, ok bool) {
		for _, c := range engine.Calls() {
			if c.Method == "data.set" {
				seen = append(seen, string(c.Params))
				ok = ok || string(c.Params) == `{"key":"viewers.youtube","value":321}`
			}
		}
		return seen, ok
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		seen, ok := counted()
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no viewer count with no page open; data.set: %q\n%s", seen, a.out.String())
		}
		time.Sleep(50 * time.Millisecond)
	}
	if strings.Contains(a.out.String(), pluginToken) {
		t.Error("the token was printed")
	}
}

// Castwright's own conformance fake, with Chatwright as YouTube's events
// and viewers provider: what it publishes must pass the engine's schemas.
func TestCastwrightEventsConformance(t *testing.T) {
	fake := os.Getenv("CASTWRIGHT_PLUGIN_FAKE")
	if fake == "" {
		t.Skip("CASTWRIGHT_PLUGIN_FAKE isn't set")
	}
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	plugin := filepath.Join(t.TempDir(), "chatwright")
	if err := os.CopyFS(plugin, os.DirFS("castwright")); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(plugin, filepath.Base(binary))
	if b, err := os.ReadFile(binary); err != nil || os.WriteFile(exe, b, 0o755) != nil {
		t.Fatal("copying the binary:", err)
	}
	writeConfig(t, plugin, map[string]any{"port": freePort(t), "sources": youtubeSources()})
	cmd := exec.Command(fake, plugin, "--observe", "8",
		"--providing", "chat.youtube,events.youtube,viewers.youtube",
		"--expect", "stream-events.publish=1", "--expect", "data.set=1")
	cmd.Env = append(append(os.Environ(), offline...), "CHATWRIGHT_DIR="+plugin, "CHATWRIGHT_YOUTUBE_ORIGIN="+fakeYouTube(t))
	out := &syncBuf{}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	t.Logf("castwright-plugin-fake:\n%s", out.String())
	if err != nil {
		t.Fatalf("conformance failed: %v", err)
	}
}
