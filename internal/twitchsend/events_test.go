package twitchsend

// Twitch events' half of the sign-in (#110): the scopes, and the narrow
// token access the EventSub client gets. No real Twitch involved.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
)

const (
	chatAndEvents = "user:write:chat " + EventsScopes
	everything    = "user:write:chat " + InfoScope + " " + EventsScopes
)

func signInForEvents(t *testing.T, s *Sender) {
	t.Helper()
	if code, body := setup(t, s, "signin", `{"events":true}`); code != 200 {
		t.Fatalf("signin: %d %v", code, body)
	}
	waitFor(t, "the events scopes", s.hasEventsScopes)
}

// setSavedScopes rewrites what the sign-in on disk says Twitch granted.
func setSavedScopes(t *testing.T, r *rig, scopes []any) {
	t.Helper()
	b, err := os.ReadFile(r.file)
	if err != nil {
		t.Fatal(err)
	}
	var saved map[string]map[string]any
	if err := json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	saved["twitch"]["scopes"] = scopes
	b, _ = json.Marshal(saved)
	if err := os.WriteFile(r.file, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEventsScopesAreTheThreeEventSubNeeds(t *testing.T) {
	want := []string{"moderator:read:followers", "channel:read:redemptions", "channel:read:hype_train"}
	if !reflect.DeepEqual(strings.Fields(EventsScopes), want) {
		t.Fatalf("EventsScopes = %q", EventsScopes)
	}
}

func TestEventsAnOrdinarySignInDoesNotAskForThem(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	s := r.sender
	if got := s.MissingEventsScopes(); len(got) != 3 {
		t.Fatalf("signed out, missing %v", got)
	}
	signIn(t, s)
	if got := f.deviceScopes(); got[0] != "user:write:chat" {
		t.Fatalf("asked for %q", got[0])
	}
	if got := s.MissingEventsScopes(); !reflect.DeepEqual(got, strings.Fields(EventsScopes)) {
		t.Fatalf("missing %v", got)
	}
	st := state(t, s)
	if st["hasEventsScopes"] != false || len(st["missingEventsScopes"].([]any)) != 3 {
		t.Fatalf("state %v", st)
	}
}

func TestEventsTheTogglesSignInAsksForThemAndLaterSignInsKeepThem(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	s := r.sender
	signIn(t, s)
	signInForEvents(t, s)
	if got := f.deviceScopes(); got[1] != chatAndEvents {
		t.Fatalf("asked for %q", got[1])
	}
	polls := f.find(func(c call) bool { return c.key == "POST /oauth2/token" && c.body["device_code"] != nil })
	if got := polls[len(polls)-1].body["scopes"]; got != chatAndEvents {
		t.Fatalf("poll scopes %q", got)
	}
	if got := r.saved(t)["scopes"]; !reflect.DeepEqual(got, []any{"user:write:chat", "moderator:read:followers", "channel:read:redemptions", "channel:read:hype_train"}) {
		t.Fatalf("saved scopes %v", got)
	}
	st := state(t, s)
	if st["hasEventsScopes"] != true || len(st["missingEventsScopes"].([]any)) != 0 || st["hasInfoScope"] != false {
		t.Fatalf("state %v", st)
	}

	// a refresh doesn't lose them
	if _, err := s.session.Tokens(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	if !s.hasEventsScopes() {
		t.Fatal("lost the scopes in a refresh")
	}

	// the stream info panel's sign-in keeps them and adds its own
	signInForInfo(t, s)
	if got := f.deviceScopes(); got[2] != everything {
		t.Fatalf("asked for %q", got[2])
	}
	if !s.hasEventsScopes() || !s.hasInfoScope() {
		t.Fatal("lost a permission")
	}

	// signing in again from /setup keeps asking for all of it
	setup(t, s, "signin", "{}")
	if got := f.deviceScopes(); got[3] != everything {
		t.Fatalf("asked for %q", got[3])
	}

	// after a deliberate sign-out it's back to chat only
	setup(t, s, "cancel", "")
	setup(t, s, "signout", "{}")
	signIn(t, s)
	if got := f.deviceScopes(); got[4] != "user:write:chat" {
		t.Fatalf("asked for %q", got[4])
	}
}

func TestEventsAPartialGrantIsReportedAndTheNextSignInAsksForAll(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	s := r.sender
	signIn(t, s)
	// Twitch granted one of the three (say the user's app was set up
	// before the others were asked for).
	setSavedScopes(t, r, []any{"user:write:chat", "channel:read:redemptions"})
	if got := s.MissingEventsScopes(); !reflect.DeepEqual(got, []string{"moderator:read:followers", "channel:read:hype_train"}) {
		t.Fatalf("missing %v", got)
	}
	if s.hasEventsScopes() {
		t.Fatal("hasEventsScopes with two missing")
	}
	setup(t, s, "signin", "{}")
	if got := f.deviceScopes(); got[1] != chatAndEvents {
		t.Fatalf("asked for %q", got[1])
	}
}

func TestEventsASignInFromBeforeScopesWereRecordedHasNone(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	signIn(t, r.sender)
	setSavedScopes(t, r, nil)
	if got := r.sender.MissingEventsScopes(); len(got) != 3 {
		t.Fatalf("missing %v", got)
	}
}

func TestEventsWantedIsShownOnSetupAndAPanicIsContained(t *testing.T) {
	f := newFake(t, 1)
	on := false
	s := makeSender(t, f, func(o *Options) { o.EventsWanted = func() bool { return on } }).sender
	if state(t, s)["eventsWanted"] != false {
		t.Fatal("eventsWanted while off")
	}
	on = true
	if state(t, s)["eventsWanted"] != true {
		t.Fatal("eventsWanted while on")
	}
	s = makeSender(t, f, func(o *Options) { o.EventsWanted = func() bool { panic("boom") } }).sender
	if state(t, s)["eventsWanted"] != false {
		t.Fatal("a panicking EventsWanted counted as on")
	}
}

func TestSelfIsTheSignedInUser(t *testing.T) {
	f := newFake(t, 1)
	s := makeSender(t, f).sender
	if _, _, _, ok := s.Self(); ok {
		t.Fatal("Self while signed out")
	}
	signInForEvents(t, s)
	id, login, scopes, ok := s.Self()
	if !ok || id != "1001" || login != "example_user" || !reflect.DeepEqual(scopes, strings.Fields(chatAndEvents)) {
		t.Fatalf("Self = %q %q %v %v", id, login, scopes, ok)
	}
	setup(t, s, "signout", "{}")
	if _, _, _, ok := s.Self(); ok {
		t.Fatal("Self after sign-out")
	}
}

// whoAmI is a Helix call made the way the EventSub client will make its own.
func whoAmI(f *fakeTwitch, calls *int) func(string, string) (oauth.Response, error) {
	return func(access, client string) (oauth.Response, error) {
		*calls++
		req, _ := http.NewRequest(http.MethodGet, f.base()+"/helix/users", nil)
		req.Header.Set("authorization", "Bearer "+access)
		req.Header.Set("client-id", client)
		return oauth.Fetch(context.Background(), nil, req, 0)
	}
}

func TestAuthorizedGivesTheCurrentTokenAndRefreshesItFirstWhenStale(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	s := r.sender
	calls := 0
	if _, err := s.Authorized(t.Context(), whoAmI(f, &calls)); !errors.Is(err, oauth.ErrSignedOut) || calls != 0 {
		t.Fatalf("signed out: %v, %d calls", err, calls)
	}
	signIn(t, s)
	resp, err := s.Authorized(t.Context(), whoAmI(f, &calls))
	if err != nil || resp.Status != 200 || calls != 1 {
		t.Fatalf("Authorized = %d, %v, %d calls", resp.Status, err, calls)
	}
	if got := jsjson.ToString(get(first(resp.JSON), "id")); got != "1001" {
		t.Fatalf("id %q", got)
	}
	// past the access token's expiry: refreshed before the call, not after
	// a 401
	r.clock.add(5 * time.Hour)
	before := f.refreshes()
	resp, err = s.Authorized(t.Context(), whoAmI(f, &calls))
	if err != nil || resp.Status != 200 || calls != 2 || f.refreshes() != before+1 {
		t.Fatalf("stale: %d, %v, %d calls, %d refreshes", resp.Status, err, calls, f.refreshes()-before)
	}
}

func TestAuthorizedA401AfterTheRetryIsADeadSignIn(t *testing.T) {
	f := newFake(t, 1)
	s := makeSender(t, f).sender
	signIn(t, s)
	calls := 0
	dead := func(string, string) (oauth.Response, error) {
		calls++
		return oauth.Response{Status: 401, JSON: jsjson.NewObject().Set("message", "Invalid OAuth token")}, nil
	}
	_, err := s.Authorized(t.Context(), dead)
	if !errors.Is(err, oauth.ErrSignedOut) || calls != 2 {
		t.Fatalf("err %v after %d calls, want ErrSignedOut after 2", err, calls)
	}
	if st := s.Status(); st.SignedIn || st.Detail != Expired {
		t.Fatalf("status %+v", st)
	}
}

func TestAuthorizedAMissingScope401IsNotADeadSignIn(t *testing.T) {
	f := newFake(t, 1)
	s := makeSender(t, f).sender
	signIn(t, s)
	scope := func(string, string) (oauth.Response, error) {
		return oauth.Response{Status: 401, JSON: jsjson.NewObject().Set("message", "Missing Scope: moderator:read:followers")}, nil
	}
	resp, err := s.Authorized(t.Context(), scope)
	if err != nil || resp.Status != 401 {
		t.Fatalf("Authorized = %d, %v", resp.Status, err)
	}
	if !s.Status().SignedIn {
		t.Fatal("a missing scope signed me out")
	}
	// a 403 is passed back as it is too
	resp, err = s.Authorized(t.Context(), func(string, string) (oauth.Response, error) {
		return oauth.Response{Status: 403}, nil
	})
	if err != nil || resp.Status != 403 || !s.Status().SignedIn {
		t.Fatalf("403: %d, %v", resp.Status, err)
	}
}

func TestAuthorizedPassesTheCallsOwnErrorBack(t *testing.T) {
	f := newFake(t, 1)
	s := makeSender(t, f).sender
	signIn(t, s)
	boom := errors.New("network down")
	if _, err := s.Authorized(t.Context(), func(string, string) (oauth.Response, error) {
		return oauth.Response{}, boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err %v", err)
	}
	if !s.Status().SignedIn {
		t.Fatal("a network error signed me out")
	}
}

// Kinds that are off unless turned on one by one (polls, predictions) add
// their own permission only while they're on; one turned off again keeps
// what was granted, and /setup names only what's wanted and missing.
func TestEventsAnOptInKindAsksForItsOwnScope(t *testing.T) {
	f := newFake(t, 1)
	kinds := []string{"follow", "redemption", "hype_train"}
	r := makeSender(t, f, func(o *Options) { o.EventKinds = func() []string { return kinds } })
	s := r.sender
	signIn(t, s)
	signInForEvents(t, s)
	if got := f.deviceScopes(); got[1] != chatAndEvents {
		t.Fatalf("defaults asked for %q", got[1])
	}
	st := state(t, s)
	if st["eventsScopes"] != EventsScopes || st["eventsWanted"] != true {
		t.Fatalf("state %v", st)
	}

	kinds = []string{"follow", "poll", "prediction"}
	if got := s.MissingEventsScopes(); !reflect.DeepEqual(got, []string{"channel:read:polls", "channel:read:predictions"}) {
		t.Fatalf("missing %v", got)
	}
	st = state(t, s)
	if st["eventsScopes"] != EventsScopes+" channel:read:polls channel:read:predictions" || st["hasEventsScopes"] != false {
		t.Fatalf("state %v", st)
	}
	setup(t, s, "signin", `{"events":true}`)
	waitFor(t, "the poll scopes", s.hasEventsScopes)
	if got := f.deviceScopes(); got[2] != chatAndEvents+" channel:read:polls channel:read:predictions" {
		t.Fatalf("asked for %q", got[2])
	}

	// predictions off: not wanted, but a sign-in keeps the permission
	kinds = []string{"poll"}
	if got := strings.Join(s.wantedEventsScopes(), " "); got != EventsScopes+" channel:read:polls" {
		t.Fatalf("wanted %q", got)
	}
	setup(t, s, "signin", "{}")
	if got := f.deviceScopes(); got[3] != chatAndEvents+" channel:read:polls channel:read:predictions" {
		t.Fatalf("asked for %q", got[3])
	}
	if got := state(t, s)["heldEventsScopes"]; !reflect.DeepEqual(got, []any{"moderator:read:followers", "channel:read:redemptions", "channel:read:hype_train", "channel:read:polls", "channel:read:predictions"}) {
		t.Fatalf("held %v", got)
	}

	// unknown kinds ask for nothing; a panic is everything off
	kinds = []string{"something_new"}
	if got := strings.Join(s.wantedEventsScopes(), " "); got != EventsScopes {
		t.Fatalf("wanted %q", got)
	}
	s = makeSender(t, f, func(o *Options) { o.EventKinds = func() []string { panic("boom") } }).sender
	if state(t, s)["eventsWanted"] != false || strings.Join(s.wantedEventsScopes(), " ") != EventsScopes {
		t.Fatal("a panicking EventKinds wasn't contained")
	}
}
