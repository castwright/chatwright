package main

// The engine's YouTube quota cut from the outside (#249): the engine pauses
// its chat feed at 90 % of the day and stays on air. The real binary has to
// carry the chat on its own, on the engine's broadcast, whether or not a
// source in the list reads it. The viewer count is that broadcast's all along
// (#255). Nothing here gives it a sign-in or an API key of its own, and any
// request that isn't one of the watch or chat page's fails the test.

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

func TestYouTubeChatCarriesOnPastTheEnginesQuotaFromTheBinary(t *testing.T) {
	if !castwrightBuilt {
		t.Skip("built without Castwright mode")
	}
	const listed = "AAAAAAAAAAA" // what the configured source reads
	for name, video := range map[string]string{"a source reads it": listed, "unlisted": "G5unlisted1"} {
		t.Run(name, func(t *testing.T) {
			watch, err := os.ReadFile(golden.Path("youtube", "pages", "watch-live.html"))
			if err != nil {
				t.Fatal(err)
			}
			var mu sync.Mutex
			var strangers []string
			cut := false // the engine's quota is gone
			// Each broadcast's chat has its own continuation, so a poll says
			// which one it's for.
			yt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.URL.Path == "/watch":
					v := r.URL.Query().Get("v")
					fmt.Fprintf(w, `%s<script>var ytInitialData = {"contents":{"twoColumnWatchNextResults":{"conversationBar":{"liveChatRenderer":{"continuations":[{"reloadContinuationData":{"continuation":"CHAT_%s"}}]}}}}};</script>`,
						strings.ReplaceAll(string(watch), "ytInitialData", "ytOther"), v)
				case r.URL.Path == "/live_chat":
					http.Error(w, "no seed page", http.StatusNotFound)
				case r.URL.Path == "/oembed":
					io.WriteString(w, `{"author_name":"Example Channel"}`)
				case strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat"):
					var body struct {
						Continuation string `json:"continuation"`
					}
					json.NewDecoder(r.Body).Decode(&body)
					on := strings.TrimPrefix(body.Continuation, "CHAT_")
					actions := ""
					if cut {
						line := func(id, at string) string {
							return fmt.Sprintf(`{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":%q,"timestampUsec":%q,"message":{"runs":[{"text":"hi"}]},"authorName":{"simpleText":"@v"},"authorExternalChannelId":"UCv"}}}}`, id, at)
						}
						// 20:00:05, which the feed showed, and 20:00:09, which it didn't
						actions = line(on+"_old", "1796760005000000") + "," + line(on+"_new", "1796760009000000")
					}
					fmt.Fprintf(w, `{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":%q,"timeoutMs":1000}}],"actions":[%s]}}}`, body.Continuation, actions)
				case r.URL.Path == "/youtubei/v1/updated_metadata":
					var body struct {
						VideoID string `json:"videoId"`
					}
					json.NewDecoder(r.Body).Decode(&body)
					n := "7"
					if body.VideoID != video {
						n = "1000" // another channel's viewers
					}
					fmt.Fprintf(w, `{"actions":[{"updateViewershipAction":{"viewCount":{"videoViewCountRenderer":{"isLive":true,"originalViewCount":%q}}}}]}`, n)
				default:
					strangers = append(strangers, r.URL.Path)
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
			published := func(wait time.Duration) string {
				c, ok := engine.NextCall("chat.publish", wait)
				if !ok {
					return ""
				}
				var p struct {
					Data struct {
						ID string `json:"id"`
					} `json:"data"`
				}
				json.Unmarshal(c.Params, &p)
				return p.Data.ID
			}
			channel := map[string]any{"id": "UC-cupp", "title": "IamMrCupp"}
			conn.Event("chat.youtube.feed", map[string]any{"state": "reading", "video": video, "channel": channel, "expect_s": 80})
			conn.Event("chat.youtube.message", map[string]any{"id": "LCC.fed", "at": "2026-12-08T20:00:05Z", "platform": "youtube", "video": video,
				"user":  map[string]any{"id": "UCv", "display": "V", "roles": []string{}},
				"parts": []any{map[string]any{"type": "text", "text": "hi"}}, "kind": "chat", "type": "textMessageEvent"})
			if id := published(10 * time.Second); id != "yt:LCC.fed" {
				t.Fatalf("while the feed reads: %q\n%s", id, a.out.String())
			}
			// No reader is on an Unlisted broadcast before the cut.
			counted := `{"type":"viewers","viewers":{"twitch":{"state":"none","count":null,"note":""},"youtube":{"state":"live","count":7,"note":""}}}`
			if e := viewersEvent(t, a.port); e != counted {
				t.Errorf("viewers: %s", e)
			}

			mu.Lock()
			cut = true
			mu.Unlock()
			conn.Event("chat.youtube.feed", map[string]any{"state": "paused", "video": video, "channel": channel, "expect_s": 80})
			if id := published(15 * time.Second); id != "yt:"+video+"_new" {
				t.Fatalf("after the cut: %q, want the engine's broadcast's new line\n%s", id, a.out.String())
			}
			// Once each, and nobody else's chat.
			if id := published(4 * time.Second); id != "" {
				t.Errorf("also published %q", id)
			}
			mu.Lock()
			defer mu.Unlock()
			if len(strangers) != 0 {
				t.Errorf("asked for more than the watch and chat pages: %v", strangers)
			}
		})
	}
}
