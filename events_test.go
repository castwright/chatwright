package main

// Twitch events on the real binary (#110): signed in with the event scopes,
// events on in config.json and the user's own channel a source, the copy
// that owns sending subscribes on EventSub and a follow rides the event
// stream as that source's line. A second copy on the same folder opens
// nothing and says why.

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
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/twitchsend"
	"github.com/castwright/chatwright/internal/ws/wstest"
)

func TestTwitchEventsFromTheBinary(t *testing.T) {
	var mu sync.Mutex
	var subs []string
	helix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		subs = append(subs, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization")+" "+r.Header.Get("Client-Id")+" "+string(b))
		mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		io.WriteString(w, `{"data":[]}`)
	}))
	defer helix.Close()

	conns := make(chan *wstest.Conn, 4)
	hold := make(chan struct{})
	eventsub := wstest.NewServer(func(c *wstest.Conn) { conns <- c; <-hold })
	defer eventsub.Close()
	defer close(hold)

	dir := t.TempDir()
	cfg := fmt.Sprintf(`{"port": %d, "sources": [{"id": "s1", "url": "https://www.twitch.tv/examplechannel"}], "twitchClientId": "fakeclientid0123456789abcdefgh", "twitchEvents": ["follow"]}`, freePort(t))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	far := time.Now().Add(4 * time.Hour).UnixMilli()
	sec := fmt.Sprintf(`{"twitch": {"accessToken": "FAKE_ACCESS_1", "refreshToken": "FAKE_REFRESH_1", "expiresAt": %d, "scopes": ["user:write:chat", "moderator:read:followers", "channel:read:redemptions", "channel:read:hype_train"], "userId": "1001", "login": "examplechannel", "displayName": "ExampleChannel"}}`, far)
	if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(sec), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"CHATWRIGHT_DIR=" + dir, "CHATWRIGHT_TWITCH_HTTP=" + helix.URL, "CHATWRIGHT_TWITCH_EVENTSUB=" + eventsub.URL}
	a := startIn(t, dir, env...)

	var conn *wstest.Conn
	select {
	case conn = <-conns:
	case <-time.After(10 * time.Second):
		t.Fatalf("no EventSub connection:\n%s", a.out.String())
	}
	conn.WriteText(`{"metadata":{"message_id":"w1","message_type":"session_welcome","message_timestamp":"2026-12-06T20:00:00Z"},"payload":{"session":{"id":"sess1","keepalive_timeout_seconds":30}}}`)
	waitFor(t, "live", func() bool {
		_, _, body := a.get(t, "/api/twitch-events", "")
		return body == `{"on":true,"kinds":["follow"],"state":"live","detail":""}`
	})
	mu.Lock()
	want := `POST /helix/eventsub/subscriptions Bearer FAKE_ACCESS_1 fakeclientid0123456789abcdefgh {"condition":{"broadcaster_user_id":"1001","moderator_user_id":"1001"},"transport":{"method":"websocket","session_id":"sess1"},"type":"channel.follow","version":"2"}`
	if len(subs) != 1 || subs[0] != want {
		t.Errorf("subscriptions %q", subs)
	}
	mu.Unlock()

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/events", a.port))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	typed, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/events?events=1", a.port)) // #237
	if err != nil {
		t.Fatal(err)
	}
	defer typed.Body.Close()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	conn.WriteText(`{"metadata":{"message_id":"f1","message_type":"notification","message_timestamp":"` + now + `","subscription_type":"channel.follow"},"payload":{"subscription":{"type":"channel.follow"},"event":{"user_id":"42","user_login":"newfan","user_name":"NewFan","followed_at":"` + now + `"}}}`)
	line := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if strings.Contains(sc.Text(), `"tw:es:f1"`) {
				line <- strings.TrimPrefix(sc.Text(), "data: ")
				return
			}
		}
	}()
	var msg map[string]any
	select {
	case l := <-line:
		if err := json.Unmarshal([]byte(l), &msg); err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no follow line on /events")
	}
	ev, _ := msg["event"].(map[string]any)
	srcs, _ := a.state(t)["sources"].([]any)
	src, _ := srcs[0].(map[string]any)
	if msg["system"] != "NewFan followed!" || msg["source"] != src["id"] || msg["channel"] != "examplechannel" || ev["kind"] != "follow" || ev["platform_id"] != "f1" {
		t.Errorf("line %v", msg)
	}

	// a client that asked gets the event as a frame of its own (#237)
	note := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(typed.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			if strings.HasPrefix(sc.Text(), `data: {"type":"event"`) {
				note <- strings.TrimPrefix(sc.Text(), "data: ")
				return
			}
		}
	}()
	select {
	case l := <-note:
		var n struct {
			Source, Platform, Line string
			Event                  struct{ Kind, Platform_ID string }
		}
		if err := json.Unmarshal([]byte(l), &n); err != nil {
			t.Fatal(err)
		}
		if n.Source != src["id"] || n.Platform != "twitch" || n.Line != "tw:es:f1" || n.Event.Kind != "follow" || n.Event.Platform_ID != "f1" {
			t.Errorf("event frame %s", l)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no event frame on /events?events=1")
	}

	// a second copy doesn't own the sign-in: no connection, and it says why
	b := startIn(t, dir, env...)
	_, _, body := b.get(t, "/api/twitch-events", "")
	if body != `{"on":true,"kinds":["follow"],"state":"offline","detail":"Twitch events come from the copy of the server that owns sending."}` {
		t.Errorf("second copy: %s", body)
	}
	select {
	case <-conns:
		t.Error("the second copy opened EventSub")
	case <-time.After(300 * time.Millisecond):
	}
}

func waitFor(t *testing.T, what string, f func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if f() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

// The panel's events card has a box for every kind the sign-in knows a
// permission for, and /setup's wording names every such permission.
func TestEventKindsOnThePanelAndSetup(t *testing.T) {
	panel, err := os.ReadFile("public/panel.html")
	if err != nil {
		t.Fatal(err)
	}
	setupLogic, err := os.ReadFile("public/setup-logic.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range twitchsend.EventKindScopes {
		if !strings.Contains(string(panel), "['"+e.Kind+"', ") {
			t.Errorf("the panel has no box for %s", e.Kind)
		}
		if !strings.Contains(string(setupLogic), "'"+e.Scope+"': ") {
			t.Errorf("/setup doesn't say what %s is for", e.Scope)
		}
	}
}
