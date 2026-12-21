package twitchsend

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/server"
)

func intp(n int) *int    { return &n }
func boolp(b bool) *bool { return &b }

// byMessage is a subject resolved from a message: the room it was read in,
// the author's user ID and the message's own ID.
var byMessage = server.Subject{Source: "tw1", Channel: "examplechannel", UserKey: "viewer", UserID: "42", MessageID: "m1", RoomID: "100"}

func modRig(t *testing.T) (*fakeTwitch, *Sender) {
	f := newFake(t, 0)
	s := makeSender(t, f).sender
	signInForActions(t, s)
	return f, s
}

func (f *fakeTwitch) lastMod(t *testing.T) call {
	t.Helper()
	calls := f.find(func(c call) bool { return modScope[c.key] != "" })
	if len(calls) == 0 {
		t.Fatal("no moderation call")
	}
	return calls[len(calls)-1]
}

func bodyJSON(c call) string {
	b, _ := json.Marshal(c.body)
	return string(b)
}

// Each action's exact request: the endpoint, broadcaster_id = the room,
// moderator_id = the signed-in user, and only the fields it needs.
func TestModerationRequests(t *testing.T) {
	f, s := modRig(t)
	for _, c := range []struct {
		a              server.Action
		key, query, js string
	}{
		{server.Action{Name: "ban", Subject: byMessage, Reason: "spam"}, "POST /helix/moderation/bans",
			"broadcaster_id=100&moderator_id=1001", `{"data":{"reason":"spam","user_id":"42"}}`},
		{server.Action{Name: "ban", Subject: byMessage}, "POST /helix/moderation/bans",
			"broadcaster_id=100&moderator_id=1001", `{"data":{"user_id":"42"}}`},
		{server.Action{Name: "timeout", Subject: byMessage, Seconds: 600}, "POST /helix/moderation/bans",
			"broadcaster_id=100&moderator_id=1001", `{"data":{"duration":600,"user_id":"42"}}`},
		{server.Action{Name: "unban", Subject: byMessage}, "DELETE /helix/moderation/bans",
			"broadcaster_id=100&moderator_id=1001&user_id=42", `{}`},
		{server.Action{Name: "delete", Subject: byMessage}, "DELETE /helix/moderation/chat",
			"broadcaster_id=100&moderator_id=1001&message_id=m1", `{}`},
		{server.Action{Name: "warn", Subject: byMessage, Reason: "rule 2"}, "POST /helix/moderation/warnings",
			"broadcaster_id=100&moderator_id=1001", `{"data":{"reason":"rule 2","user_id":"42"}}`},
		{server.Action{Name: "clear-chat", Subject: server.Subject{Source: "tw1", Channel: "examplechannel"}}, "DELETE /helix/moderation/chat",
			"broadcaster_id=9001&moderator_id=1001", `{}`},
		{server.Action{Name: "modes", Subject: server.Subject{Channel: "examplechannel"}, Modes: server.Modes{Slow: intp(30), Followers: intp(-1), EmoteOnly: boolp(true)}},
			"PATCH /helix/chat/settings", "broadcaster_id=9001&moderator_id=1001", `{"emote_mode":true,"follower_mode":false,"slow_mode":true,"slow_mode_wait_time":30}`},
		{server.Action{Name: "modes", Subject: server.Subject{Channel: "examplechannel"}, Modes: server.Modes{Slow: intp(0), Followers: intp(10), Subs: boolp(false), Unique: boolp(true)}},
			"PATCH /helix/chat/settings", "broadcaster_id=9001&moderator_id=1001", `{"follower_mode":true,"follower_mode_duration":10,"slow_mode":false,"subscriber_mode":false,"unique_chat_mode":true}`},
	} {
		res, err := s.Act(context.Background(), c.a)
		if err != nil || !res.OK {
			t.Errorf("%s: %+v %v", c.a.Name, res, err)
			continue
		}
		got := f.lastMod(t)
		if got.key != c.key || got.rawQuery != c.query || bodyJSON(got) != c.js {
			t.Errorf("%s: %s ?%s %s\n want %s ?%s %s", c.a.Name, got.key, got.rawQuery, bodyJSON(got), c.key, c.query, c.js)
		}
	}
}

// By name: the user's and the channel's IDs are looked up once each and
// cached; a login Twitch doesn't know is an answer, with nothing sent.
func TestModerationLooksUpNames(t *testing.T) {
	f, s := modRig(t)
	sub := server.Subject{Source: "tw1", Channel: "examplechannel", UserKey: "SomeViewer"}
	for range 2 {
		if res, _ := s.Act(context.Background(), server.Action{Name: "timeout", Subject: sub, Seconds: 60}); !res.OK {
			t.Fatalf("%+v", res)
		}
	}
	lookups := f.find(func(c call) bool { return c.key == "GET /helix/users" && c.query.Get("login") != "" })
	var logins []string
	for _, c := range lookups {
		logins = append(logins, c.query.Get("login"))
	}
	if !reflect.DeepEqual(logins, []string{"examplechannel", "someviewer"}) {
		t.Errorf("looked up %v", logins)
	}
	f.state(func() { f.users = func(call) reply { return reply{200, map[string]any{"data": []any{}}, nil} } })
	n := len(f.find(func(c call) bool { return modScope[c.key] != "" }))
	res, _ := s.Act(context.Background(), server.Action{Name: "ban", Subject: server.Subject{Channel: "examplechannel", UserKey: "nobody_here"}})
	if res.Code != "not_found" || res.Reason != "Twitch has no user called nobody_here." {
		t.Errorf("unknown login: %+v", res)
	}
	if len(f.find(func(c call) bool { return modScope[c.key] != "" })) != n {
		t.Error("a ban went out for nobody")
	}
}

// Twitch's refusals, each as the dock should say it.
func TestModerationAnswers(t *testing.T) {
	f, s := modRig(t)
	for _, c := range []struct {
		name   string
		a      server.Action
		rep    reply
		code   string
		reason string
	}{
		{"not a mod", server.Action{Name: "ban", Subject: byMessage}, reply{403, map[string]any{"message": "The user in moderator_id is not one of the broadcaster's moderators"}, nil},
			"not_moderator", "You're not a moderator in examplechannel."},
		{"already banned", server.Action{Name: "ban", Subject: byMessage}, reply{400, map[string]any{"message": "The user specified in the user_id field is already banned."}, nil},
			"already", "Already banned."},
		{"not banned", server.Action{Name: "unban", Subject: byMessage}, reply{400, map[string]any{"message": "The user specified in the user_id field is not banned."}, nil},
			"already", "Not banned."},
		{"message gone", server.Action{Name: "delete", Subject: byMessage}, reply{404, map[string]any{"message": "message not found"}, nil},
			"not_found", "That message is gone already, or too old for Twitch to delete."},
		{"other 400", server.Action{Name: "warn", Subject: byMessage, Reason: "x"}, reply{400, map[string]any{"message": "The reason is too long."}, nil},
			"failed", "The reason is too long."},
		{"conflict, no message", server.Action{Name: "ban", Subject: byMessage}, reply{409, nil, nil},
			"failed", "Twitch answered HTTP 409."},
	} {
		f.state(func() { f.mod = func(call) reply { return c.rep } })
		res, err := s.Act(context.Background(), c.a)
		if err != nil || res.OK || res.Code != c.code || res.Reason != c.reason {
			t.Errorf("%s: %+v %v", c.name, res, err)
		}
	}
}

// A sign-in without the action scopes gets "sign in again", and stays
// signed in: a missing scope isn't a dead token.
func TestModerationNeedsPermission(t *testing.T) {
	f := newFake(t, 0)
	s := makeSender(t, f).sender
	signIn(t, s)
	res, err := s.Act(context.Background(), server.Action{Name: "ban", Subject: byMessage})
	if err != nil || res.Code != "needs_permission" || res.Reason != needsActionPermission {
		t.Fatalf("%+v %v", res, err)
	}
	if !s.Status().SignedIn {
		t.Fatal("a missing scope signed the user out")
	}
}

// A 429 holds every Twitch call, sends and actions alike, until Twitch says;
// nothing goes out meanwhile.
func TestModerationRateLimitIsShared(t *testing.T) {
	f, s := modRig(t)
	reset := int64(s.now())/1000 + 30
	f.state(func() {
		f.mod = func(call) reply {
			return reply{429, map[string]any{"message": "Too Many Requests"}, map[string]string{"Ratelimit-Reset": fmt.Sprint(reset)}}
		}
	})
	res, _ := s.Act(context.Background(), server.Action{Name: "delete", Subject: byMessage})
	if res.Code != "rate_limited" || res.RetryAfter < 29 || res.RetryAfter > 31 {
		t.Fatalf("429: %+v", res)
	}
	n := f.callCount()
	if res, _ := s.Act(context.Background(), server.Action{Name: "delete", Subject: byMessage}); res.Code != "rate_limited" {
		t.Errorf("held action: %+v", res)
	}
	if f.callCount() != n {
		t.Error("an action went out while held")
	}
}

// Signed out, or an action Twitch doesn't have: an answer, nothing sent.
func TestModerationSignedOutAndUnsupported(t *testing.T) {
	f := newFake(t, 0)
	s := makeSender(t, f).sender
	res, err := s.Act(context.Background(), server.Action{Name: "ban", Subject: byMessage})
	if err != nil || res.Code != "not_signed_in" {
		t.Errorf("signed out: %+v %v", res, err)
	}
	signInForActions(t, s)
	n := f.callCount()
	if res, _ := s.Act(context.Background(), server.Action{Name: "nuke", To: "friend"}); res.Code != "unsupported" {
		t.Errorf("nuke: %+v", res)
	}
	if f.callCount() != n {
		t.Error("an unsupported action called Twitch")
	}
	if got := s.ActionStatus().Actions; !reflect.DeepEqual(got, []string{"delete", "timeout", "ban", "unban", "warn", "shoutout", "clear-chat", "modes", "raid", "raid-cancel", "announce"}) {
		t.Errorf("actions %v", got)
	}
}

// friendIs answers login lookups: "friend" is 777, any other login 9001.
func friendIs(c call) reply {
	id := "9001"
	if c.query.Get("login") == "friend" {
		id = "777"
	}
	return reply{200, map[string]any{"data": []any{map[string]any{"id": id, "login": c.query.Get("login")}}}, nil}
}

// Shoutouts and announcements go out from the source's room as the
// signed-in moderator; a raid always leaves the signed-in user's own channel.
func TestChannelActionRequests(t *testing.T) {
	f, s := modRig(t)
	f.state(func() { f.users = friendIs })
	bySource := server.Subject{Source: "tw1", Channel: "examplechannel"}
	for _, c := range []struct {
		a              server.Action
		key, query, js string
	}{
		{server.Action{Name: "shoutout", Subject: bySource, To: "friend"}, "POST /helix/chat/shoutouts",
			"from_broadcaster_id=9001&to_broadcaster_id=777&moderator_id=1001", `{}`},
		{server.Action{Name: "shoutout", Subject: byMessage, To: "viewer"}, "POST /helix/chat/shoutouts",
			"from_broadcaster_id=100&to_broadcaster_id=42&moderator_id=1001", `{}`},
		{server.Action{Name: "announce", Subject: byMessage, Text: "Raffle at 9"}, "POST /helix/chat/announcements",
			"broadcaster_id=100&moderator_id=1001", `{"message":"Raffle at 9"}`},
		{server.Action{Name: "announce", Subject: bySource, Text: "hi", Color: "purple"}, "POST /helix/chat/announcements",
			"broadcaster_id=9001&moderator_id=1001", `{"color":"purple","message":"hi"}`},
		{server.Action{Name: "raid", Subject: bySource, To: "friend"}, "POST /helix/raids",
			"from_broadcaster_id=1001&to_broadcaster_id=777", `{}`},
		{server.Action{Name: "raid-cancel"}, "DELETE /helix/raids", "broadcaster_id=1001", `{}`},
	} {
		res, err := s.Act(context.Background(), c.a)
		if err != nil || !res.OK {
			t.Errorf("%s: %+v %v", c.a.Name, res, err)
			continue
		}
		got := f.lastMod(t)
		if got.key != c.key || got.rawQuery != c.query || bodyJSON(got) != c.js {
			t.Errorf("%s: %s ?%s %s\n want %s ?%s %s", c.a.Name, got.key, got.rawQuery, bodyJSON(got), c.key, c.query, c.js)
		}
	}
}

// A raid shows in the state while Twitch counts it down, and goes once it's
// cancelled, once the countdown would have run out, or on signing out.
func TestRaidCountdown(t *testing.T) {
	f := newFake(t, 0)
	var (
		heardMu sync.Mutex
		heard   []*server.Raid
	)
	r := makeSender(t, f, func(o *Options) {
		o.RaidChanged = func(raid *server.Raid) { heardMu.Lock(); heard = append(heard, raid); heardMu.Unlock() }
	})
	s := r.sender
	signInForActions(t, s)
	raid := func() {
		t.Helper()
		if res, err := s.Act(context.Background(), server.Action{Name: "raid", To: "friend"}); err != nil || !res.OK {
			t.Fatalf("raid: %+v %v", res, err)
		}
	}
	raid()
	got := s.ActionStatus().Raid
	if got == nil || got.To != "friend" || got.StartedAt == "" {
		t.Fatalf("pending raid %+v", got)
	}
	if res, _ := s.Act(context.Background(), server.Action{Name: "raid-cancel"}); !res.OK {
		t.Fatalf("cancel: %+v", res)
	}
	if got := s.ActionStatus().Raid; got != nil {
		t.Errorf("cancelled raid still shown: %+v", got)
	}
	raid()
	r.clock.add(raidCountdown + time.Second)
	if got := s.ActionStatus().Raid; got != nil {
		t.Errorf("raid shown after the countdown: %+v", got)
	}
	raid()
	if _, err := s.signOut(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.ActionStatus().Raid; got != nil {
		t.Errorf("raid shown after signing out: %+v", got)
	}
	// the overlay and the dock heard each start and end: start, cancel,
	// start (ran out: nothing to say, the pages count down themselves),
	// start, sign-out
	heardMu.Lock()
	defer heardMu.Unlock()
	var shape []string
	for _, h := range heard {
		if h == nil {
			shape = append(shape, "end")
			continue
		}
		start, err1 := time.Parse(time.RFC3339, h.StartedAt)
		end, err2 := time.Parse(time.RFC3339, h.EndsAt)
		if h.To != "friend" || err1 != nil || err2 != nil || end.Sub(start) != raidCountdown {
			t.Errorf("heard %+v", h)
		}
		shape = append(shape, "start")
	}
	if !reflect.DeepEqual(shape, []string{"start", "end", "start", "start", "end"}) {
		t.Errorf("heard %v", shape)
	}
}

// Twitch's refusals of raids, shoutouts and announcements.
func TestChannelActionAnswers(t *testing.T) {
	f, s := modRig(t)
	for _, c := range []struct {
		name   string
		a      server.Action
		rep    reply
		code   string
		reason string
	}{
		{"raid pending", server.Action{Name: "raid", To: "friend"}, reply{409, map[string]any{"message": "The broadcaster is already in the process of raiding another channel."}, nil},
			"already", "A raid is already counting down — cancel it first."},
		{"raid nowhere", server.Action{Name: "raid", To: "friend"}, reply{404, map[string]any{"message": "The targeted channel was not found."}, nil},
			"not_found", "Twitch has no channel called friend."},
		{"raid refused", server.Action{Name: "raid", To: "friend"}, reply{400, map[string]any{"message": "The targeted channel doesn't allow raids."}, nil},
			"failed", "The targeted channel doesn't allow raids."},
		{"nothing to cancel", server.Action{Name: "raid-cancel"}, reply{404, map[string]any{"message": "no pending raid"}, nil},
			"not_found", "No raid is counting down."},
		{"shoutout offline", server.Action{Name: "shoutout", Subject: byMessage, To: "viewer"}, reply{400, map[string]any{"message": "The broadcaster is not streaming live."}, nil},
			"failed", "The broadcaster is not streaming live."},
		{"announce not a mod", server.Action{Name: "announce", Subject: byMessage, Text: "hi"}, reply{403, map[string]any{"message": "nope"}, nil},
			"not_moderator", "You're not a moderator in examplechannel."},
		{"shoutout cooldown, quiet", server.Action{Name: "shoutout", Subject: byMessage, To: "viewer"}, reply{429, nil, map[string]string{"Ratelimit-Remaining": "799"}},
			"cooldown", "Twitch allows one shoutout every 2 minutes, and one per channel an hour."},
	} {
		f.state(func() { f.mod = func(call) reply { return c.rep } })
		res, err := s.Act(context.Background(), c.a)
		if err != nil || res.OK || res.Code != c.code || res.Reason != c.reason {
			t.Errorf("%s: %+v %v", c.name, res, err)
		}
	}
}

// A shoutout's own cooldown holds off that shoutout, not every Twitch call.
func TestShoutoutCooldownIsNotTheSharedLimit(t *testing.T) {
	f, s := modRig(t)
	f.state(func() {
		f.mod = func(c call) reply {
			if c.key == "POST /helix/chat/shoutouts" {
				return reply{429, map[string]any{"message": "The broadcaster may not give the same broadcaster a Shoutout within 60 minutes."}, map[string]string{"Ratelimit-Remaining": "799"}}
			}
			return reply{204, nil, nil}
		}
	})
	res, _ := s.Act(context.Background(), server.Action{Name: "shoutout", Subject: byMessage, To: "viewer"})
	if res.Code != "cooldown" || res.Reason != "The broadcaster may not give the same broadcaster a Shoutout within 60 minutes." || res.RetryAfter != 0 {
		t.Fatalf("cooldown: %+v", res)
	}
	if res, _ := s.Act(context.Background(), server.Action{Name: "delete", Subject: byMessage}); !res.OK {
		t.Errorf("a delete after a shoutout cooldown: %+v", res)
	}
}

// Get Chat Settings, without moderator_id: the public settings need no scope
// beyond the sign-in. Off is 0 for slow mode and -1 for followers-only.
func TestReadModes(t *testing.T) {
	f := newFake(t, 0)
	s := makeSender(t, f).sender
	sub := server.Subject{Source: "tw1", Channel: "examplechannel"}
	if _, res, err := s.ReadModes(context.Background(), sub); err != nil || res.Code != "not_signed_in" {
		t.Fatalf("signed out: %+v %v", res, err)
	}
	signIn(t, s) // no action scopes: still readable
	m, res, err := s.ReadModes(context.Background(), sub)
	if err != nil || !res.OK || m != (server.ChatModes{Slow: 30, Followers: 10, EmoteOnly: true}) {
		t.Fatalf("read: %+v %+v %v", m, res, err)
	}
	calls := f.find(func(c call) bool { return c.key == "GET /helix/chat/settings" })
	if len(calls) != 1 || calls[0].rawQuery != "broadcaster_id=9001" {
		t.Errorf("asked %+v", calls)
	}
	f.state(func() {
		f.settings = func(call) reply {
			return reply{200, map[string]any{"data": []any{map[string]any{
				"slow_mode": false, "slow_mode_wait_time": nil, "follower_mode": false, "follower_mode_duration": nil,
				"subscriber_mode": true, "emote_mode": false, "unique_chat_mode": true,
			}}}, nil}
		}
	})
	m, res, _ = s.ReadModes(context.Background(), server.Subject{Channel: "examplechannel", RoomID: "100"})
	if !res.OK || m != (server.ChatModes{Followers: -1, Subs: true, Unique: true}) {
		t.Errorf("all off but subs and unique: %+v %+v", m, res)
	}
	f.state(func() {
		f.settings = func(call) reply { return reply{400, map[string]any{"message": "Invalid broadcaster_id"}, nil} }
	})
	if _, res, _ := s.ReadModes(context.Background(), sub); res.OK || res.Code != "failed" || res.Reason != "Invalid broadcaster_id" {
		t.Errorf("refused: %+v", res)
	}
}
