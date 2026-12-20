package twitchsend

// Channel actions (#109) use the same sign-in as sending. They need seven
// more scopes, asked for all together so turning them on is one sign-in
// again, not one per feature:
//
//	ban, timeout, unban          moderator:manage:banned_users
//	delete, clear chat           moderator:manage:chat_messages
//	warn                         moderator:manage:warnings
//	slow, followers, subs, …     moderator:manage:chat_settings
//	shoutout                     moderator:manage:shoutouts
//	announce                     moderator:manage:announcements
//	raid, cancel a raid          channel:manage:raids
//
// As with stream info and Twitch events, an ordinary sign-in doesn't ask for
// them. They're asked for while channel actions are on, or when /setup's
// grant button starts a sign-in (body.actions), and kept by every later
// sign-in once any of them is granted, so signing in again doesn't quietly
// take them away. Turning channel actions off revokes nothing; signing out
// does.

import "github.com/castwright/duplexchat/internal/server"

// actionsReady says /setup may show the channel actions switch. It stays
// false until Twitch's actions themselves are built (plan todo 4), so a
// release in between doesn't offer a switch that does nothing.
var actionsReady = false

// ActionScopes is what channel actions need, in the order /setup lists them.
var ActionScopes = []string{
	"moderator:manage:banned_users",
	"moderator:manage:chat_messages",
	"moderator:manage:warnings",
	"moderator:manage:chat_settings",
	"moderator:manage:shoutouts",
	"moderator:manage:announcements",
	"channel:manage:raids",
}

// actionsWanted is whether channel actions are on for Twitch.
func (s *Sender) actionsWanted() (on bool) {
	if s.o.ActionsWanted == nil {
		return false
	}
	defer func() {
		if recover() != nil {
			on = false
		}
	}()
	return s.o.ActionsWanted()
}

// MissingActionScopes is the action scopes the sign-in doesn't hold, in
// ActionScopes order. Signed out: all of them.
func (s *Sender) MissingActionScopes() []string {
	var out []string
	for _, sc := range ActionScopes {
		if !s.hasScope(sc) {
			out = append(out, sc)
		}
	}
	return out
}

// heldActionScopes is the action scopes the sign-in holds.
func (s *Sender) heldActionScopes() []string {
	var out []string
	for _, sc := range ActionScopes {
		if s.hasScope(sc) {
			out = append(out, sc)
		}
	}
	return out
}

// askActionScopes says whether a sign-in asks for ActionScopes: the grant
// button asked, channel actions are on, or any of them is already granted.
func (s *Sender) askActionScopes(asked bool) bool {
	return asked || s.actionsWanted() || len(s.heldActionScopes()) > 0
}

// ActionStatus is the sign-in as channel actions see it, for
// /api/act/state.
func (s *Sender) ActionStatus() server.ActionStatus {
	st := server.ActionStatus{SignedIn: s.Status().SignedIn, Missing: s.MissingActionScopes()}
	for _, a := range []string{"delete", "timeout", "ban", "unban", "warn", "clear-chat", "modes"} {
		if moderation[a] {
			st.Actions = append(st.Actions, a)
		}
	}
	if st.Missing == nil {
		st.Missing = []string{}
	}
	return st
}
