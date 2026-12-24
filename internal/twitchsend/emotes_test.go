package twitchsend

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/emotes"
)

func TestChannelEmotes(t *testing.T) {
	f := newFake(t, 0)
	r := makeSender(t, f)
	ctx := context.Background()
	if _, err := r.sender.ChannelEmotes(ctx, "12345"); !errors.Is(err, emotes.ErrSignedOut) || f.callCount() != 0 {
		t.Fatalf("signed out: %v, %d calls; want ErrSignedOut without asking", err, f.callCount())
	}
	signIn(t, r.sender)
	f.state(func() {
		f.emotes = func(call) reply {
			return reply{200, map[string]any{"data": []any{
				map[string]any{"id": "304456832", "name": "exampleHype", "emote_type": "subscriptions", "tier": "1000"},
				map[string]any{"id": "emotesv2_abc123", "name": "exampleWave", "emote_type": "follower"},
				map[string]any{"id": "../../x", "name": "bad"},
				nil,
			}}, nil}
		}
	})
	got, err := r.sender.ChannelEmotes(ctx, "12345")
	want := []emotes.Emote{
		{Name: "exampleHype", URL: "https://static-cdn.jtvnw.net/emoticons/v2/304456832/default/dark/3.0"},
		{Name: "exampleWave", URL: "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_abc123/default/dark/3.0"},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v %v, want %v", got, err, want)
	}
	calls := f.find(func(c call) bool { return c.key == "GET /helix/chat/emotes" })
	if c := calls[0]; c.rawQuery != "broadcaster_id=12345" || c.header.Get("client-id") != clientID {
		t.Errorf("asked %q, headers %v", c.rawQuery, c.header)
	}

	// A rate limit is held for everything, so the next ask doesn't go out.
	f.state(func() { f.emotes = func(call) reply { return reply{429, map[string]any{"status": 429}, nil} } })
	for range 2 {
		if _, err := r.sender.ChannelEmotes(ctx, "12345"); err == nil || errors.Is(err, emotes.ErrSignedOut) {
			t.Errorf("rate limited: %v", err)
		}
	}
	if n := f.count("GET /helix/chat/emotes"); n != 2 {
		t.Errorf("%d calls, want 2: the second try is held here", n)
	}
	r.clock.add(61 * time.Second)
	f.state(func() { f.emotes = func(call) reply { return reply{503, nil, nil} } })
	if _, err := r.sender.ChannelEmotes(ctx, "12345"); err == nil || errors.Is(err, emotes.ErrSignedOut) {
		t.Errorf("Twitch down: %v", err)
	}
	f.state(func() { f.refresh = "FAKE_REFRESH_GONE" })
	r.clock.add(14400 * time.Second)
	if _, err := r.sender.ChannelEmotes(ctx, "12345"); !errors.Is(err, emotes.ErrSignedOut) {
		t.Errorf("dead sign-in: %v", err)
	}
}
