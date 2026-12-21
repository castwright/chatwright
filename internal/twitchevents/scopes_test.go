package twitchevents

import (
	"testing"

	"github.com/castwright/chatwright/internal/config"
	"github.com/castwright/chatwright/internal/twitchsend"
)

// The sign-in asks for the scope each kind subscribes with: one table in
// twitchsend, one here, kept in step. And every default kind is one this
// version shows.
func TestScopesMatchTheSignIn(t *testing.T) {
	signIn := map[string]string{}
	for _, e := range twitchsend.EventKindScopes {
		signIn[e.Kind] = e.Scope
	}
	for _, s := range subs {
		if signIn[s.kind] != s.scope {
			t.Errorf("%s (%s) subscribes with %s, the sign-in asks for %q", s.typ, s.kind, s.scope, signIn[s.kind])
		}
	}
	for k := range signIn {
		if len(subByKind[k]) == 0 {
			t.Errorf("the sign-in asks for %s's scope, but nothing here subscribes to it", k)
		}
	}
	for _, k := range config.DefaultTwitchEvents {
		if len(subByKind[k]) == 0 {
			t.Errorf("default kind %s isn't shown", k)
		}
	}
}
