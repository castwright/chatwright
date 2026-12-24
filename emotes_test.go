package main

// GET /api/emotes on the real binary (#241): without a sign-in each Twitch
// source is there by login; signed in, its id and own emotes come from a
// fake Twitch, and polling the route asks Twitch once.

import (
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

	"github.com/castwright/chatwright/internal/channelemotes"
	"github.com/castwright/chatwright/internal/golden"
)

func TestEmotesWithoutSignInFromTheBinary(t *testing.T) {
	a := start(t, map[string]any{"port": freePort(t), "sources": []any{
		map[string]any{"id": "s1", "url": "https://www.twitch.tv/ExampleChannel"},
		map[string]any{"id": "y1", "url": "https://www.youtube.com/watch?v=AAAAAAAAAAA"},
	}})
	code, _, body := a.get(t, "/api/emotes", "")
	want := `{"channels":[{"login":"examplechannel","emotes":null}],"note":"` + channelemotes.NoteSignIn + `"}`
	if code != 200 || body != want {
		t.Errorf("%d %s\nwant %s", code, body, want)
	}
}

func TestEmotesSignedInFromTheBinary(t *testing.T) {
	fixture := golden.Read(t, "twitch", "channel-emotes.json")
	var mu sync.Mutex
	var asked []string
	helix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Path+"?"+r.URL.RawQuery+" "+r.Header.Get("Authorization")+" "+r.Header.Get("Client-Id"))
		mu.Unlock()
		switch r.URL.Path {
		case "/helix/users":
			io.WriteString(w, `{"data":[{"id":"1234","login":"examplechannel","display_name":"ExampleChannel"}]}`)
		case "/helix/chat/emotes":
			w.Write(fixture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer helix.Close()

	dir := t.TempDir()
	cfg := fmt.Sprintf(`{"port": %d, "sources": [{"id": "s1", "url": "https://www.twitch.tv/examplechannel"}], "twitchClientId": "fakeclientid0123456789abcdefgh"}`, freePort(t))
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	far := time.Now().Add(4 * time.Hour).UnixMilli()
	sec := fmt.Sprintf(`{"twitch": {"accessToken": "FAKE_ACCESS_1", "refreshToken": "FAKE_REFRESH_1", "expiresAt": %d, "scopes": ["user:write:chat"], "userId": "1001", "login": "examplechannel", "displayName": "ExampleChannel"}}`, far)
	if err := os.WriteFile(filepath.Join(dir, "secrets.json"), []byte(sec), 0o600); err != nil {
		t.Fatal(err)
	}
	a := startIn(t, dir, "CHATWRIGHT_DIR="+dir, "CHATWRIGHT_TWITCH_HTTP="+helix.URL)

	want := `{"channels":[{"login":"examplechannel","id":"1234","emotes":[` +
		`{"name":"examplHype","image":"https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_0a1b2c3d4e5f/static/light/2.0","type":"subscriptions","tier":"1000"},` +
		`{"name":"examplWave","image":"https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_6a7b8c9d0e1f/static/light/1.0","type":"follower"},` +
		`{"name":"examplBits","image":"https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_bits0000/static/light/2.0","type":"bitstier"}]}]}`
	for i := 0; i < 5; i++ {
		if code, _, body := a.get(t, "/api/emotes", ""); code != 200 || body != want {
			t.Fatalf("poll %d: %d %s\nwant %s", i, code, body, want)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	got := strings.Join(asked, "\n")
	wantAsked := "/helix/users?login=examplechannel Bearer FAKE_ACCESS_1 fakeclientid0123456789abcdefgh\n" +
		"/helix/chat/emotes?broadcaster_id=1234 Bearer FAKE_ACCESS_1 fakeclientid0123456789abcdefgh"
	if got != wantAsked {
		t.Errorf("Twitch was asked\n%s\nwant\n%s", got, wantAsked)
	}
}
