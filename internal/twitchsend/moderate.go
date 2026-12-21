package twitchsend

// Twitch channel actions (#109), through Helix. Twitch no longer takes
// typed chat commands like /ban; these are the endpoints:
//
//	ban, timeout   POST   /helix/moderation/bans      moderator:manage:banned_users
//	unban          DELETE /helix/moderation/bans      moderator:manage:banned_users
//	delete, clear  DELETE /helix/moderation/chat      moderator:manage:chat_messages
//	warn           POST   /helix/moderation/warnings  moderator:manage:warnings
//	modes          PATCH  /helix/chat/settings        moderator:manage:chat_settings
//	shoutout       POST   /helix/chat/shoutouts       moderator:manage:shoutouts
//	announce       POST   /helix/chat/announcements   moderator:manage:announcements
//	raid           POST   /helix/raids                channel:manage:raids
//	raid-cancel    DELETE /helix/raids                channel:manage:raids
//	  https://dev.twitch.tv/docs/api/reference/
//
// moderator_id is always the signed-in user: the owner acting on their own
// channel, or a moderator acting on one they moderate. A raid is the one
// exception: only a broadcaster can raid, so it always leaves the signed-in
// user's own channel, whichever source the dock asked from. A removed message
// isn't taken off the overlay here: Twitch's own CLEARMSG / CLEARCHAT does
// that, as for any other mod's action, so there's one path.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/server"
)

// actionList is every Twitch action, in the order the dock lists them.
var actionList = []string{"delete", "timeout", "ban", "unban", "warn", "shoutout", "clear-chat", "modes", "raid", "raid-cancel", "announce"}

// twitchActions is what Act does.
var twitchActions = func() map[string]bool {
	m := map[string]bool{}
	for _, a := range actionList {
		m[a] = true
	}
	return m
}()

// raidCountdown is how long Twitch holds a raid before it goes out on its
// own (the broadcaster can send it sooner from Twitch).
const raidCountdown = 90 * time.Second

type pendingRaid struct {
	raid      server.Raid
	expiresAt float64 // ms
}

// Act runs one channel action, already checked by server.Act. Whatever goes
// wrong at Twitch is an answer, not an error; an error is only something
// that couldn't be asked.
func (s *Sender) Act(ctx context.Context, a server.Action) (server.SendResult, error) {
	if !twitchActions[a.Name] {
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
	switch a.Name {
	case "raid":
		return s.startRaid(ctx, me, a)
	case "raid-cancel":
		return s.cancelRaid(ctx, me, a)
	}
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
	case "shoutout":
		to := sub.UserID
		if to == "" {
			id, res, uerr := s.userID(ctx, a.To)
			if res != nil || uerr != nil {
				return deref(res), uerr
			}
			to = id
		}
		r, err = s.helix(ctx, http.MethodPost, "/helix/chat/shoutouts?from_broadcaster_id="+oauth.EncodeURIComponent(room)+
			"&to_broadcaster_id="+oauth.EncodeURIComponent(to)+"&moderator_id="+oauth.EncodeURIComponent(me), nil)
	case "announce":
		body := jsjson.NewObject().Set("message", a.Text)
		if a.Color != "" {
			body.Set("color", a.Color)
		}
		r, err = s.helix(ctx, http.MethodPost, "/helix/chat/announcements"+q, body)
	}
	if err != nil {
		return server.SendResult{}, err
	}
	return s.modAnswer(r, ok, a, sub)
}

// startRaid raids a.To from the signed-in user's own channel.
func (s *Sender) startRaid(ctx context.Context, me string, a server.Action) (server.SendResult, error) {
	to, res, err := s.userID(ctx, a.To)
	if res != nil || err != nil {
		return deref(res), err
	}
	r, err := s.helix(ctx, http.MethodPost, "/helix/raids?from_broadcaster_id="+oauth.EncodeURIComponent(me)+
		"&to_broadcaster_id="+oauth.EncodeURIComponent(to), nil)
	if err != nil {
		return server.SendResult{}, err
	}
	switch r.Status {
	case http.StatusOK:
		started := jsjson.ToString(get(first(r.JSON), "created_at"))
		at := s.now()
		if t, perr := time.Parse(time.RFC3339, started); perr == nil {
			at = float64(t.UnixMilli())
		} else {
			started = s.o.Now().UTC().Format(time.RFC3339)
		}
		ends := at + float64(raidCountdown.Milliseconds())
		raid := server.Raid{To: a.To, StartedAt: started, EndsAt: time.UnixMilli(int64(ends)).UTC().Format(time.RFC3339)}
		s.mu.Lock()
		s.raid = &pendingRaid{raid, ends}
		s.mu.Unlock()
		s.raidChanged(&raid)
		return server.SendResult{OK: true}, nil
	case http.StatusConflict:
		return failure("already", "A raid is already counting down — cancel it first."), nil
	case http.StatusNotFound:
		return failure("not_found", fmt.Sprintf("Twitch has no channel called %s.", a.To)), nil
	}
	return s.modAnswer(r, http.StatusOK, a, server.Subject{Channel: "your channel"})
}

// cancelRaid cancels the signed-in user's pending raid.
func (s *Sender) cancelRaid(ctx context.Context, me string, a server.Action) (server.SendResult, error) {
	r, err := s.helix(ctx, http.MethodDelete, "/helix/raids?broadcaster_id="+oauth.EncodeURIComponent(me), nil)
	if err != nil {
		return server.SendResult{}, err
	}
	if r.Status == http.StatusNoContent || r.Status == http.StatusOK || r.Status == http.StatusNotFound {
		s.mu.Lock()
		had := s.raid != nil
		s.raid = nil
		s.mu.Unlock()
		if had || r.Status != http.StatusNotFound {
			s.raidChanged(nil)
		}
	}
	if r.Status == http.StatusNotFound {
		return failure("not_found", "No raid is counting down."), nil
	}
	return s.modAnswer(r, http.StatusNoContent, a, server.Subject{Channel: "your channel"})
}

// raidChanged passes a raid's start or end on, if anyone listens. A
// listener that panics doesn't fail the raid.
func (s *Sender) raidChanged(r *server.Raid) {
	if s.o.RaidChanged == nil {
		return
	}
	defer func() { recover() }()
	s.o.RaidChanged(r)
}

// pendingRaid is the raid counting down, if any.
func (s *Sender) pendingRaid() *server.Raid {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.raid == nil {
		return nil
	}
	if s.now() >= s.raid.expiresAt {
		s.raid = nil
		return nil
	}
	r := s.raid.raid
	return &r
}

// ReadModes is a channel's chat settings, through Get Chat Settings. Without
// moderator_id it answers the settings anyone can see, which are all the
// dock shows, so it needs no scope beyond the sign-in.
//
//	https://dev.twitch.tv/docs/api/reference/#get-chat-settings
func (s *Sender) ReadModes(ctx context.Context, sub server.Subject) (server.ChatModes, server.SendResult, error) {
	var none server.ChatModes
	if _, ok := s.signedInUser(); !ok {
		return none, s.notSignedIn(), nil
	}
	s.mu.Lock()
	if s.now() < s.blockedUntil {
		r := s.blocked()
		s.mu.Unlock()
		return none, r, nil
	}
	s.mu.Unlock()
	room := sub.RoomID
	if room == "" {
		id, res, err := s.userID(ctx, sub.Channel)
		if res != nil || err != nil {
			return none, deref(res), s.signedOutIsAnAnswer(err)
		}
		room = id
	}
	r, err := s.helix(ctx, http.MethodGet, "/helix/chat/settings?broadcaster_id="+oauth.EncodeURIComponent(room), nil)
	if errors.Is(err, oauth.ErrSignedOut) {
		return none, s.notSignedIn(), nil
	}
	if err != nil {
		return none, server.SendResult{}, err
	}
	if r.Status != http.StatusOK {
		res, err := s.modAnswer(r, http.StatusOK, server.Action{Name: "modes"}, sub)
		if res.OK {
			res = failure("failed", fmt.Sprintf("Twitch answered HTTP %d.", r.Status))
		}
		return none, res, err
	}
	d := first(r.JSON)
	m := server.ChatModes{
		Subs:      jsjson.Truthy(get(d, "subscriber_mode")),
		EmoteOnly: jsjson.Truthy(get(d, "emote_mode")),
		Unique:    jsjson.Truthy(get(d, "unique_chat_mode")),
		Followers: -1,
	}
	if jsjson.Truthy(get(d, "slow_mode")) {
		m.Slow = wholeOr(get(d, "slow_mode_wait_time"), 0)
	}
	if jsjson.Truthy(get(d, "follower_mode")) {
		m.Followers = wholeOr(get(d, "follower_mode_duration"), 0)
	}
	return m, server.SendResult{OK: true}, nil
}

// wholeOr is a JSON number as an int, or def when it isn't one.
func wholeOr(v any, def int) int {
	f, ok := v.(float64)
	if !ok || math.IsNaN(f) || math.IsInf(f, 0) {
		return def
	}
	return int(f)
}

// signedOutIsAnAnswer drops ErrSignedOut: the caller has already said so.
func (s *Sender) signedOutIsAnAnswer(err error) error {
	if errors.Is(err, oauth.ErrSignedOut) {
		return nil
	}
	return err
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

// cooldowns is what to say when Twitch refuses an action for its own
// limit without saying why.
var cooldowns = map[string]string{
	"shoutout": "Twitch allows one shoutout every 2 minutes, and one per channel an hour.",
	"raid":     "Too many raids too quickly — wait a few minutes.",
}

const needsActionPermission = "Twitch needs more permissions for this — sign in again on /setup."

// modAnswer turns Twitch's answer into a result.
func (s *Sender) modAnswer(r oauth.Response, okStatus int, a server.Action, sub server.Subject) (server.SendResult, error) {
	if r.Status >= 200 && r.Status < 300 {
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
		// Shoutouts and raids have their own limits on top of the shared
		// bucket. With requests left in the bucket, it's one of those: hold
		// off that action, not every Twitch call.
		if left := r.Header.Get("Ratelimit-Remaining"); left != "" && jsjson.ToNumber(left, true) > 0 {
			return failure("cooldown", orDefault(msg, orDefault(cooldowns[a.Name], "Twitch says to wait before doing that again."))), nil
		}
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
