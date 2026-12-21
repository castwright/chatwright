package youtube

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
)

// gate is a stand-in for Castwright's chat feed.
type gate struct {
	mu      sync.Mutex
	paused  bool
	drop    bool
	scraped []time.Time
}

func (g *gate) Paused(video string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.paused && video == "AAAAAAAAAAA"
}
func (g *gate) Scraped(video string, at time.Time, _ []app.Field) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.scraped = append(g.scraped, at)
	return !g.drop
}

// castwright#529: while the engine's feed has the broadcast, a poll fetches
// nothing and looks again in a second; a line the feed already showed is
// dropped, and the gate hears each line's time.
func TestTheGatePausesPollsAndDropsWhatTheFeedShowed(t *testing.T) {
	var polls int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/youtubei/v1/live_chat/get_live_chat") {
			http.NotFound(w, r)
			return
		}
		mu.Lock()
		polls++
		mu.Unlock()
		w.Write([]byte(`{"continuationContents":{"liveChatContinuation":{"continuations":[{"timedContinuationData":{"continuation":"N","timeoutMs":1000}}],"actions":[` +
			`{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":"P1","timestampUsec":"1796760000000000","message":{"runs":[{"text":"one"}]},"authorName":{"simpleText":"A"}}}}},` +
			`{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":"P2","message":{"runs":[{"text":"two"}]},"authorName":{"simpleText":"B"}}}}}]}}}`))
	}))
	defer srv.Close()
	var msgs []string
	g := &gate{paused: true}
	r := &Reader{Origin: srv.URL, Gate: g, H: app.Handlers{
		Message: func(f []app.Field) { msgs = append(msgs, string(app.Encode(f))) },
		Status:  func(string, string) {},
	}}
	r.VideoID, r.Continuation, r.APIKey = "AAAAAAAAAAA", "C", "K"
	// A video link: follow never looks for a newer broadcast.
	r.URL = "https://www.youtube.com/watch?v=AAAAAAAAAAA"

	next, after := r.Step(context.Background(), "poll")
	if next != "poll" || after != gatedPoll || polls != 0 {
		t.Fatalf("paused: %s after %s with %d polls", next, after, polls)
	}
	g.paused = false
	r.Step(context.Background(), "poll")
	if polls != 1 || len(msgs) != 2 {
		t.Fatalf("%d polls, %d messages", polls, len(msgs))
	}
	if len(g.scraped) != 2 || !g.scraped[0].Equal(time.UnixMicro(1796760000000000)) || !g.scraped[1].IsZero() {
		t.Errorf("times %v", g.scraped)
	}
	g.drop = true
	r.Continuation = "C2"
	r.seen = map[string]bool{} // the same lines again, as if new
	r.Step(context.Background(), "poll")
	if len(msgs) != 2 {
		t.Errorf("a line the feed showed came through: %v", msgs)
	}
}
