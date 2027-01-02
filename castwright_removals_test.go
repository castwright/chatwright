package main

// Messages taken down on YouTube while Castwright's engine has the chat
// (#266), from the outside. As measured live on 2027-01-02, the engine's feed
// says nothing about one; the chat page does, under its own message id. The
// real binary has to take the feed's line down, and leave out a line the feed
// only gets to afterwards.

import (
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

	"github.com/castwright/chatwright/internal/castwright/castwrighttest"
	"github.com/castwright/chatwright/internal/golden"
)

func TestAMessageRemovedOnYouTubeComesDownWhileTheEngineHasTheChat(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	// The same message on the chat page and in the feed: real pairs.
	const (
		page1, feed1 = "ChwKGkNOVHU3NGJ2NDVnREZWUV9yUVlkVUlzb09R", "LCC.EhwKGkNOVHU3NGJ2NDVnREZWUV9yUVlkVUlzb09R"
		page2, feed2 = "ChwKGkNPVEJxWWp2NDVnREZVM2NMUUFkeUpJdm93", "LCC.EhwKGkNPVEJxWWp2NDVnREZVM2NMUUFkeUpJdm93"
	)
	for name, video := range map[string]string{"a source is on it": "AAAAAAAAAAA", "unlisted": "G5unlisted1"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			actions := ""
			yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/watch":
					io.WriteString(w, watchPageFor(string(watch), r.URL.Query().Get("v")))
				case r.URL.Path == "/oembed":
					io.WriteString(w, `{"author_name":"Example Channel"}`)
				case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
					on := polledVideo(r)
					mu.Lock()
					now := actions
					mu.Unlock()
					if on != video {
						now = ""
					}
					fmt.Fprintf(w, `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"CHAT_%s","timeoutMs":1000}}],"actions":[%s]}}}`, on, now)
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
			say := func(id, user string) {
				conn.Event("chat.youtube.message", map[string]any{"id": id, "at": "2026-12-08T20:00:05Z", "platform": "youtube", "video": video,
					"user":  map[string]any{"id": user, "display": user, "roles": []string{}},
					"parts": []any{map[string]any{"type": "text", "text": "hi"}}, "kind": "chat", "type": "textMessageEvent"})
			}
			// next is the id or user the next call of method is about.
			next := func(method string) string {
				c, ok := engine.NextCall(method, 15*time.Second)
				if !ok {
					t.Fatalf("no %s:\n%s", method, a.out.String())
				}
				var p struct {
					Event string `json:"event"`
					Data  struct {
						ID   string `json:"id"`
						User struct {
							ID string `json:"id"`
						} `json:"user"`
					} `json:"data"`
				}
				json.Unmarshal(c.Params, &p)
				if p.Data.ID != "" {
					return p.Event + " " + p.Data.ID
				}
				return p.Event + " " + p.Data.User.ID
			}
			conn.Event("chat.youtube.feed", map[string]any{"state": "reading", "video": video, "expect_s": 80,
				"channel": map[string]any{"id": "UC-cupp", "title": "IamMrCupp"}})
			say(feed1, "UCfine")
			say("LCC.troll1", "UCtroll")
			for _, want := range []string{"chat.message yt:" + feed1, "chat.message yt:LCC.troll1"} {
				if got := next("chat.publish"); got != want {
					t.Fatalf("published %q, want %q", got, want)
				}
			}

			// Two messages and a channel's whole chat go, the second message
			// before the feed has sent it.
			mu.Lock()
			actions = fmt.Sprintf(`{"markChatItemAsDeletedAction":{"targetItemId":%q}},{"removeChatItemAction":{"targetItemId":%q}},{"markChatItemsByAuthorAsDeletedAction":{"externalChannelId":"UCtroll"}}`, page1, page2)
			mu.Unlock()
			for _, want := range []string{"chat.delete yt:" + feed1, "chat.delete-user UCtroll"} {
				if got := next("chat.publish"); got != want {
					t.Fatalf("published %q, want %q\n%s", got, want, a.out.String())
				}
			}
			mu.Lock()
			actions = ""
			mu.Unlock()

			say(feed2, "UCfine")
			say("LCC.troll2", "UCtroll")
			say("LCC.after", "UCfine")
			if got := next("chat.publish"); got != "chat.message yt:LCC.after" {
				t.Errorf("published %q: it was taken down before the feed sent it", got)
			}
		})
	}
}

// watchPageFor is the watch page with a chat continuation that names the
// broadcast, so a poll says which one it's for (polledVideo).
func watchPageFor(watch, video string) string {
	return fmt.Sprintf(`%s<script>var ytInitialData = {"contents":{"twoColumnWatchNextResults":{"conversationBar":{"liveChatRenderer":{"continuations":[{"reloadContinuationData":{"continuation":"CHAT_%s"}}]}}}}};</script>`,
		strings.ReplaceAll(watch, "ytInitialData", "ytOther"), video)
}

func polledVideo(r *http.Request) string {
	var body struct {
		Continuation string `json:"continuation"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	return strings.TrimPrefix(body.Continuation, "CHAT_")
}
