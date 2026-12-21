// Package twitchevents shows Twitch events that IRC doesn't carry —
// follows, channel-point redemptions (custom and Twitch's built-in
// rewards) and hype trains on the signed-in user's own channel — as
// system lines in the dock and on the overlay (#110). It reads
// them from EventSub over a WebSocket:
// https://dev.twitch.tv/docs/eventsub/handling-websocket-events/
//
// It is kept apart from the chat reader on purpose. It never imports
// internal/twitch, runs on its own goroutine with its own recover, and
// reports through its own status line (the panel's Twitch events card), so
// nothing that goes wrong here stops chat or turns the chat source red.
package twitchevents

import (
	"context"
	"math"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/ws"
)

// DefaultURL is Twitch's EventSub WebSocket, asking for a keepalive every
// 30 s (Twitch's default is 10).
const DefaultURL = "wss://eventsub.wss.twitch.tv/ws?keepalive_timeout_seconds=30"

// Token is the sign-in, as twitchsend.Sender gives it: an authorized call
// that refreshes on 401, and who is signed in with which scopes.
type Token interface {
	Authorized(ctx context.Context, call func(accessToken, clientID string) (oauth.Response, error)) (oauth.Response, error)
	Self() (userID, login string, scopes []string, ok bool)
}

// Conn is one WebSocket connection; *ws.Conn is one.
type Conn interface {
	Read(ctx context.Context) ([]byte, error)
	Close(code int, reason string) error
}

// Client keeps one EventSub session open while events are turned on, the
// user is signed in and their own channel is a source. Build it, start Run
// on a goroutine, and call Kick whenever one of those might have changed.
type Client struct {
	URL     string // "" → DefaultURL
	APIBase string // "" → https://api.twitch.tv

	Token Token
	// Handlers is how the Twitch source reading login's chat reports: the
	// events go out as that source's lines, so its Clear and Remove apply.
	// False when no such source exists.
	Handlers func(login string) (app.Handlers, bool)
	Kinds    func() []string            // turned on in config.json; nil → off
	Status   func(state, detail string) // the panel card's status line
	Log      func(where string, v any)  // error.log

	// seams, as in internal/twitch.Reader
	Dial    func(ctx context.Context, url string) (Conn, error)
	After   func(d time.Duration) <-chan time.Time // backoff and rate-limit waits
	Now     func() time.Time
	Rand    func() float64
	HTTP    *http.Client
	Timeout time.Duration // one Helix call; 0 → oauth.DefaultTimeout

	// WelcomeWait is how long a new connection may take to say welcome;
	// KeepaliveSlack is added to the keepalive Twitch asks for. Zero → 15 s
	// and 5 s.
	WelcomeWait, KeepaliveSlack time.Duration

	kick chan struct{}
	once sync.Once

	mu         sync.Mutex
	seen       map[string]bool
	seenRing   []string
	follows    followFlood
	lastState  string
	lastDetail string
}

func (c *Client) init() {
	c.once.Do(func() {
		c.kick = make(chan struct{}, 1)
		if c.URL == "" {
			c.URL = DefaultURL
		}
		if c.APIBase == "" {
			c.APIBase = "https://api.twitch.tv"
		}
		if c.Dial == nil {
			c.Dial = defaultDial
		}
		if c.After == nil {
			c.After = time.After
		}
		if c.Now == nil {
			c.Now = time.Now
		}
		if c.Rand == nil {
			c.Rand = rand.Float64
		}
		if c.Kinds == nil {
			c.Kinds = func() []string { return nil }
		}
		if c.Handlers == nil {
			c.Handlers = func(string) (app.Handlers, bool) { return app.Handlers{}, false }
		}
		if c.Status == nil {
			c.Status = func(string, string) {}
		}
		if c.Log == nil {
			c.Log = func(string, any) {}
		}
		if c.WelcomeWait <= 0 {
			c.WelcomeWait = 15 * time.Second
		}
		if c.KeepaliveSlack <= 0 {
			c.KeepaliveSlack = 5 * time.Second
		}
	})
}

func defaultDial(ctx context.Context, url string) (Conn, error) {
	conn, err := ws.Dial(ctx, url, nil)
	if err != nil {
		return nil, err
	}
	return conn, nil
}

// Kick asks Run to look again: the toggle, the sign-in or the sources may
// have changed. It never blocks, and a look that finds nothing changed
// leaves a running session alone.
func (c *Client) Kick() {
	c.init()
	select {
	case c.kick <- struct{}{}:
	default:
	}
}

func (c *Client) setStatus(state, detail string) {
	c.mu.Lock()
	c.lastState, c.lastDetail = state, detail
	c.mu.Unlock()
	func() {
		defer func() { recover() }()
		c.Status(state, detail)
	}()
}

// restatus says the last status again: the panel forgets it when the
// toggle is flipped, even when nothing here changes.
func (c *Client) restatus() {
	c.mu.Lock()
	s, d := c.lastState, c.lastDetail
	c.mu.Unlock()
	if s != "" {
		c.setStatus(s, d)
	}
}

func (c *Client) logf(v any) {
	defer func() { recover() }()
	c.Log("twitchevents", v)
}

// want is what a session should be, worked out from the toggle, the
// sign-in and the sources. key changes exactly when a running session
// would need to start over.
type want struct {
	ok            bool
	state, detail string // why not, when !ok
	userID, login string
	subs          []sub // wanted, and the sign-in holds their scope
	missing       []sub // wanted, but the scope isn't granted
	h             app.Handlers
	key           string
}

func (c *Client) want() (w want) {
	defer func() {
		if v := recover(); v != nil {
			c.logf(v)
			w = want{state: "error", detail: "Twitch events hit an internal error; see error.log", key: "panic"}
		}
	}()
	var wanted []sub
	for _, k := range c.Kinds() {
		wanted = append(wanted, subByKind[k]...)
	}
	if len(wanted) == 0 {
		return want{state: "off", key: "off"}
	}
	userID, login, scopes, ok := c.Token.Self()
	if !ok || userID == "" {
		return want{state: "offline", detail: "sign in to Twitch on /setup", key: "signed-out"}
	}
	held := map[string]bool{}
	for _, s := range scopes {
		held[s] = true
	}
	for _, s := range wanted {
		if held[s.scope] {
			w.subs = append(w.subs, s)
		} else {
			w.missing = append(w.missing, s)
		}
	}
	h, found := c.Handlers(login)
	var types, missing []string
	for _, s := range w.subs {
		types = append(types, s.typ)
	}
	// The kinds without their scope are in the key too: ticking or unticking
	// one changes the status note, which only a new session works out.
	for _, s := range w.missing {
		missing = append(missing, s.typ)
	}
	w.userID, w.login, w.h = userID, login, h
	w.key = strings.Join([]string{userID, login, strings.Join(types, ","), "missing:" + strings.Join(missing, ","), boolKey(found)}, "|")
	switch {
	case !found:
		w.state, w.detail = "offline", "add your own channel, twitch.tv/"+login+", as a source"
	case len(w.subs) == 0:
		w.state, w.detail = "error", "Twitch events need permissions; grant them on /setup"
	default:
		w.ok = true
	}
	return w
}

func boolKey(b bool) string {
	if b {
		return "source"
	}
	return "no-source"
}

// outcome is how a session ended.
type outcome struct {
	idle bool  // nothing to retry until something changes; the status says why
	good bool  // it got as far as subscribing: the backoff starts over
	err  error // why it dropped, for the status line
}

// Run keeps a session going until ctx ends.
func (c *Client) Run(ctx context.Context) {
	c.init()
	attempts := 0
	for ctx.Err() == nil {
		w := c.want()
		if !w.ok {
			c.setStatus(w.state, w.detail)
			if !c.waitForChange(ctx, w.key, nil) {
				return
			}
			attempts = 0
			continue
		}
		sctx, cancel := context.WithCancel(ctx)
		done := make(chan outcome, 1)
		go func() {
			defer func() {
				if v := recover(); v != nil {
					c.logf(v)
					done <- outcome{err: errInternal}
				}
			}()
			done <- c.session(sctx, w)
		}()
		var out outcome
		changed := false
	running:
		for {
			select {
			case <-ctx.Done():
				cancel()
				<-done
				return
			case <-c.kick:
				if c.want().key != w.key {
					cancel()
					<-done
					changed = true
					break running
				}
				c.restatus()
			case out = <-done:
				cancel()
				break running
			}
		}
		cancel()
		if changed {
			attempts = 0
			continue
		}
		if out.idle {
			if !c.waitForChange(ctx, w.key, nil) {
				return
			}
			attempts = 0
			continue
		}
		if out.good {
			attempts = 0
		}
		delay := time.Duration(math.Min(30000, 1000*math.Pow(2, math.Min(float64(attempts), 5)))+c.Rand()*500) * time.Millisecond
		attempts++
		c.setStatus("connecting", reconnectDetail(out.err))
		if !c.waitForChange(ctx, w.key, c.After(delay)) {
			return
		}
	}
}

// waitForChange waits for a Kick that changes what's wanted, or for timer
// (nil: no timer). False when ctx ended.
func (c *Client) waitForChange(ctx context.Context, key string, timer <-chan time.Time) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case <-timer:
			return true
		case <-c.kick:
			if c.want().key != key {
				return true
			}
			c.restatus()
		}
	}
}

// sub is one EventSub subscription type this version shows. A kind may
// take more than one: redemptions are custom and built-in rewards, a
// hype train is begin and end. A session tracks each type on its own.
type sub struct {
	kind, typ, version, scope string
	label                     string // the kind, in the status line
	part                      string // this type alone, when its kind has more than one
	moderator                 bool   // the condition names the moderator too
}

// subs are the types this version can show, by config.json's kind names.
// Hype trains are begin and end only: progress fires on every
// contribution, too chatty for a chat overlay. v1 of both is deprecated.
// Polls and predictions skip progress for the same reason.
var subs = []sub{
	{kind: app.KindFollow, typ: "channel.follow", version: "2", scope: "moderator:read:followers", label: "follows", moderator: true},
	{kind: app.KindRedemption, typ: "channel.channel_points_custom_reward_redemption.add", version: "1", scope: "channel:read:redemptions", label: "redemptions", part: "custom rewards"},
	{kind: app.KindRedemption, typ: "channel.channel_points_automatic_reward_redemption.add", version: "2", scope: "channel:read:redemptions", label: "redemptions", part: "built-in rewards"},
	{kind: app.KindHypeTrain, typ: "channel.hype_train.begin", version: "2", scope: "channel:read:hype_train", label: "hype trains", part: "hype train starts"},
	{kind: app.KindHypeTrain, typ: "channel.hype_train.end", version: "2", scope: "channel:read:hype_train", label: "hype trains", part: "hype train ends"},
	{kind: app.KindPoll, typ: "channel.poll.begin", version: "1", scope: "channel:read:polls", label: "polls", part: "poll starts"},
	{kind: app.KindPoll, typ: "channel.poll.end", version: "1", scope: "channel:read:polls", label: "polls", part: "poll ends"},
	{kind: app.KindPrediction, typ: "channel.prediction.begin", version: "1", scope: "channel:read:predictions", label: "predictions", part: "prediction starts"},
	{kind: app.KindPrediction, typ: "channel.prediction.lock", version: "1", scope: "channel:read:predictions", label: "predictions", part: "prediction locks"},
	{kind: app.KindPrediction, typ: "channel.prediction.end", version: "1", scope: "channel:read:predictions", label: "predictions", part: "prediction ends"},
	{kind: app.KindShoutout, typ: "channel.shoutout.receive", version: "1", scope: "moderator:read:shoutouts", label: "shoutouts", moderator: true},
	{kind: app.KindCharity, typ: "channel.charity_campaign.donate", version: "1", scope: "channel:read:charity", label: "charity donations"},
	{kind: app.KindAdBreak, typ: "channel.ad_break.begin", version: "1", scope: "channel:read:ads", label: "ad breaks"},
}

var subByKind, subByType = func() (map[string][]sub, map[string]sub) {
	k, t := map[string][]sub{}, map[string]sub{}
	for _, s := range subs {
		k[s.kind], t[s.typ] = append(k[s.kind], s), s
	}
	return k, t
}()

// offDetail is the live status's note: which types aren't showing, and
// why, keyed by type. A kind whose types are all off for the same reason
// is named once.
func offDetail(off map[string]string) string {
	var parts []string
	done := map[string]bool{}
	for _, s := range subs {
		why, ok := off[s.typ]
		if !ok || done[s.kind] {
			continue
		}
		label := s.label
		if s.part != "" {
			same := true
			for _, o := range subByKind[s.kind] {
				if w, ok := off[o.typ]; !ok || w != why {
					same = false
				}
			}
			if same {
				done[s.kind] = true
			} else {
				label = s.part
			}
		}
		parts = append(parts, label+": "+why)
	}
	return strings.Join(parts, "; ")
}
