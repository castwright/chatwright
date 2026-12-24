package youtubesend

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/secrets"
	"github.com/castwright/chatwright/internal/server"
)

const viewer = "UCviewerviewerviewerview"

// The three messages measured on 2026-12-21: as the chat page had them, and
// as liveChatMessages.list did.
var measured = [][2]string{
	{"ChwKGkNOVHU3NGJ2NDVnREZWUV9yUVlkVUlzb09R", "LCC.EhwKGkNOVHU3NGJ2NDVnREZWUV9yUVlkVUlzb09R"},
	{"ChwKGkNPVEJxWWp2NDVnREZVM2NMUUFkeUpJdm93", "LCC.EhwKGkNPVEJxWWp2NDVnREZVM2NMUUFkeUpJdm93"},
	{"ChwKGkNOWEE1b252NDVnREZkckh3Z1FkaldZSDBR", "LCC.EhwKGkNOWEE1b252NDVnREZkckh3Z1FkaldZSDBR"},
}

func TestDataAPIMessageID(t *testing.T) {
	for _, m := range measured {
		if got, ok := DataAPIMessageID(m[0]); !ok || got != m[1] {
			t.Errorf("%s: %q %v", m[0], got, ok)
		}
	}
	// padding, plain and as the page escapes it: {1: "ab"} is 0a 02 61 62
	for _, id := range []string{"CgJhYg==", "CgJhYg%3D%3D"} {
		if got, ok := DataAPIMessageID(id); !ok || got != "LCC.EgJhYg==" {
			t.Errorf("%s: %q %v", id, got, ok)
		}
	}
	for _, id := range []string{"", "C", "not base64!", "FAKE", measured[0][1], measured[0][1][4:], measured[0][0][:36], "CgJhYmM="} {
		if got, ok := DataAPIMessageID(id); ok {
			t.Errorf("%q converted to %q", id, got)
		}
	}
}

func FuzzDataAPIMessageID(f *testing.F) {
	for _, m := range measured {
		f.Add(m[0])
	}
	f.Add("%3D")
	f.Fuzz(func(t *testing.T, id string) {
		if got, ok := DataAPIMessageID(id); ok && !strings.HasPrefix(got, "LCC.E") {
			t.Errorf("%q → %q", id, got)
		}
	})
}

func subject() server.Subject {
	return server.Subject{Source: "bbbb2222", Channel: "Example Channel", UserKey: viewer, UserID: viewer, MessageID: measured[0][0], VideoID: video, OwnerID: "UCownerownerownerownerow"}
}

func (r *rig) act(t *testing.T, a server.Action) server.SendResult {
	t.Helper()
	res, err := r.sender.Act(context.Background(), a)
	if err != nil {
		t.Fatalf("%s: %v", a.Name, err)
	}
	return res
}

func (r *rig) lastCall(key string) call {
	c := r.g.find(func(c call) bool { return c.key == key })
	if len(c) == 0 {
		return call{}
	}
	return c[len(c)-1]
}

const (
	postBan   = "POST /youtube/v3/liveChat/bans"
	deleteBan = "DELETE /youtube/v3/liveChat/bans"
	deleteMsg = "DELETE /youtube/v3/liveChat/messages"
)

func (r *rig) spent() int { return r.sender.ActionStatus().Quota.UsedToday }

func TestBanAndTimeoutRequests(t *testing.T) {
	r := setup(t, true)
	before := r.spent()
	if res := r.act(t, server.Action{Name: "ban", Subject: subject()}); !res.OK || res.Reason != "" {
		t.Fatalf("ban: %+v", res)
	}
	want := map[string]any{"snippet": map[string]any{"liveChatId": "FAKE_LIVE_CHAT_ID", "type": "permanent", "bannedUserDetails": map[string]any{"channelId": viewer}}}
	if c := r.lastCall(postBan); !reflect.DeepEqual(c.body, want) || c.query.Get("part") != "snippet" {
		t.Errorf("ban sent %v %v", c.query, c.body)
	}
	if got := r.spent() - before; got != CostVideosList+CostBan {
		t.Errorf("ban used %d", got)
	}
	before = r.spent()
	if res := r.act(t, server.Action{Name: "timeout", Seconds: 300, Subject: subject()}); !res.OK {
		t.Fatalf("timeout: %+v", res)
	}
	sn := r.lastCall(postBan).body["snippet"].(map[string]any)
	if sn["type"] != "temporary" || sn["banDurationSeconds"] != "300" {
		t.Errorf("timeout sent %v", sn)
	}
	if got := r.spent() - before; got != CostBan { // the chat ID is known by now
		t.Errorf("timeout used %d", got)
	}
}

// Unbanning uses the ID the ban came back with, after a restart too, and
// only on the channel it was made on.
func TestUnbanUsesTheBansOwnID(t *testing.T) {
	r := setup(t, true)
	unban := server.Action{Name: "unban", Subject: subject()}
	none := func(when string) {
		t.Helper()
		n := r.g.count(deleteBan)
		if res := r.act(t, unban); res.Code != "not_found" || !strings.Contains(res.Reason, "YouTube Studio") {
			t.Errorf("%s: %+v", when, res)
		}
		if r.g.count(deleteBan) != n {
			t.Errorf("%s: asked YouTube anyway", when)
		}
	}
	none("never banned")
	r.act(t, server.Action{Name: "timeout", Seconds: 10, Subject: subject()})
	none("only timed out") // YouTube can't lift a timeout
	r.act(t, server.Action{Name: "ban", Subject: subject()})
	// a refresh rewrites the sign-in's section; the ban must survive it
	if _, err := r.sender.session.Refresh(context.Background()); err != nil {
		t.Fatal(err)
	}
	r.sender = New(Options{Store: secrets.New(r.file, secrets.Options{}), Endpoints: r.g.endpoints(), Now: r.clock.now, Sleep: r.clock.sleep})
	// a source gets a new ID on every start
	unban.Subject.Source = "dddd4444"
	elsewhere := unban
	elsewhere.Subject.OwnerID = "UCanotheranotheranothera"
	if res := r.act(t, elsewhere); res.Code != "not_found" {
		t.Errorf("another channel: %+v", res)
	}
	if res := r.act(t, unban); !res.OK {
		t.Fatalf("unban: %+v", res)
	}
	if c := r.lastCall(deleteBan); c.query.Get("id") != "FAKE_BAN_1" {
		t.Errorf("unban sent %v", c.query)
	}
	none("already unbanned")
}

// YouTube takes an unban a few seconds after its ban and does nothing (#234).
func TestUnbanWaitsUntilTheBanHasTaken(t *testing.T) {
	r := setup(t, true)
	var slept time.Duration
	r.sender.o.Sleep = func(_ context.Context, d time.Duration) error {
		if r.g.count(deleteBan) != 0 {
			t.Error("asked YouTube before the wait")
		}
		slept += d
		r.clock.add(d)
		return nil
	}
	ban, unban := server.Action{Name: "ban", Subject: subject()}, server.Action{Name: "unban", Subject: subject()}
	try := func(when string, want time.Duration) {
		t.Helper()
		slept = 0
		if res := r.act(t, unban); !res.OK {
			t.Errorf("%s: %+v", when, res)
		}
		if slept != want {
			t.Errorf("%s: waited %v, want %v", when, slept, want)
		}
		r.edit(func() { r.g.calls = nil })
	}
	r.act(t, ban)
	r.clock.add(3 * time.Second)
	try("3 s after", unbanHold-3*time.Second)
	r.act(t, ban)
	r.clock.add(unbanHold)
	try("late enough", 0)

	// a quick restart: how old the ban is isn't known, so it's held from the start
	r.act(t, ban)
	opts := r.sender.o
	opts.Store = secrets.New(r.file, secrets.Options{})
	r.sender = New(opts)
	r.clock.add(2 * time.Second)
	try("after a restart", unbanHold-2*time.Second)

	// given up on, it can still be lifted later
	r.act(t, ban)
	r.sender.o.Sleep = sleep
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.sender.Act(ctx, unban); err == nil || r.g.count(deleteBan) != 0 {
		t.Errorf("cancelled: %v, %d sent", err, r.g.count(deleteBan))
	}
	r.clock.add(unbanHold)
	if res := r.act(t, unban); !res.OK {
		t.Errorf("tried again: %+v", res)
	}

	// signed out, or lifted from another page, during the wait
	r.act(t, ban)
	n := r.g.count(deleteBan)
	r.sender.o.Sleep = func(ctx context.Context, d time.Duration) error {
		r.clock.add(d)
		return r.sender.rememberBan(banKey(subject()), "")
	}
	if res := r.act(t, unban); res.Code != "already" || r.g.count(deleteBan) != n {
		t.Errorf("gone meanwhile: %+v", res)
	}
}

func TestBansAreForgottenOnSignOutAndCapped(t *testing.T) {
	r := setup(t, true)
	full := jsjson.NewObject()
	for i := range maxBans {
		full.Set(fmt.Sprintf("s:%d", i), "x")
	}
	if err := r.sender.o.Store.Set(bansSection, full); err != nil {
		t.Fatal(err)
	}
	r.sender.rememberBan("s:new", "x")
	b := r.sender.o.Store.Get(bansSection)
	if b.Len() != maxBans || b.Has("s:0") || !b.Has("s:1") || !b.Has("s:new") {
		t.Errorf("%d bans kept, oldest gone: %v", b.Len(), !b.Has("s:0"))
	}
	r.app.post(t, "/api/setup/youtube/signout", map[string]any{}, nil)
	raw, _ := os.ReadFile(r.file)
	if strings.Contains(string(raw), bansSection) {
		t.Errorf("left after sign-out: %s", raw)
	}
}

func TestDeleteMessage(t *testing.T) {
	r := setup(t, true)
	before := r.spent()
	sub := subject()
	sub.VideoID = "" // deleting needs no live stream
	if res := r.act(t, server.Action{Name: "delete", Subject: sub}); !res.OK {
		t.Fatalf("delete: %+v", res)
	}
	if got := r.lastCall(deleteMsg).query.Get("id"); got != measured[0][1] {
		t.Errorf("asked to delete %q", got)
	}
	if got := r.spent() - before; got != CostDeleteMessage {
		t.Errorf("used %d", got)
	}
	// the engine's feed already has the Data API's ID
	sub.MessageID, sub.DataAPI = "LCC.whatever", true
	r.act(t, server.Action{Name: "delete", Subject: sub})
	if got := r.lastCall(deleteMsg).query.Get("id"); got != "LCC.whatever" {
		t.Errorf("engine's ID became %q", got)
	}
	n := r.g.count(deleteMsg)
	sub.MessageID, sub.DataAPI = "odd", false
	if res := r.act(t, server.Action{Name: "delete", Subject: sub}); res.Code != "unsupported" || r.g.count(deleteMsg) != n {
		t.Errorf("an ID of another shape: %+v", res)
	}
}

func TestActionRefusals(t *testing.T) {
	r := setup(t, true)
	answer := func(rep reply) { r.edit(func() { r.g.moderate = func(call) reply { return rep } }) }
	ban := server.Action{Name: "ban", Subject: subject()}
	del := server.Action{Name: "delete", Subject: subject()}
	for _, c := range []struct {
		a    server.Action
		rep  reply
		code string
	}{
		{ban, gErr(403, "insufficientPermissions", "No."), "not_moderator"},
		{ban, gErr(403, "forbidden", "No."), "not_moderator"},
		{ban, gErr(403, "somethingElse", "Google's words."), "somethingElse"},
		{ban, gErr(404, "liveChatNotFound", "Gone."), "liveChatNotFound"},
		{del, gErr(404, "liveChatMessageNotFound", "Gone."), "not_found"},
		{ban, reply{500, nil}, "rejected"},
	} {
		answer(c.rep)
		if res := r.act(t, c.a); res.OK || res.Code != c.code || res.Reason == "" {
			t.Errorf("%s, HTTP %d: %+v, want %s", c.a.Name, c.rep.status, res, c.code)
		}
	}
	if r.saved(t)["refreshToken"] == nil {
		t.Error("a refusal ended the sign-in")
	}

	n := r.g.total()
	own, offline, nobody := ban, ban, ban
	own.Subject.UserID = channelID
	offline.Subject.VideoID = ""
	nobody.Subject.UserID = ""
	for a, code := range map[*server.Action]string{&own: "failed", &offline: "not_live", &nobody: "not_found"} {
		if res := r.act(t, *a); res.Code != code {
			t.Errorf("want %s: %+v", code, res)
		}
	}
	if r.g.total() != n {
		t.Error("something that couldn't work reached Google")
	}

	// a ban YouTube has forgotten already is as good as unbanned
	answer(reply{200, map[string]any{"id": "B"}})
	r.act(t, ban)
	answer(gErr(404, "liveChatBanNotFound", "Gone."))
	if res := r.act(t, server.Action{Name: "unban", Subject: subject()}); res.Code != "already" {
		t.Errorf("unban: %+v", res)
	}

	// one budget: running out on a ban stops everything until the reset
	answer(gErr(403, "quotaExceeded", "Quota."))
	if res := r.act(t, ban); res.Code != "quota_exhausted" || res.RetryAfter == 0 {
		t.Errorf("quota: %+v", res)
	}
	n = r.g.total()
	if res := r.act(t, del); res.Code != "quota_exhausted" || r.g.total() != n || !r.sender.ActionStatus().Quota.Exhausted {
		t.Errorf("after the quota: %+v", res)
	}
	if res, _ := r.sender.Send(context.Background(), "hi", target); res.Code != "quota_exhausted" {
		t.Errorf("replies: %+v", res)
	}
}

func TestActionStatusAndSignedOut(t *testing.T) {
	r := setup(t, false)
	st := r.sender.ActionStatus()
	if st.SignedIn || len(st.Missing) != 0 || !reflect.DeepEqual(st.Actions, []string{"delete", "timeout", "ban", "unban"}) {
		t.Errorf("status %+v", st)
	}
	if want := map[string]int{"ban": 200, "timeout": 200, "unban": 200, "delete": 20}; !reflect.DeepEqual(st.Quota.Costs, want) || st.Quota.Daily != 10000 {
		t.Errorf("quota %+v", st.Quota)
	}
	n := r.g.total()
	if res := r.act(t, server.Action{Name: "ban", Subject: subject()}); res.Code != "not_signed_in" || r.g.total() != n {
		t.Errorf("signed out: %+v", res)
	}
	if r.setupState(t)["actionsWanted"] != false {
		t.Error("on by default")
	}
	r.sender.o.ActionsWanted = func() bool { return true }
	if r.setupState(t)["actionsWanted"] != true {
		t.Error("the switch doesn't reach /setup")
	}
	r.sender.o.ActionsWanted = func() bool { panic("boom") }
	if r.sender.actionsWanted() {
		t.Error("a panic reads as on")
	}
}

// With no channel ID from the watch page, a ban is kept by source, which
// lasts until a restart.
func TestBanKeyWithoutAnOwner(t *testing.T) {
	sub := subject()
	if got := banKey(sub); got != sub.OwnerID+":"+viewer {
		t.Errorf("with an owner: %s", got)
	}
	sub.OwnerID = ""
	if got := banKey(sub); got != "bbbb2222:"+viewer {
		t.Errorf("without: %s", got)
	}
}
