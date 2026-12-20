package twitchsend

// Twitch moderation for channel actions (#109), through Helix. Twitch no
// longer takes typed chat commands like /ban; these are the endpoints:
//
//	ban, timeout   POST   /helix/moderation/bans      moderator:manage:banned_users
//	unban          DELETE /helix/moderation/bans      moderator:manage:banned_users
//	delete, clear  DELETE /helix/moderation/chat      moderator:manage:chat_messages
//	warn           POST   /helix/moderation/warnings  moderator:manage:warnings
//	modes          PATCH  /helix/chat/settings        moderator:manage:chat_settings
//	  https://dev.twitch.tv/docs/api/reference/
//
// moderator_id is always the signed-in user: the owner acting on their own
// channel, or a moderator acting on one they moderate. A removed message
// isn't taken off the overlay here: Twitch's own CLEARMSG / CLEARCHAT does
// that, as for any other mod's action, so there's one path.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/castwright/duplexchat/internal/jsjson"
	"github.com/castwright/duplexchat/internal/oauth"
	"github.com/castwright/duplexchat/internal/server"
)

// moderation is what Act does so far; raids, shoutouts and announcements
// come next (plan todo 5).
var moderation = map[string]bool{
	"ban": true, "timeout": true, "unban": true, "delete": true, "warn": true, "clear-chat": true, "modes": true,
}

// Act runs one channel action, already checked by server.Act. Whatever goes
// wrong at Twitch is an answer, not an error; an error is only something
// that couldn't be asked.
func (s *Sender) Act(ctx context.Context, a server.Action) (server.SendResult, error) {
	if !moderation[a.Name] {
		return failure("unsupported", "That Twitch action isn't in this build yet."), nil
	}
	me, ok := s.signedInUser()
	if !ok {
		return s.notSignedIn(), nil
	}
	s.mu.Lock()
	if s.now() < s.blockedUntil {
		r := s.blocked()
		s.mu.Unlock()
		return r, nil
	}
	s.mu.Unlock()
	res, err := s.act(ctx, me, a)
	if errors.Is(err, oauth.ErrSignedOut) {
		return s.notSignedIn(), nil
	}
	return res, err
}

// signedInUser is the signed-in user's ID.
func (s *Sender) signedInUser() (string, bool) {
	if !s.Status().SignedIn {
		return "", false
	}
	t := s.o.Store.Get(section)
	id := str(t, "userId", "")
	return id, id != ""
}

func (s *Sender) notSignedIn() server.SendResult {
	reason := s.session.Problem()
	if reason == "" {
		reason = "Not signed in to Twitch."
	}
	return failure("not_signed_in", reason)
}

func (s *Sender) act(ctx context.Context, me string, a server.Action) (server.SendResult, error) {
	sub := a.Subject
	room := sub.RoomID
	if room == "" {
		id, res, err := s.userID(ctx, sub.Channel)
		if res != nil || err != nil {
			return deref(res), err
		}
		room = id
	}
	q := "?broadcaster_id=" + oauth.EncodeURIComponent(room) + "&moderator_id=" + oauth.EncodeURIComponent(me)
	user := func() (string, *server.SendResult, error) {
		if sub.UserID != "" {
			return sub.UserID, nil, nil
		}
		return s.userID(ctx, sub.UserKey)
	}
	var (
		r   oauth.Response
		err error
		ok  = http.StatusOK
	)
	switch a.Name {
	case "ban", "timeout":
		id, res, uerr := user()
		if res != nil || uerr != nil {
			return deref(res), uerr
		}
		data := jsjson.NewObject().Set("user_id", id)
		if a.Name == "timeout" {
			data.Set("duration", float64(a.Seconds))
		}
		if a.Reason != "" {
			data.Set("reason", a.Reason)
		}
		r, err = s.helix(ctx, http.MethodPost, "/helix/moderation/bans"+q, jsjson.NewObject().Set("data", data))
	case "unban":
		id, res, uerr := user()
		if res != nil || uerr != nil {
			return deref(res), uerr
		}
		r, err = s.helix(ctx, http.MethodDelete, "/helix/moderation/bans"+q+"&user_id="+oauth.EncodeURIComponent(id), nil)
		ok = http.StatusNoContent
	case "delete":
		r, err = s.helix(ctx, http.MethodDelete, "/helix/moderation/chat"+q+"&message_id="+oauth.EncodeURIComponent(sub.MessageID), nil)
		ok = http.StatusNoContent
	case "clear-chat":
		r, err = s.helix(ctx, http.MethodDelete, "/helix/moderation/chat"+q, nil)
		ok = http.StatusNoContent
	case "warn":
		id, res, uerr := user()
		if res != nil || uerr != nil {
			return deref(res), uerr
		}
		data := jsjson.NewObject().Set("user_id", id).Set("reason", a.Reason)
		r, err = s.helix(ctx, http.MethodPost, "/helix/moderation/warnings"+q, jsjson.NewObject().Set("data", data))
	case "modes":
		r, err = s.helix(ctx, http.MethodPatch, "/helix/chat/settings"+q, modesBody(a.Modes))
	}
	if err != nil {
		return server.SendResult{}, err
	}
	return s.modAnswer(r, ok, a, sub)
}

// modesBody is Update Chat Settings' body: only what's changing.
func modesBody(m server.Modes) *jsjson.Object {
	o := jsjson.NewObject()
	if m.Slow != nil {
		o.Set("slow_mode", *m.Slow > 0)
		if *m.Slow > 0 {
			o.Set("slow_mode_wait_time", float64(*m.Slow))
		}
	}
	if m.Followers != nil {
		o.Set("follower_mode", *m.Followers >= 0)
		if *m.Followers >= 0 {
			o.Set("follower_mode_duration", float64(*m.Followers))
		}
	}
	if m.Subs != nil {
		o.Set("subscriber_mode", *m.Subs)
	}
	if m.EmoteOnly != nil {
		o.Set("emote_mode", *m.EmoteOnly)
	}
	if m.Unique != nil {
		o.Set("unique_chat_mode", *m.Unique)
	}
	return o
}

const needsActionPermission = "Twitch needs more permissions for this — sign in again on /setup."

// modAnswer turns Twitch's answer into a result.
func (s *Sender) modAnswer(r oauth.Response, okStatus int, a server.Action, sub server.Subject) (server.SendResult, error) {
	if r.Status == okStatus || (okStatus == http.StatusOK && r.Status == http.StatusNoContent) {
		return server.SendResult{OK: true}, nil
	}
	msg := str(r.JSON, "message", "")
	lower := strings.ToLower(msg)
	where := sub.Channel
	if where == "" {
		where = "that channel"
	}
	switch r.Status {
	case http.StatusTooManyRequests:
		return s.rateLimited(r), nil
	case http.StatusUnauthorized:
		// a live token without the scope is also a 401: not a dead sign-in
		if hasScopeWord(msg) {
			return failure("needs_permission", needsActionPermission), nil
		}
		return s.expired()
	case http.StatusForbidden:
		return failure("not_moderator", fmt.Sprintf("You're not a moderator in %s.", where)), nil
	case http.StatusNotFound:
		if a.Name == "delete" {
			return failure("not_found", "That message is gone already, or too old for Twitch to delete."), nil
		}
		return failure("not_found", orDefault(msg, "Twitch couldn't find that.")), nil
	case http.StatusBadRequest:
		switch {
		case strings.Contains(lower, "already banned"):
			return failure("already", "Already banned."), nil
		case strings.Contains(lower, "not banned"):
			return failure("already", "Not banned."), nil
		}
	}
	return failure("failed", orDefault(msg, fmt.Sprintf("Twitch answered HTTP %d.", r.Status))), nil
}

// userID is a login's user ID, cached with the broadcaster IDs (a channel's
// ID is its owner's user ID). A miss is an answer, not an error.
func (s *Sender) userID(ctx context.Context, login string) (string, *server.SendResult, error) {
	key := strings.ToLower(login)
	s.mu.Lock()
	id := s.broadcasterIDs[key]
	s.mu.Unlock()
	if id != "" {
		return id, nil, nil
	}
	r, err := s.helix(ctx, http.MethodGet, "/helix/users?login="+oauth.EncodeURIComponent(key), nil)
	if err != nil {
		return "", nil, err
	}
	switch r.Status {
	case http.StatusTooManyRequests:
		res := s.rateLimited(r)
		return "", &res, nil
	case http.StatusUnauthorized:
		res, err := s.expired()
		return "", &res, err
	case http.StatusOK:
	default:
		res := failure("lookup_failed", fmt.Sprintf("Twitch couldn't look up %s: %s", login, str(r.JSON, "message", fmt.Sprintf("HTTP %d", r.Status))))
		return "", &res, nil
	}
	u := first(r.JSON)
	if !jsjson.Truthy(u) || !truthy(u, "id") {
		res := failure("not_found", fmt.Sprintf("Twitch has no user called %s.", login))
		return "", &res, nil
	}
	id = jsjson.ToString(get(u, "id"))
	s.mu.Lock()
	s.broadcasterIDs[key] = id
	s.mu.Unlock()
	return id, nil, nil
}

func deref(r *server.SendResult) server.SendResult {
	if r == nil {
		return server.SendResult{}
	}
	return *r
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
