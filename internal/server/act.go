package server

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"unicode/utf8"

	"github.com/castwright/chatwright/internal/actions"
	"github.com/castwright/chatwright/internal/gate"
	"github.com/castwright/chatwright/internal/jsjson"
)

// Channel actions for the owner (#109): POST /api/act/<platform>/<action>,
// GET /api/act/state, and POST /api/act/settings to turn them on per
// platform. Same gate as /api/send. Off by default, and while a platform is
// off its routes answer actions_off and nothing reaches the platform.
//
// Every action names where and who. It never falls back to the reply
// target: a ban that drifts onto another channel is worse than a reply that
// does.

// ActionSettings is the per-platform opt-in, kept in config.json.
type ActionSettings interface {
	ActionOn(platform string) bool
	SetAction(platform string, on bool)
}

// ActionRefs finds a message's platform IDs (actions.Index).
type ActionRefs interface {
	Lookup(id string) []actions.Entry
	TwitchUserID(login string) (string, bool)
}

// Subject is who or what an action is about, resolved: the source and its
// channel, and the user and message as the platform knows them. UserID is
// empty when only a Twitch login is known; the platform looks it up.
type Subject struct {
	Source    string
	Channel   string
	UserKey   string // Twitch: the login. YouTube: the channel ID
	UserID    string
	MessageID string // the platform's own, without "tw:" / "yt:"
	RoomID    string // Twitch: the room a delete goes to
	DataAPI   bool   // YouTube: MessageID is a Data API ID
	VideoID   string // YouTube: the broadcast the source is on, if any
	OwnerID   string // YouTube: the channel that broadcast is on, if known
}

// Modes are Twitch chat settings to change; nil leaves one as it is.
type Modes struct {
	Slow      *int  // seconds: 0 is off, else 3–120
	Followers *int  // minutes: -1 is off, else 0–129 600
	Subs      *bool // subscribers only
	EmoteOnly *bool
	Unique    *bool // unique chat (r9k)
}

// Action is one checked request.
type Action struct {
	Platform string
	Name     string
	Subject  Subject
	Reason   string // ban, timeout, warn
	Seconds  int    // timeout
	To       string // raid, shoutout: a Twitch login
	Text     string // announce
	Color    string // announce
	Modes    Modes  // modes
}

// ActionStatus is what a platform says about its channel actions.
type ActionStatus struct {
	SignedIn bool
	Missing  []string // permissions the sign-in lacks
	Actions  []string // what the platform can do so far; nil: every action
	Raid     *Raid    // a raid counting down, if any (Twitch)
	Quota    *ActionQuota
}

// ActionQuota is what actions cost on a platform with a daily quota
// (YouTube). UsedToday is an estimate: only what this server spent since it
// started.
type ActionQuota struct {
	Costs     map[string]int `json:"costs"` // units, by action
	Daily     int            `json:"daily"`
	UsedToday int            `json:"usedToday"`
	Exhausted bool           `json:"exhausted"`
}

// Raid is a raid Twitch is counting down: the dock shows it with a Cancel
// button. Twitch says nothing when the raid goes out or is cancelled
// elsewhere, so it's dropped once Twitch's countdown would have run out.
type Raid struct {
	To        string `json:"to"`
	StartedAt string `json:"startedAt"` // RFC 3339, as Twitch gave it
	EndsAt    string `json:"endsAt"`    // RFC 3339: when Twitch's countdown runs out
}

// ActionStater says what a platform's sign-in means for channel actions. A
// sender can have it before its platform's actions are built, so /setup and
// the dock can say what's missing.
type ActionStater interface {
	ActionStatus() ActionStatus
}

// Moderator does one platform's channel actions. An error (or a panic) is
// logged, and the caller is told only that the platform couldn't be
// reached.
type Moderator interface {
	ActionStater
	Act(ctx context.Context, a Action) (SendResult, error)
}

// actionNames are each platform's actions.
var actionNames = map[string]map[string]bool{
	"twitch": {"ban": true, "timeout": true, "unban": true, "delete": true, "warn": true, "clear-chat": true,
		"modes": true, "raid": true, "raid-cancel": true, "shoutout": true, "announce": true},
	"youtube": {"ban": true, "timeout": true, "unban": true, "delete": true},
}

// maxTimeout is each platform's longest timeout, in seconds. Twitch's is two
// weeks; YouTube's reference sets none, and the dock offers up to a day.
var maxTimeout = map[string]int{"twitch": 1209600, "youtube": 86400}

// MaxReason is Twitch's limit on a ban or warn reason, and an
// announcement's.
const MaxReason = 500

var (
	actPath     = regexp.MustCompile(`^/api/act/(twitch|youtube)/([a-z-]+)$`)
	twitchLogin = regexp.MustCompile(`^[A-Za-z0-9_]{1,25}$`)
	youtubeID   = regexp.MustCompile(`^UC[A-Za-z0-9_-]{22}$`)
	announceRGB = map[string]bool{"primary": true, "blue": true, "green": true, "orange": true, "purple": true}
)

// ActRefused is an action refused before anything reached the platform.
type ActRefused struct {
	Status  int
	Message string
	Code    string // bad_request, actions_off, unknown_message, sending_disabled, not_found
}

func refuse(status int, code, format string, a ...any) *ActRefused {
	return &ActRefused{status, fmt.Sprintf(format, a...), code}
}

// actRoutes answers the /api/act routes; false means none matched.
func (s *Server) actRoutes(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.URL.Path == "/api/act/state" && r.Method == http.MethodGet:
		if s.gated(w, r, gate.IfPresent, true) {
			apiJSON(w, http.StatusOK, s.ActState())
		}
	case r.URL.Path == "/api/act/settings" && r.Method == http.MethodPost:
		s.actSettings(w, r)
	case r.URL.Path == modesPath && r.Method == http.MethodGet:
		s.readModes(w, r)
	case r.Method == http.MethodPost && actPath.MatchString(r.URL.Path):
		m := actPath.FindStringSubmatch(r.URL.Path)
		s.act(w, r, m[1], m[2])
	default:
		return false
	}
	return true
}

func (s *Server) act(w http.ResponseWriter, r *http.Request, platform, name string) {
	if !s.gated(w, r, gate.Require, true) {
		return
	}
	body, err := readJSON(r)
	if err != nil {
		apiJSON(w, http.StatusBadRequest, apiError{err.Error(), "bad_request"})
		return
	}
	// an action carries on if the page goes away: it may already be on the wire
	out, refused := s.Act(context.WithoutCancel(r.Context()), platform, name, body)
	if refused != nil {
		apiJSON(w, refused.Status, apiError{refused.Message, refused.Code})
		return
	}
	apiJSON(w, http.StatusOK, struct {
		Result Outcome `json:"result"`
	}{out})
}

// Act checks one action and runs it: the dock's route and Castwright's
// plugin actions both come through here, so the checks are written once.
// The opt-in applies to both. A refusal means nothing reached the platform.
func (s *Server) Act(ctx context.Context, platform, name string, body *jsjson.Object) (Outcome, *ActRefused) {
	if !actionNames[platform][name] {
		return Outcome{}, refuse(http.StatusNotFound, "not_found", "%s has no action %q.", label[platform], name)
	}
	if off := s.disabled(); off != "" {
		return Outcome{}, &ActRefused{http.StatusConflict, off, "sending_disabled"}
	}
	if s.opts.Actions == nil || !s.opts.Actions.ActionOn(platform) {
		return Outcome{}, refuse(http.StatusForbidden, "actions_off", "Channel actions are off for %s — turn them on in /setup.", label[platform])
	}
	if body == nil {
		body = jsjson.NewObject()
	}
	a, refused := s.checkAction(platform, name, body)
	if refused != nil {
		return Outcome{}, refused
	}
	mod := s.opts.Moderators[platform]
	if mod == nil {
		return fail("unsupported", fmt.Sprintf("Channel actions for %s aren't in this build yet.", label[platform])), nil
	}
	res, err := runAct(ctx, mod, a)
	if err != nil {
		s.opts.Log("act:"+platform+":"+name, err)
		return fail("error", fmt.Sprintf("Couldn't reach %s.", label[platform])), nil
	}
	return Outcome{OK: res.OK, Code: res.Code, Reason: res.Reason, RetryAfter: res.RetryAfter}, nil
}

func runAct(ctx context.Context, mod Moderator, a Action) (res SendResult, err error) {
	defer func() {
		if v := recover(); v != nil {
			res, err = SendResult{}, fmt.Errorf("panic: %v", v)
		}
	}()
	return mod.Act(ctx, a)
}

// checkAction reads and checks an action's body.
func (s *Server) checkAction(platform, name string, body *jsjson.Object) (Action, *ActRefused) {
	a := Action{Platform: platform, Name: name}
	str := func(key string) (string, bool) {
		v, _ := body.Get(key)
		t, ok := v.(string)
		return t, ok
	}
	var refused *ActRefused
	needSubject := func(messageOnly bool) {
		a.Subject, refused = s.resolveSubject(platform, body, messageOnly)
		if refused == nil && platform == "youtube" && s.opts.SourceVideo != nil {
			a.Subject.VideoID, a.Subject.OwnerID = s.opts.SourceVideo(a.Subject.Source)
		}
	}
	needSource := func() {
		src, _ := str("source")
		ch, ok := s.sourceOf(platform, src)
		if !ok {
			refused = refuse(http.StatusBadRequest, "bad_request", "source must be one of your %s sources", label[platform])
			return
		}
		a.Subject = Subject{Source: src, Channel: ch}
	}
	reason := func(required bool) {
		v, present := body.Get("reason")
		t, ok := v.(string)
		switch {
		case present && v != nil && !ok:
			refused = refuse(http.StatusBadRequest, "bad_request", "reason must be text")
		case utf8.RuneCountInString(t) > MaxReason:
			refused = refuse(http.StatusBadRequest, "bad_request", "reason must be at most %d characters", MaxReason)
		case required && jsTrim(t) == "":
			refused = refuse(http.StatusBadRequest, "bad_request", "reason is required")
		default:
			a.Reason = jsTrim(t)
		}
	}
	login := func(key string) {
		t, _ := str(key)
		if !twitchLogin.MatchString(t) {
			refused = refuse(http.StatusBadRequest, "bad_request", "%s must be a Twitch login", key)
			return
		}
		a.To = t
	}
	switch name {
	case "ban", "unban":
		needSubject(false)
		if refused == nil && name == "ban" {
			reason(false)
		}
	case "timeout":
		needSubject(false)
		if refused == nil {
			v, _ := body.Get("seconds")
			n, ok := wholeNumber(v)
			if !ok || n < 1 || n > maxTimeout[platform] {
				return a, refuse(http.StatusBadRequest, "bad_request", "seconds must be a whole number, 1–%d", maxTimeout[platform])
			}
			a.Seconds = n
			reason(false)
		}
	case "delete":
		needSubject(true)
	case "warn":
		needSubject(false)
		if refused == nil {
			reason(true)
		}
	case "clear-chat":
		needSource()
	case "modes":
		needSource()
		if refused == nil {
			a.Modes, refused = readModes(body)
		}
	case "raid":
		login("to")
	case "raid-cancel":
	case "shoutout":
		if _, ok := body.Get("message"); ok {
			needSubject(false)
			if refused == nil {
				a.To = a.Subject.UserKey
			}
		} else {
			needSource()
			if refused == nil {
				login("to")
			}
		}
	case "announce":
		needSource()
		if refused != nil {
			break
		}
		t, _ := str("text")
		t = jsTrim(breaks.ReplaceAllString(t, " "))
		if t == "" || utf8.RuneCountInString(t) > MaxReason {
			return a, refuse(http.StatusBadRequest, "bad_request", "text must be 1–%d characters", MaxReason)
		}
		a.Text = t
		if c, present := body.Get("color"); present && c != nil {
			cs, _ := c.(string)
			if !announceRGB[cs] {
				return a, refuse(http.StatusBadRequest, "bad_request", "color must be primary, blue, green, orange or purple")
			}
			a.Color = cs
		}
	}
	return a, refused
}

// wholeNumber reads a JSON number that's a whole number.
func wholeNumber(v any) (int, bool) {
	f, ok := v.(float64)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 1<<31 {
		return 0, false
	}
	return int(f), true
}

func readModes(body *jsjson.Object) (Modes, *ActRefused) {
	var m Modes
	n := 0
	num := func(key string, ok func(int) bool, msg string) (*int, *ActRefused) {
		v, present := body.Get(key)
		if !present {
			return nil, nil
		}
		x, whole := wholeNumber(v)
		if !whole || !ok(x) {
			return nil, refuse(http.StatusBadRequest, "bad_request", "%s", msg)
		}
		n++
		return &x, nil
	}
	flag := func(key string) (*bool, *ActRefused) {
		v, present := body.Get(key)
		if !present {
			return nil, nil
		}
		b, ok := v.(bool)
		if !ok {
			return nil, refuse(http.StatusBadRequest, "bad_request", "%s must be true or false", key)
		}
		n++
		return &b, nil
	}
	var r *ActRefused
	if m.Slow, r = num("slow", func(x int) bool { return x == 0 || (x >= 3 && x <= 120) }, "slow must be 0 (off) or 3–120 seconds"); r != nil {
		return m, r
	}
	if m.Followers, r = num("followers", func(x int) bool { return x >= -1 && x <= 129600 }, "followers must be -1 (off) or 0–129600 minutes"); r != nil {
		return m, r
	}
	if m.Subs, r = flag("subs"); r != nil {
		return m, r
	}
	if m.EmoteOnly, r = flag("emoteOnly"); r != nil {
		return m, r
	}
	if m.Unique, r = flag("unique"); r != nil {
		return m, r
	}
	if n == 0 {
		return m, refuse(http.StatusBadRequest, "bad_request", "modes needs at least one of slow, followers, subs, emoteOnly, unique")
	}
	return m, nil
}

// sourceOf is a source's channel, if it's one of platform's.
func (s *Server) sourceOf(platform, id string) (string, bool) {
	if s.opts.Source == nil || id == "" {
		return "", false
	}
	p, ch, ok := s.opts.Source(id)
	return ch, ok && p == platform
}

// resolveSubject reads {message} (with an optional source, for a Shared
// Chat message read in more than one), or {source, user}.
func (s *Server) resolveSubject(platform string, body *jsjson.Object, messageOnly bool) (Subject, *ActRefused) {
	get := func(key string) (string, bool) {
		v, present := body.Get(key)
		t, _ := v.(string)
		return t, present
	}
	src, _ := get("source")
	if id, present := get("message"); present {
		if id == "" {
			return Subject{}, refuse(http.StatusBadRequest, "bad_request", "message must be a message ID")
		}
		var entries []actions.Entry
		if s.opts.Refs != nil {
			entries = s.opts.Refs.Lookup(id)
		}
		for _, e := range entries {
			if e.Platform != platform || (src != "" && e.Source != src) {
				continue
			}
			ch, ok := s.sourceOf(platform, e.Source)
			if !ok {
				continue // the source has been removed since
			}
			return Subject{Source: e.Source, Channel: ch, UserKey: e.AuthorKey, UserID: e.UserID,
				MessageID: e.NativeID, RoomID: e.RoomID, DataAPI: e.DataAPI}, nil
		}
		return Subject{}, refuse(http.StatusNotFound, "unknown_message", "That message is too old to act on — use the name.")
	}
	if messageOnly {
		return Subject{}, refuse(http.StatusBadRequest, "bad_request", "this action needs a message")
	}
	ch, ok := s.sourceOf(platform, src)
	if !ok {
		return Subject{}, refuse(http.StatusBadRequest, "bad_request", "give a message, or a source (one of your %s sources) and a user", label[platform])
	}
	user, _ := get("user")
	sub := Subject{Source: src, Channel: ch}
	switch platform {
	case "twitch":
		if !twitchLogin.MatchString(user) {
			return Subject{}, refuse(http.StatusBadRequest, "bad_request", "user must be a Twitch login")
		}
		sub.UserKey = user
		if s.opts.Refs != nil {
			sub.UserID, _ = s.opts.Refs.TwitchUserID(user)
		}
	case "youtube":
		if !youtubeID.MatchString(user) {
			return Subject{}, refuse(http.StatusBadRequest, "bad_request", "user must be a YouTube channel ID (UC…)")
		}
		sub.UserKey, sub.UserID = user, user
	}
	return sub, nil
}

// PlatformActions is one platform's entry in /api/act/state.
type PlatformActions struct {
	Enabled  bool     `json:"enabled"`
	SignedIn bool     `json:"signedIn"`
	Missing  []string `json:"missing"`
	Actions  []string `json:"actions"` // what this build can do there; empty until a platform has them
	Raid     *Raid    `json:"raid,omitempty"`

	Quota *ActionQuota `json:"quota,omitempty"`
}

// ActsState is GET /api/act/state.
type ActsState struct {
	Twitch  PlatformActions `json:"twitch"`
	YouTube PlatformActions `json:"youtube"`
}

// ActState is each platform's channel actions as the dock shows them.
func (s *Server) ActState() ActsState {
	one := func(p string) PlatformActions {
		pa := PlatformActions{Missing: []string{}, Actions: []string{}}
		pa.Enabled = s.opts.Actions != nil && s.opts.Actions.ActionOn(p)
		if s.disabled() != "" {
			return pa
		}
		var stater ActionStater = s.opts.Moderators[p]
		if stater == nil {
			stater, _ = s.opts.Senders[p].(ActionStater)
		}
		if stater != nil {
			st := stater.ActionStatus()
			pa.SignedIn = st.SignedIn
			pa.Raid, pa.Quota = st.Raid, st.Quota
			if st.Missing != nil {
				pa.Missing = st.Missing
			}
		}
		if s.opts.Moderators[p] != nil {
			built := map[string]bool{}
			for _, a := range st(stater).Actions {
				built[a] = true
			}
			for _, a := range actionOrder[p] {
				if len(built) == 0 || built[a] {
					pa.Actions = append(pa.Actions, a)
				}
			}
		}
		return pa
	}
	return ActsState{Twitch: one("twitch"), YouTube: one("youtube")}
}

func st(s ActionStater) ActionStatus {
	if s == nil {
		return ActionStatus{}
	}
	return s.ActionStatus()
}

// actionOrder is actionNames in the order the dock lists them.
var actionOrder = map[string][]string{
	"twitch":  {"delete", "timeout", "ban", "unban", "warn", "shoutout", "clear-chat", "modes", "raid", "raid-cancel", "announce"},
	"youtube": {"delete", "timeout", "ban", "unban"},
}

// actSettings is POST /api/act/settings {"twitch": true}: turns channel
// actions on or off per platform, and answers with the new state.
func (s *Server) actSettings(w http.ResponseWriter, r *http.Request) {
	if !s.gated(w, r, gate.Require, true) {
		return
	}
	if s.opts.Actions == nil {
		notFound(w)
		return
	}
	body, err := readJSON(r)
	if err != nil {
		apiJSON(w, http.StatusBadRequest, apiError{err.Error(), "bad_request"})
		return
	}
	set := map[string]bool{}
	for _, k := range body.Keys() {
		v, _ := body.Get(k)
		on, ok := v.(bool)
		if actionNames[k] == nil || !ok {
			apiJSON(w, http.StatusBadRequest, apiError{`want {"twitch": true|false, "youtube": true|false}`, "bad_request"})
			return
		}
		set[k] = on
	}
	if len(set) == 0 {
		apiJSON(w, http.StatusBadRequest, apiError{`want {"twitch": true|false, "youtube": true|false}`, "bad_request"})
		return
	}
	for _, p := range platforms {
		if on, ok := set[p]; ok {
			s.opts.Actions.SetAction(p, on)
		}
	}
	apiJSON(w, http.StatusOK, s.ActState())
}
