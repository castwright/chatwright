package twitchevents_test

// The guarantee (#110): nothing EventSub does stops chat. The real IRC
// reader runs beside an events client whose events panic, whose kinds get
// revoked and whose connection stalls; chat keeps arriving and the chat
// source stays live.

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/config"
	"github.com/castwright/chatwright/internal/hub"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/sources"
	"github.com/castwright/chatwright/internal/twitch"
	"github.com/castwright/chatwright/internal/twitchevents"
	"github.com/castwright/chatwright/internal/ws/wstest"
)

type token struct{}

func (token) Self() (string, string, []string, bool) {
	return "1001", "examplechannel", []string{"moderator:read:followers", "channel:read:redemptions"}, true
}
func (token) Authorized(ctx context.Context, call func(string, string) (oauth.Response, error)) (oauth.Response, error) {
	return call("tok", "cid")
}

// irc is a fake Twitch IRC server that sends a chat line every 10 ms.
func irc(ctx context.Context) func(context.Context) (io.ReadWriteCloser, error) {
	return func(dctx context.Context) (io.ReadWriteCloser, error) {
		a, b := net.Pipe()
		go func() {
			defer b.Close()
			br := bufio.NewReader(b)
			for i := 0; i < 3; i++ { // CAP, NICK, JOIN
				if _, err := br.ReadString('\n'); err != nil {
					return
				}
			}
			go io.Copy(io.Discard, br)
			io.WriteString(b, ":x 366 justinfan10000 #examplechannel :End\r\n")
			for n := 1; ctx.Err() == nil; n++ {
				if _, err := fmt.Fprintf(b, "@id=c%d;display-name=A :a!a@a PRIVMSG #examplechannel :chat %d\r\n", n, n); err != nil {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
		}()
		return a, nil
	}
}

func TestEventSubTroubleNeverStopsChat(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	h := hub.New(hub.Options{})
	go h.Run(ctx)
	helix := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(202) }))
	defer helix.Close()
	conns := make(chan *wstest.Conn, 8)
	hold := make(chan struct{})
	es := wstest.NewServer(func(c *wstest.Conn) { conns <- c; <-hold })
	defer es.Close()
	defer close(hold)

	var panics atomic.Int32
	var chats *app.App
	events := &twitchevents.Client{
		URL: es.URL, APIBase: helix.URL, Token: token{},
		Kinds: func() []string { return []string{"follow", "redemption"} },
		Handlers: func(login string) (app.Handlers, bool) {
			hd, ok := chats.TwitchSource(login)
			msg := hd.Message
			hd.Message = func(f []app.Field) {
				if strings.Contains(string(app.Encode(f)), "redeemed") {
					panics.Add(1)
					panic("mapping blew up")
				}
				msg(f)
			}
			return hd, ok
		},
		Status:      func(s, d string) { chats.SetTwitchEventsStatus(s, d) },
		After:       func(time.Duration) <-chan time.Time { return time.After(10 * time.Millisecond) },
		WelcomeWait: 200 * time.Millisecond,
	}
	path := filepath.Join(t.TempDir(), "config.json")
	store := sources.NewStore(config.Load(path), path, sources.Options{})
	chats = &app.App{SourcesChanged: events.Kick, Store: store, Hub: h, Readers: map[string]app.Factory{
		"twitch": func(e sources.Entry, hd app.Handlers) (app.Adapter, string, error) {
			ch := twitch.ChannelFromURL(e.URL)
			return &twitch.Reader{Channel: ch, H: hd, Dial: irc(ctx), Rand: func() float64 { return 0 }}, ch, nil
		},
	}}

	src, err := chats.AddSource("https://www.twitch.tv/examplechannel")
	if err != nil {
		t.Fatal(err)
	}
	go events.Run(ctx)

	chatCount := func() int {
		n := 0
		for _, m := range h.History() {
			if strings.HasPrefix(m.ID, "tw:c") {
				n++
			}
		}
		return n
	}
	chatFlows := func(what string) {
		t.Helper()
		before := chatCount()
		deadline := time.Now().Add(5 * time.Second)
		for chatCount() < before+5 {
			if time.Now().After(deadline) {
				t.Fatalf("%s: chat stopped at %d messages", what, chatCount())
			}
			time.Sleep(5 * time.Millisecond)
		}
		if e, _ := store.Get(src.ID); e.State != "live" {
			t.Fatalf("%s: chat source is %s (%s)", what, e.State, e.Detail)
		}
	}
	next := func() *wstest.Conn {
		select {
		case c := <-conns:
			return c
		case <-time.After(5 * time.Second):
			t.Fatal("no EventSub connection")
			return nil
		}
	}
	welcome := func(c *wstest.Conn, id string) {
		c.WriteText(`{"metadata":{"message_id":"w` + id + `","message_type":"session_welcome","message_timestamp":"2026-12-06T20:00:00Z"},"payload":{"session":{"id":"` + id + `","keepalive_timeout_seconds":0}}}`)
	}
	notify := func(c *wstest.Conn, id, typ, ev string) {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		c.WriteText(`{"metadata":{"message_id":"` + id + `","message_type":"notification","message_timestamp":"` + now + `","subscription_type":"` + typ + `"},"payload":{"subscription":{"type":"` + typ + `"},"event":` + ev + `}}`)
	}

	chatFlows("before events")
	c1 := next()
	welcome(c1, "s1")
	// a panic while showing an event
	notify(c1, "r1", "channel.channel_points_custom_reward_redemption.add", `{"user_login":"v","user_name":"V","reward":{"title":"T","cost":1}}`)
	for panics.Load() == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	chatFlows("after a panic")
	// a revocation
	c1.WriteText(`{"metadata":{"message_id":"rv","message_type":"revocation","message_timestamp":"2026-12-06T20:00:00Z","subscription_type":"channel.channel_points_custom_reward_redemption.add"},"payload":{"subscription":{"type":"channel.channel_points_custom_reward_redemption.add","status":"authorization_revoked"}}}`)
	chatFlows("after a revocation")
	// a stall: silence past the keepalive, then a stalled new connection
	c2 := next()
	_ = c2
	chatFlows("while EventSub stalls")
	c3 := next()
	welcome(c3, "s3")
	notify(c3, "f1", "channel.follow", `{"user_id":"42","user_login":"newfan","user_name":"NewFan"}`)
	deadline := time.Now().Add(5 * time.Second)
	for {
		found := false
		for _, m := range h.History() {
			if m.ID == "tw:es:f1" && m.Source == src.ID {
				found = true
			}
		}
		if found {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the follow never showed")
		}
		time.Sleep(5 * time.Millisecond)
	}
	chatFlows("after EventSub recovered")
}

// The package never imports the chat reader: the two can't share a fault.
func TestNoImportOfTheChatReader(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "github.com/castwright/chatwright/internal/twitchevents").Output()
	if err != nil {
		t.Skip("go list unavailable:", err)
	}
	for _, p := range strings.Fields(string(out)) {
		if p == "github.com/castwright/chatwright/internal/twitch" {
			t.Fatal("internal/twitchevents depends on internal/twitch")
		}
	}
}
