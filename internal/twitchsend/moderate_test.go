package twitchsend

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"github.com/castwright/duplexchat/internal/server"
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

// Signed out, or an action this build doesn't do yet: an answer, nothing
// sent.
func TestModerationSignedOutAndUnsupported(t *testing.T) {
	f := newFake(t, 0)
	s := makeSender(t, f).sender
	res, err := s.Act(context.Background(), server.Action{Name: "ban", Subject: byMessage})
	if err != nil || res.Code != "not_signed_in" {
		t.Errorf("signed out: %+v %v", res, err)
	}
	signInForActions(t, s)
	n := f.callCount()
	for _, name := range []string{"raid", "raid-cancel", "shoutout", "announce"} {
		if res, _ := s.Act(context.Background(), server.Action{Name: name, To: "friend"}); res.Code != "unsupported" {
			t.Errorf("%s: %+v", name, res)
		}
	}
	if f.callCount() != n {
		t.Error("an unsupported action called Twitch")
	}
	if got := s.ActionStatus().Actions; !reflect.DeepEqual(got, []string{"delete", "timeout", "ban", "unban", "warn", "clear-chat", "modes"}) {
		t.Errorf("actions %v", got)
	}
}
