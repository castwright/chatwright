package twitchsend

import (
	"reflect"
	"strings"
	"testing"

	"github.com/castwright/duplexchat/internal/server"
)

func toAnyList(l []string) []any {
	out := make([]any, len(l))
	for i, v := range l {
		out[i] = v
	}
	return out
}

var actionScopes = strings.Join(ActionScopes, " ")

func signInForActions(t *testing.T, s *Sender) {
	t.Helper()
	if code, body := setup(t, s, "signin", `{"actions":true}`); code != 200 {
		t.Fatalf("signin: %d %v", code, body)
	}
	waitFor(t, "the action scopes", func() bool { return len(s.MissingActionScopes()) == 0 })
}

// An ordinary sign-in doesn't ask for them; the grant button does, and
// every later sign-in keeps them, alongside info and events.
func TestActionScopesAskedForOnlyWhenWantedAndKept(t *testing.T) {
	f := newFake(t, 1)
	r := makeSender(t, f)
	s := r.sender
	signIn(t, s)
	if got := f.deviceScopes(); got[0] != "user:write:chat" {
		t.Fatalf("ordinary sign-in asked for %q", got[0])
	}
	if st := s.ActionStatus(); !st.SignedIn || !reflect.DeepEqual(st.Missing, ActionScopes) {
		t.Fatalf("status %+v", st)
	}
	signInForActions(t, s)
	if got := f.deviceScopes(); got[1] != "user:write:chat "+actionScopes {
		t.Fatalf("grant asked for %q", got[1])
	}
	st := state(t, s)
	if !reflect.DeepEqual(st["heldActionScopes"], toAnyList(ActionScopes)) || len(st["missingActionScopes"].([]any)) != 0 {
		t.Fatalf("state %v", st)
	}
	if st := s.ActionStatus(); !reflect.DeepEqual(st, server.ActionStatus{SignedIn: true, Missing: []string{}}) {
		t.Fatalf("status %+v", st)
	}
	// a plain sign-in again, and the info panel's: still asked for
	signIn(t, s)
	signInForInfo(t, s)
	got := f.deviceScopes()
	if got[2] != "user:write:chat "+actionScopes || got[3] != "user:write:chat "+InfoScope+" "+actionScopes {
		t.Fatalf("later sign-ins asked for %q, %q", got[2], got[3])
	}
	// events and actions together
	signInForEvents(t, s)
	if got := f.deviceScopes()[4]; got != everything+" "+actionScopes {
		t.Fatalf("events sign-in asked for %q", got)
	}
}

// With channel actions switched on, the first sign-in asks for them without
// the grant button; a panic in the switch is contained and means off.
func TestActionScopesAskedForWhileOn(t *testing.T) {
	f := newFake(t, 1)
	on := true
	r := makeSender(t, f, func(o *Options) { o.ActionsWanted = func() bool { return on } })
	s := r.sender
	if st := state(t, s); st["actionsWanted"] != true {
		t.Fatalf("state %v", st)
	}
	signIn(t, s)
	if got := f.deviceScopes()[0]; got != "user:write:chat "+actionScopes {
		t.Fatalf("asked for %q", got)
	}
	// a partial grant is reported, scope by scope
	setSavedScopes(t, r, []any{"user:write:chat", "moderator:manage:banned_users"})
	if got := s.MissingActionScopes(); !reflect.DeepEqual(got, ActionScopes[1:]) {
		t.Fatalf("missing %v", got)
	}
	if st := state(t, s); !reflect.DeepEqual(st["heldActionScopes"], []any{"moderator:manage:banned_users"}) {
		t.Fatalf("held %v", st["heldActionScopes"])
	}
	panicky := makeSender(t, newFake(t, 1), func(o *Options) { o.ActionsWanted = func() bool { panic("boom") } }).sender
	if st := state(t, panicky); st["actionsWanted"] != false {
		t.Fatalf("panic: %v", st["actionsWanted"])
	}
}

// Signed out: not signed in, everything missing.
func TestActionStatusSignedOut(t *testing.T) {
	s := makeSender(t, newFake(t, 1)).sender
	if st := s.ActionStatus(); st.SignedIn || !reflect.DeepEqual(st.Missing, ActionScopes) {
		t.Fatalf("%+v", st)
	}
	var _ server.ActionStater = s
}
