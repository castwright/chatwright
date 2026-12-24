package youtubesend

// YouTube channel actions (#109), with the sign-in and scope sending already
// has:
//
//	ban, timeout   POST   /liveChat/bans      200 units
//	unban          DELETE /liveChat/bans      200 units
//	delete         DELETE /liveChat/messages   20 units
//	  https://developers.google.com/youtube/v3/live/docs/liveChatBans
//	  https://developers.google.com/youtube/v3/live/docs/liveChatMessages/delete
//
// Unbanning takes the ID the ban came back with, not the person's channel
// ID, so the bans made here are remembered (in secrets.json, to outlive a
// restart). One made anywhere else can only be lifted in YouTube Studio.
// Google won't lift a timeout early at all, so those aren't remembered.
//
// An unban too soon after its ban answers 204 and lifts nothing (#234), so
// it's held until the ban is unbanHold old.
//
// A deleted message isn't taken off the overlay here: YouTube's own notice
// does that, as for any other moderator's action. A ban or a timeout through
// the API removes nothing: YouTube leaves what they already said up for
// everyone (measured 2026-12-22), so the overlay does too.

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/server"
)

// Quota units, from the quota cost table.
const (
	CostBan           = 200 // a ban or a timeout
	CostUnban         = 200
	CostDeleteMessage = 20
)

const (
	// bansSection is its own section of secrets.json: a token refresh
	// rewrites the sign-in's whole section, and would drop a ban made while
	// it was on the wire.
	bansSection = "youtubeBans"
	// maxBans is how many bans are remembered; the oldest go first.
	maxBans = 500
	// unbanHold is how old a ban has to be before it can be lifted for sure.
	// Measured on 2026-12-23, by banning again afterwards (YouTube refuses
	// that while the first ban stands): after 3 s neither unban took, after
	// 5 s one of two did, and from 7 s on they all did. This is about twice
	// that.
	unbanHold = 15 * time.Second
)

// actionList is every YouTube action, in the order the dock lists them.
var actionList = []string{"delete", "timeout", "ban", "unban"}

// actionsWanted is whether channel actions are on for YouTube.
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

// ActionStatus is the sign-in as channel actions see it, and what they cost.
// The scope sending asks for covers them all, so none is ever missing.
func (s *Sender) ActionStatus() server.ActionStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spend(0) // a new day starts from nothing
	return server.ActionStatus{
		SignedIn: s.Status().SignedIn, Missing: []string{}, Actions: actionList,
		Quota: &server.ActionQuota{
			Costs: map[string]int{"ban": CostBan, "timeout": CostBan, "unban": CostUnban, "delete": CostDeleteMessage},
			Daily: CostDailyDefault, UsedToday: s.usedUnits, Exhausted: s.now() < s.quotaBlockedUntil,
		},
	}
}

// Act runs one channel action, already checked by server.Act. Whatever goes
// wrong at YouTube is an answer; an error is only something that couldn't be
// asked.
func (s *Sender) Act(ctx context.Context, a server.Action) (server.SendResult, error) {
	if !s.Status().SignedIn {
		return s.notSignedIn(), nil
	}
	s.mu.Lock()
	if s.now() < s.quotaBlockedUntil {
		r := s.quotaBlocked()
		s.mu.Unlock()
		return r, nil
	}
	s.mu.Unlock()
	var (
		r   server.SendResult
		err error
	)
	switch a.Name {
	case "ban", "timeout":
		r, err = s.ban(ctx, a)
	case "unban":
		r, err = s.unban(ctx, a)
	case "delete":
		r, err = s.deleteMessage(ctx, a)
	default:
		return failure("unsupported", "That YouTube action isn't in this build yet."), nil
	}
	if errors.Is(err, oauth.ErrSignedOut) {
		return s.notSignedIn(), nil
	}
	return r, err
}

func (s *Sender) notSignedIn() server.SendResult {
	reason := s.session.Problem()
	if reason == "" {
		reason = "Not signed in to YouTube."
	}
	return failure("not_signed_in", reason)
}

func (s *Sender) ban(ctx context.Context, a server.Action) (server.SendResult, error) {
	sub := a.Subject
	if sub.UserID == "" {
		return failure("not_found", "YouTube didn't say who sent that message."), nil
	}
	if sub.UserID == str(s.o.Store.Get(section), "channelId", "") {
		return failure("failed", "That's your own channel."), nil // before it costs anything
	}
	if sub.VideoID == "" {
		return failure("not_live", "That stream isn't live, so there's no chat to moderate."), nil
	}
	chatID, res, err := s.chatID(ctx, sub.VideoID)
	if res != nil || err != nil {
		return deref(res), err
	}
	snippet := ok("liveChatId", chatID, "type", "permanent", "bannedUserDetails", ok("channelId", sub.UserID))
	if a.Name == "timeout" {
		snippet.Set("type", "temporary").Set("banDurationSeconds", fmt.Sprint(a.Seconds)) // a string in the reference
	}
	r, err := s.api(ctx, http.MethodPost, "/liveChat/bans?part=snippet", ok("snippet", snippet), CostBan)
	if err != nil {
		return server.SendResult{}, err
	}
	if r.Status < 200 || r.Status > 299 {
		return s.modRefusal(r, a)
	}
	if id := str(r.JSON, "id", ""); a.Name == "ban" && id != "" {
		s.noteBan(banKey(sub))
		if err := s.rememberBan(banKey(sub), id); err != nil {
			// the ban itself worked: say so, and what can't be done later
			return server.SendResult{OK: true, Reason: "Couldn't save the ban's ID — unban them in YouTube Studio."}, nil
		}
	}
	return server.SendResult{OK: true}, nil
}

func (s *Sender) unban(ctx context.Context, a server.Action) (server.SendResult, error) {
	key := banKey(a.Subject)
	id := str(s.o.Store.Get(bansSection), key, "")
	if id == "" {
		return failure("not_found", "That ban wasn't made here — unban them in YouTube Studio. A timeout ends by itself."), nil
	}
	for wait := s.unbanWait(key); wait > 0; wait = s.unbanWait(key) {
		if err := s.o.Sleep(ctx, wait); err != nil {
			return server.SendResult{}, err // the ID is still there to try again with
		}
	}
	if id = str(s.o.Store.Get(bansSection), key, ""); id == "" {
		return failure("already", "Not banned."), nil // lifted from another page, or signed out, meanwhile
	}
	r, err := s.api(ctx, http.MethodDelete, "/liveChat/bans?id="+oauth.EncodeURIComponent(id), nil, CostUnban)
	if err != nil {
		return server.SendResult{}, err
	}
	gone := r.Status == http.StatusNotFound
	if gone || (r.Status >= 200 && r.Status <= 299) {
		if err := s.rememberBan(key, ""); err != nil {
			return server.SendResult{}, err
		}
	}
	if gone {
		return failure("already", "Not banned."), nil
	}
	if r.Status < 200 || r.Status > 299 {
		return s.modRefusal(r, a)
	}
	return server.SendResult{OK: true}, nil
}

// noteBan is when a ban was made, for unbanWait. Ones past the hold are
// dropped, so a raid's worth doesn't pile up.
func (s *Sender) noteBan(key string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.o.Now()
	for k, at := range s.bannedAt {
		if now.Sub(at) >= unbanHold {
			delete(s.bannedAt, k)
		}
	}
	s.bannedAt[key] = now
}

// unbanWait is how long until a ban can be lifted. One from before a restart
// is at least as old as this run, so it counts from the start.
func (s *Sender) unbanWait(key string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	at, known := s.bannedAt[key]
	if !known {
		at = s.started
	}
	// a clock set back mustn't hold it for longer than the hold
	return min(unbanHold-s.o.Now().Sub(at), unbanHold)
}

func (s *Sender) deleteMessage(ctx context.Context, a server.Action) (server.SendResult, error) {
	id := a.Subject.MessageID
	if !a.Subject.DataAPI {
		var known bool
		if id, known = DataAPIMessageID(id); !known {
			return failure("unsupported", "Chatwright can't tell YouTube which message that is — delete it on YouTube."), nil
		}
	}
	r, err := s.api(ctx, http.MethodDelete, "/liveChat/messages?id="+oauth.EncodeURIComponent(id), nil, CostDeleteMessage)
	if err != nil {
		return server.SendResult{}, err
	}
	if r.Status < 200 || r.Status > 299 {
		return s.modRefusal(r, a)
	}
	return server.SendResult{OK: true}, nil
}

// modRefusal is refusal, with a 403 and a missing message in the dock's
// words. Running out of quota is a 403 too, and refusal knows it.
func (s *Sender) modRefusal(r oauth.Response, a server.Action) (server.SendResult, error) {
	res, err := s.refusal(r, a.Subject.VideoID)
	if err != nil || res.Code == "quota_exhausted" {
		return res, err
	}
	switch {
	case r.Status == http.StatusForbidden:
		if res.Code == "insufficientPermissions" || res.Code == "forbidden" {
			if a.Name == "ban" || a.Name == "timeout" {
				// YouTube gives the same answer for someone banned already
				return failure("not_moderator", "YouTube refused: they're banned already, they outrank you, or you're not the owner or a moderator there."), nil
			}
			return failure("not_moderator", "YouTube refused: you're not the owner or a moderator there, or they outrank you."), nil
		}
	case r.Status == http.StatusNotFound && a.Name == "delete":
		return failure("not_found", "That message is gone already."), nil
	}
	return res, nil
}

// banKey is whose ban, and on whose channel: unbanning must never reach into
// another channel's chat. A source's own ID is new on every start, so it's
// only for when the watch page didn't say whose channel it is.
func banKey(sub server.Subject) string {
	if sub.OwnerID != "" {
		return sub.OwnerID + ":" + sub.UserID
	}
	return sub.Source + ":" + sub.UserID
}

// rememberBan keeps a ban's ID, or forgets it when id is "".
func (s *Sender) rememberBan(key, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	bans := s.o.Store.Get(bansSection)
	if bans == nil {
		bans = jsjson.NewObject()
	}
	bans.Delete(key) // set again, it goes to the end: newest
	if id != "" {
		bans.Set(key, id)
	}
	for keys := bans.Keys(); len(keys) > maxBans; keys = keys[1:] {
		bans.Delete(keys[0])
	}
	if bans.Len() == 0 {
		bans = nil
	}
	return s.o.Store.Set(bansSection, bans)
}

// DataAPIMessageID turns the chat page's own message ID into the one the
// Data API takes. Both are base64 of the same protobuf; the Data API's has
// "LCC." in front and carries the ID in field 2, not field 1 (so "Ch…"
// becomes "Eh…"). Google documents neither: this was measured on three real
// messages on 2026-12-21, and a delete with a converted ID answered 204
// where the ID as read answered 404. Anything of another shape is refused,
// so a wrong guess never spends quota.
func DataAPIMessageID(id string) (string, bool) {
	if u, err := url.PathUnescape(id); err == nil {
		id = u // the page escapes the "=" padding on some
	}
	bare := strings.TrimRight(id, "=")
	raw, err := base64.RawURLEncoding.DecodeString(strings.NewReplacer("+", "-", "/", "_").Replace(bare))
	if err != nil || len(raw) < 3 || raw[0] != 0x0a {
		return "", false
	}
	n, size := binary.Uvarint(raw[1:])
	if size <= 0 || n == 0 || n != uint64(len(raw)-1-size) {
		return "", false
	}
	// 0x0a and 0x12 differ only in the first character's six bits: C and E
	return "LCC.E" + id[1:], true
}

func deref(r *server.SendResult) server.SendResult {
	if r == nil {
		return server.SendResult{}
	}
	return *r
}
