package twitchsend

// Get Users and Get Channel Emotes for GET /api/emotes (#241), against the
// fake Twitch. No real Twitch, no real sign-in.

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/channelemotes"
)

// Signed out, nothing is asked. Signed in, ids and emotes come back with
// the dock's sign-in, and only https images with a name are listed.
func TestChannelEmotes(t *testing.T) {
	f := newFake(t, 0)
	r := makeSender(t, f)
	ctx := context.Background()
	if _, err := r.sender.UserIDs(ctx, []string{"examplechannel"}); !errors.Is(err, channelemotes.ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	if _, err := r.sender.ChannelEmotes(ctx, "1234"); !errors.Is(err, channelemotes.ErrSignedOut) {
		t.Fatalf("signed out: %v", err)
	}
	if f.callCount() != 0 {
		t.Fatalf("%d calls while signed out", f.callCount())
	}
	signIn(t, r.sender)

	f.state(func() {
		f.users = func(c call) reply {
			return reply{200, map[string]any{"data": []any{
				map[string]any{"id": "1234", "login": "ExampleChannel"},
				map[string]any{"id": "5678", "login": "second"},
				map[string]any{"login": "noid"},
				nil,
			}}, nil}
		}
	})
	ids, err := r.sender.UserIDs(ctx, []string{"examplechannel", "second", "nobody"})
	if err != nil || !reflect.DeepEqual(ids, map[string]string{"examplechannel": "1234", "second": "5678"}) {
		t.Fatalf("ids %v %v", ids, err)
	}
	calls := f.find(func(c call) bool { return c.key == "GET /helix/users" })
	c := calls[len(calls)-1]
	if c.rawQuery != "login=examplechannel&login=second&login=nobody" || c.header.Get("client-id") != clientID {
		t.Errorf("Get Users: %s %v", c.rawQuery, c.header)
	}

	list, err := r.sender.ChannelEmotes(ctx, "1234")
	want := []channelemotes.Emote{
		{Name: "examplHype", Image: "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_0a1b2c3d4e5f/static/light/2.0", Type: "subscriptions", Tier: "1000"},
		{Name: "examplWave", Image: "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_6a7b8c9d0e1f/static/light/1.0", Type: "follower"},
		{Name: "examplBits", Image: "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_bits0000/static/light/2.0", Type: "bitstier"},
	}
	if err != nil || !reflect.DeepEqual(list, want) {
		t.Fatalf("emotes %+v %v", list, err)
	}
	if c := f.find(func(c call) bool { return c.key == "GET /helix/chat/emotes" }); c[0].rawQuery != "broadcaster_id=1234" {
		t.Errorf("Get Channel Emotes: %s", c[0].rawQuery)
	}
	f.state(func() { f.emotes = func(call) reply { return reply{200, map[string]any{"data": []any{}}, nil} } })
	if list, err := r.sender.ChannelEmotes(ctx, "5678"); err != nil || list == nil || len(list) != 0 {
		t.Errorf("no emotes: %#v %v", list, err)
	}
	f.state(func() { f.emotes = func(call) reply { return reply{503, nil, nil} } })
	if _, err := r.sender.ChannelEmotes(ctx, "5678"); err == nil || errors.Is(err, channelemotes.ErrSignedOut) {
		t.Errorf("503: %v", err)
	}
}

// A 429 holds every Helix call off until Ratelimit-Reset, sends included,
// without asking again; a 401 that survives the refresh ends the sign-in.
func TestChannelEmotesRateLimitAndDeadToken(t *testing.T) {
	f := newFake(t, 0)
	r := makeSender(t, f)
	ctx := context.Background()
	signIn(t, r.sender)
	reset := fmt.Sprint(r.clock.now().UnixMilli()/1000 + 20)
	f.state(func() {
		f.emotes = func(call) reply {
			return reply{429, map[string]any{"status": 429, "message": "Too Many Requests"}, map[string]string{"Ratelimit-Reset": reset}}
		}
	})
	if _, err := r.sender.ChannelEmotes(ctx, "1234"); !errors.Is(err, channelemotes.ErrRateLimited) {
		t.Fatalf("429: %v", err)
	}
	n := f.count("GET /helix/chat/emotes")
	if _, err := r.sender.ChannelEmotes(ctx, "1234"); !errors.Is(err, channelemotes.ErrRateLimited) || f.count("GET /helix/chat/emotes") != n {
		t.Fatalf("not held locally: %v, %d calls", err, f.count("GET /helix/chat/emotes"))
	}
	if _, err := r.sender.UserIDs(ctx, []string{"a"}); !errors.Is(err, channelemotes.ErrRateLimited) {
		t.Fatalf("Get Users inside the hold: %v", err)
	}
	r.clock.add(21 * time.Second)
	f.state(func() { f.emotes = func(call) reply { return invalid } })
	if _, err := r.sender.ChannelEmotes(ctx, "1234"); !errors.Is(err, channelemotes.ErrSignedOut) || r.sender.Status().SignedIn {
		t.Fatalf("dead token: %v, signed in %v", err, r.sender.Status().SignedIn)
	}
}

// Get Users takes 100 logins at most.
func TestUserIDsAtMost100(t *testing.T) {
	f := newFake(t, 0)
	r := makeSender(t, f)
	signIn(t, r.sender)
	many := make([]string, 120)
	for i := range many {
		many[i] = fmt.Sprintf("c%d", i)
	}
	r.sender.UserIDs(context.Background(), many)
	calls := f.find(func(c call) bool { return c.key == "GET /helix/users" })
	if q := calls[len(calls)-1].query["login"]; len(q) != 100 || q[99] != "c99" {
		t.Fatalf("%d logins asked", len(q))
	}
}
