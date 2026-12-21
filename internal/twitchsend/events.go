package twitchsend

// Twitch events (EventSub, #110) use the same sign-in as sending. They need
// more scopes, one per kind of event shown:
//
//	channel.follow v2                                    moderator:read:followers
//	channel.channel_points_custom_reward_redemption.add  channel:read:redemptions
//	channel.channel_points_automatic_reward_redemption.add v2  (the same scope)
//	channel.hype_train.begin / .end v2                   channel:read:hype_train
//	channel.poll.begin / .end v1                         channel:read:polls
//	channel.prediction.begin / .lock / .end v1           channel:read:predictions
//	channel.shoutout.receive v1                          moderator:read:shoutouts
//	channel.charity_campaign.donate v1                   channel:read:charity
//	channel.ad_break.begin v1                            channel:read:ads
//	  https://dev.twitch.tv/docs/eventsub/eventsub-subscription-types/
//
// As with stream info, an ordinary sign-in doesn't ask for them. They are
// asked for when the events toggle starts a sign-in (body.events), and kept
// by every later sign-in once any of them is granted, so signing in again
// from /setup doesn't quietly take them away.
//
// EventsScopes, the default kinds' scopes, are always asked for together.
// The kinds that are off unless turned on one by one (polls, predictions,
// shoutouts, charity donations, ad breaks)
// add their scope only while they're on, so nobody is asked for a
// permission they never wanted.
//
// The EventSub client lives in its own package and never reads secrets.json:
// it gets the token through Authorized and Self below.

import (
	"context"
	"errors"
	"strings"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
)

// EventsScopes is what Twitch events need, space-separated like Scopes.
const EventsScopes = "moderator:read:followers channel:read:redemptions channel:read:hype_train"

// eventsScopes is EventsScopes as a list.
var eventsScopes = strings.Fields(EventsScopes)

// EventKindScopes is the scope each kind of event needs, by config.json's
// kind names, in the order /setup lists them.
var EventKindScopes = []struct{ Kind, Scope string }{
	{"follow", "moderator:read:followers"},
	{"redemption", "channel:read:redemptions"},
	{"hype_train", "channel:read:hype_train"},
	{"poll", "channel:read:polls"},
	{"prediction", "channel:read:predictions"},
	{"shoutout", "moderator:read:shoutouts"},
	{"charity", "channel:read:charity"},
	{"ad_break", "channel:read:ads"},
}

// wantedEventsScopes is what the sign-in should hold for Twitch events:
// EventsScopes, plus the scope of every other kind that's turned on, in
// EventKindScopes order.
func (s *Sender) wantedEventsScopes() []string {
	want := map[string]bool{}
	for _, sc := range eventsScopes {
		want[sc] = true
	}
	for _, k := range s.eventKinds() {
		for _, e := range EventKindScopes {
			if e.Kind == k {
				want[e.Scope] = true
			}
		}
	}
	var out []string
	for _, e := range EventKindScopes {
		if want[e.Scope] {
			out = append(out, e.Scope)
			delete(want, e.Scope)
		}
	}
	return out
}

// askEventsScopes is what a sign-in for events asks for: what's wanted,
// and every events scope already granted, so a kind turned off for now
// keeps its permission.
func (s *Sender) askEventsScopes() []string {
	out := s.wantedEventsScopes()
	have := map[string]bool{}
	for _, sc := range out {
		have[sc] = true
	}
	for _, e := range EventKindScopes {
		if !have[e.Scope] && s.hasScope(e.Scope) {
			out = append(out, e.Scope)
			have[e.Scope] = true
		}
	}
	return out
}

func (s *Sender) hasScope(want string) bool {
	for _, v := range s.scopes() {
		if v == want {
			return true
		}
	}
	return false
}

// MissingEventsScopes is the wanted events scopes the sign-in doesn't hold,
// in EventKindScopes order. Signed out: all of them.
func (s *Sender) MissingEventsScopes() []string {
	var out []string
	for _, sc := range s.wantedEventsScopes() {
		if !s.hasScope(sc) {
			out = append(out, sc)
		}
	}
	return out
}

// hasEventsScopes is every wanted events scope granted.
func (s *Sender) hasEventsScopes() bool { return len(s.MissingEventsScopes()) == 0 }

// hasAnyEventsScope is at least one events scope granted: a later sign-in
// asks for them again.
func (s *Sender) hasAnyEventsScope() bool {
	for _, e := range EventKindScopes {
		if s.hasScope(e.Scope) {
			return true
		}
	}
	return false
}

// eventsWanted is whether the events toggle is on.
func (s *Sender) eventsWanted() bool {
	if s.o.EventKinds != nil {
		return len(s.eventKinds()) > 0
	}
	if s.o.EventsWanted == nil {
		return false
	}
	defer func() { recover() }()
	return s.o.EventsWanted()
}

// eventKinds is the kinds turned on; nil when nobody said.
func (s *Sender) eventKinds() (kinds []string) {
	if s.o.EventKinds == nil {
		return nil
	}
	defer func() {
		if recover() != nil {
			kinds = nil
		}
	}()
	return s.o.EventKinds()
}

// Self is the signed-in user, for packages that act on their own channel.
// scopes is what Twitch granted. ok is false when nobody is signed in.
func (s *Sender) Self() (userID, login string, scopes []string, ok bool) {
	if !s.Status().SignedIn {
		return "", "", nil, false
	}
	t := s.o.Store.Get(section)
	for _, v := range s.scopes() {
		scopes = append(scopes, jsjson.ToString(v))
	}
	return str(t, "userId", ""), str(t, "login", ""), scopes, true
}

// Authorized runs one Twitch API call with the sign-in's access token,
// refreshing it first when it's about to run out, and once more with a
// fresh one if Twitch answers 401.
//
// A 401 that's still there after that is a dead sign-in: it's marked
// expired (sending, stream info and /setup all say so) and the error is
// oauth.ErrSignedOut. The one exception is a 401 that names a scope, which
// Twitch also sends to a live token missing a permission; that response
// comes back as it is. Signed out, it's oauth.ErrSignedOut without calling.
func (s *Sender) Authorized(ctx context.Context, call func(accessToken, clientID string) (oauth.Response, error)) (oauth.Response, error) {
	if !s.Status().SignedIn {
		return oauth.Response{}, oauth.ErrSignedOut
	}
	r, err := s.session.Authorized(ctx, func(t *jsjson.Object) (oauth.Response, error) {
		access, _ := t.Get("accessToken")
		return call(jsjson.ToString(access), s.o.ClientID())
	})
	if err != nil {
		return r, err
	}
	if r.Status == 401 && !hasScopeWord(str(r.JSON, "message", "")) {
		if err := s.session.Expire(); err != nil {
			return r, errors.Join(oauth.ErrSignedOut, err)
		}
		return r, oauth.ErrSignedOut
	}
	return r, nil
}
