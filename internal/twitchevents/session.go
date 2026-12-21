package twitchevents

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
	"github.com/castwright/chatwright/internal/ws"
)

var (
	errInternal    = errors.New("internal error")
	errNoWelcome   = errors.New("Twitch didn't say welcome")
	errKeepalive   = errors.New("Twitch went quiet")
	errRateLimited = errors.New("Twitch rate limit")
)

// closeMeaning is Twitch's EventSub close codes.
var closeMeaning = map[int]string{
	4000: "internal server error",
	4001: "client sent inbound traffic",
	4002: "client failed ping-pong",
	4003: "connection unused",
	4004: "reconnect grace time expired",
	4005: "network timeout",
	4006: "network error",
	4007: "invalid reconnect",
}

// expiredDetail is what the card says when the sign-in dies.
const expiredDetail = "Twitch sign-in expired; sign in again on /setup"

func reconnectDetail(err error) string {
	var ce *ws.CloseError
	switch {
	case errors.As(err, &ce):
		if m, ok := closeMeaning[ce.Code]; ok {
			return fmt.Sprintf("Twitch closed the connection (%d, %s); reconnecting", ce.Code, m)
		}
		return fmt.Sprintf("Twitch closed the connection (%d); reconnecting", ce.Code)
	case err == nil:
		return "reconnecting"
	}
	return "lost the connection (" + err.Error() + "); reconnecting"
}

// envelope is every EventSub message.
type envelope struct {
	Metadata struct {
		MessageID        string `json:"message_id"`
		MessageType      string `json:"message_type"`
		MessageTimestamp string `json:"message_timestamp"`
		SubscriptionType string `json:"subscription_type"`
	} `json:"metadata"`
	Payload struct {
		Session struct {
			ID                      string `json:"id"`
			KeepaliveTimeoutSeconds int    `json:"keepalive_timeout_seconds"`
			ReconnectURL            string `json:"reconnect_url"`
		} `json:"session"`
		Subscription struct {
			Type   string `json:"type"`
			Status string `json:"status"`
		} `json:"subscription"`
		Event json.RawMessage `json:"event"`
	} `json:"payload"`
}

// link is one connection: dialled and read on its own goroutine, which
// hands every message (or the error that ended it) to the session.
type link struct {
	mu     sync.Mutex
	conn   Conn
	closed bool
}

type inbound struct {
	l    *link
	data []byte
	err  error
}

func (c *Client) open(ctx context.Context, url string, to chan<- inbound) *link {
	l := &link{}
	go func() {
		send := func(in inbound) bool {
			select {
			case to <- in:
				return true
			case <-ctx.Done():
				return false
			}
		}
		conn, err := c.Dial(ctx, url)
		if err != nil {
			send(inbound{l: l, err: err})
			return
		}
		l.mu.Lock()
		l.conn = conn
		closed := l.closed
		l.mu.Unlock()
		if closed {
			conn.Close(1000, "")
			return
		}
		for {
			b, err := conn.Read(ctx)
			if !send(inbound{l: l, data: b, err: err}) || err != nil {
				return
			}
		}
	}()
	return l
}

func (l *link) close() {
	l.mu.Lock()
	conn := l.conn
	l.closed = true
	l.mu.Unlock()
	if conn != nil {
		conn.Close(1000, "")
	}
}

// session runs one EventSub session: connect, subscribe, read, follow
// Twitch's reconnects. It returns when the connection is lost for good, or
// when there's nothing left to show.
func (c *Client) session(ctx context.Context, w want) (out outcome) {
	// The sockets are read under their own context, ended only after
	// they've been closed: cancelling ctx (a Kick, shutdown) then says
	// goodbye with a close frame instead of cutting the connection.
	ioCtx, stopIO := context.WithCancel(context.WithoutCancel(ctx))
	defer stopIO()
	c.setStatus("connecting", "")
	msgs := make(chan inbound)
	cur := c.open(ioCtx, c.URL, msgs)
	var next *link
	defer func() {
		cur.close()
		if next != nil {
			next.close()
		}
	}()

	sessionID := ""
	keepalive := c.WelcomeWait
	timer := time.NewTimer(keepalive)
	defer timer.Stop()
	reset := func() {
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(keepalive)
	}
	// off and live are by subscription type: one kind may have two
	off := map[string]string{}
	for _, s := range w.missing {
		off[s.typ] = "needs permission on /setup"
	}
	live := map[string]bool{}
	good := false
	defer func() { out.good = good }()

	for {
		var in inbound
		select {
		case <-ctx.Done():
			return outcome{err: ctx.Err()}
		case <-timer.C:
			if sessionID == "" {
				return outcome{err: errNoWelcome}
			}
			return outcome{err: errKeepalive}
		case in = <-msgs:
		}
		if in.l != cur && in.l != next {
			if in.err == nil {
				c.handle(w, in.data, live) // the old connection, after the swap: dedup covers it
			}
			continue
		}
		if in.err != nil {
			c.logClose(in.err)
			if in.l == next { // the new connection failed: start over and resubscribe
				return outcome{err: in.err}
			}
			if next != nil { // the old one closed first; the new one carries on
				cur, next = next, nil
				continue
			}
			return outcome{err: in.err}
		}
		reset()
		var env envelope
		if json.Unmarshal(in.data, &env) != nil {
			c.logf("EventSub sent something that isn't JSON: " + clip(in.data))
			continue
		}
		switch env.Metadata.MessageType {
		case "session_welcome":
			if secs := env.Payload.Session.KeepaliveTimeoutSeconds; secs > 0 {
				keepalive = time.Duration(secs)*time.Second + c.KeepaliveSlack
				reset()
			}
			if in.l == next { // reconnected: subscriptions moved with the session
				cur.close()
				cur, next = next, nil
				sessionID = env.Payload.Session.ID
				continue
			}
			if sessionID != "" {
				continue
			}
			sessionID = env.Payload.Session.ID
			o, done := c.subscribe(ctx, w, sessionID, live, off)
			if done {
				return o
			}
			good = true
			c.setStatus("live", offDetail(off))
		case "session_keepalive":
		case "notification":
			c.handle(w, in.data, live)
		case "session_reconnect":
			if url := env.Payload.Session.ReconnectURL; url != "" && next == nil {
				next = c.open(ioCtx, url, msgs)
			}
		case "revocation":
			s, ok := subByType[env.Payload.Subscription.Type]
			if !ok || !live[s.typ] {
				continue
			}
			delete(live, s.typ)
			off[s.typ] = revokedDetail(env.Payload.Subscription.Status)
			if env.Payload.Subscription.Status == "version_removed" {
				c.logf("Twitch withdrew " + s.typ + " v" + s.version + "; Chatwright needs an update")
			}
			if len(live) == 0 {
				c.setStatus("error", offDetail(off))
				return outcome{idle: true}
			}
			c.setStatus("live", offDetail(off))
		}
	}
}

func revokedDetail(status string) string {
	switch status {
	case "authorization_revoked":
		return "Twitch permission was removed; sign in again on /setup"
	case "user_removed":
		return "the Twitch account is gone or suspended"
	case "moderator_removed":
		return "no longer a moderator of the channel"
	case "version_removed":
		return "Twitch withdrew this event; Chatwright needs an update"
	}
	return "Twitch stopped sending it (" + status + ")"
}

func (c *Client) logClose(err error) {
	var ce *ws.CloseError
	if errors.As(err, &ce) && ce.Code >= 4000 && ce.Code <= 4007 {
		c.logf(fmt.Sprintf("EventSub closed: %d %s", ce.Code, closeMeaning[ce.Code]))
	}
}

func clip(b []byte) string {
	if len(b) > 200 {
		return string(b[:200]) + "…"
	}
	return string(b)
}

// subscribe asks for each wanted kind on this session, within Twitch's
// window. done means the session should end with o.
func (c *Client) subscribe(ctx context.Context, w want, sessionID string, live map[string]bool, off map[string]string) (o outcome, done bool) {
	for _, s := range w.subs {
		r, err := c.create(ctx, w.userID, sessionID, s)
		if r.Status == http.StatusTooManyRequests && err == nil {
			wait := c.resetIn(r)
			if wait > 8*time.Second {
				return outcome{err: errRateLimited}, true
			}
			select {
			case <-ctx.Done():
				return outcome{err: ctx.Err()}, true
			case <-c.After(wait):
			}
			r, err = c.create(ctx, w.userID, sessionID, s)
		}
		switch {
		case errors.Is(err, oauth.ErrSignedOut):
			c.setStatus("error", expiredDetail)
			return outcome{idle: true}, true
		case err != nil:
			return outcome{err: err}, true
		case r.Status == http.StatusAccepted || r.Status == http.StatusConflict:
			live[s.typ] = true
			delete(off, s.typ)
		case r.Status == http.StatusUnauthorized || r.Status == http.StatusForbidden:
			off[s.typ] = "needs permission on /setup"
		case r.Status == http.StatusTooManyRequests || r.Status >= 500:
			return outcome{err: fmt.Errorf("Twitch answered %d", r.Status)}, true
		default:
			msg := jsjson.ToString(get(r, "message"))
			c.logf(fmt.Sprintf("subscribing to %s: %d %s", s.typ, r.Status, msg))
			off[s.typ] = fmt.Sprintf("Twitch refused it (%d)", r.Status)
		}
	}
	if len(live) == 0 {
		c.setStatus("error", offDetail(off))
		return outcome{idle: true}, true
	}
	return outcome{}, false
}

func get(r oauth.Response, key string) any {
	v, _ := r.Object().Get(key)
	return v
}

// resetIn is how long until Twitch's rate limit resets (Ratelimit-Reset is
// a Unix time in seconds); a second when it doesn't say.
func (c *Client) resetIn(r oauth.Response) time.Duration {
	n, err := strconv.ParseInt(r.Header.Get("Ratelimit-Reset"), 10, 64)
	if err != nil {
		return time.Second
	}
	d := time.Unix(n, 0).Sub(c.Now())
	if d < 0 {
		return 0
	}
	return d
}

// create is POST /helix/eventsub/subscriptions for one kind on this session.
func (c *Client) create(ctx context.Context, userID, sessionID string, s sub) (oauth.Response, error) {
	cond := map[string]string{"broadcaster_user_id": userID}
	if s.moderator {
		cond["moderator_user_id"] = userID
	}
	body, err := json.Marshal(map[string]any{
		"type": s.typ, "version": s.version, "condition": cond,
		"transport": map[string]string{"method": "websocket", "session_id": sessionID},
	})
	if err != nil {
		return oauth.Response{}, err
	}
	return c.Token.Authorized(ctx, func(token, clientID string) (oauth.Response, error) {
		req, err := http.NewRequest(http.MethodPost, c.APIBase+"/helix/eventsub/subscriptions", bytes.NewReader(body))
		if err != nil {
			return oauth.Response{}, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Client-Id", clientID)
		req.Header.Set("Content-Type", "application/json")
		return oauth.Fetch(ctx, c.HTTP, req, c.Timeout)
	})
}
