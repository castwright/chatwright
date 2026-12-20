package server

import (
	"context"
	"fmt"
	"net/http"

	"github.com/castwright/duplexchat/internal/gate"
)

// GET /api/act/twitch/modes?source=<id>: a channel's chat settings as they
// are now, so the dock's toggles start from the truth rather than from
// whatever was last clicked here. Same gate and opt-in as the actions; it
// changes nothing.

// ChatModes is a channel's chat settings, in the units Modes takes.
type ChatModes struct {
	Slow      int  `json:"slow"`      // seconds; 0 is off
	Followers int  `json:"followers"` // minutes; -1 is off
	Subs      bool `json:"subs"`
	EmoteOnly bool `json:"emoteOnly"`
	Unique    bool `json:"unique"`
}

// ModeReader reads a channel's chat settings. A platform's answer that
// isn't the settings comes back as a result, as an action's would.
type ModeReader interface {
	ReadModes(ctx context.Context, sub Subject) (ChatModes, SendResult, error)
}

const modesPath = "/api/act/twitch/modes"

func (s *Server) readModes(w http.ResponseWriter, r *http.Request) {
	// a GET from the page carries no Origin: checked when present, as
	// /api/act/state is; the token is still required
	if !s.gated(w, r, gate.IfPresent, true) {
		return
	}
	modes, out, refused := s.ReadModes(context.WithoutCancel(r.Context()), r.URL.Query().Get("source"))
	switch {
	case refused != nil:
		apiJSON(w, refused.Status, apiError{refused.Message, refused.Code})
	case modes != nil:
		apiJSON(w, http.StatusOK, struct {
			Modes *ChatModes `json:"modes"`
		}{modes})
	default:
		apiJSON(w, http.StatusOK, struct {
			Result Outcome `json:"result"`
		}{out})
	}
}

// ReadModes is a Twitch source's chat settings: the settings, or the
// platform's answer when it gave none.
func (s *Server) ReadModes(ctx context.Context, source string) (*ChatModes, Outcome, *ActRefused) {
	const platform = "twitch"
	if off := s.disabled(); off != "" {
		return nil, Outcome{}, &ActRefused{http.StatusConflict, off, "sending_disabled"}
	}
	if s.opts.Actions == nil || !s.opts.Actions.ActionOn(platform) {
		return nil, Outcome{}, refuse(http.StatusForbidden, "actions_off", "Channel actions are off for %s — turn them on in /setup.", label[platform])
	}
	ch, ok := s.sourceOf(platform, source)
	if !ok {
		return nil, Outcome{}, refuse(http.StatusBadRequest, "bad_request", "source must be one of your %s sources", label[platform])
	}
	reader, _ := s.opts.Moderators[platform].(ModeReader)
	if reader == nil {
		return nil, fail("unsupported", "Reading chat settings isn't in this build yet."), nil
	}
	m, res, err := runRead(ctx, reader, Subject{Source: source, Channel: ch})
	if err != nil {
		s.opts.Log("act:twitch:read-modes", err)
		return nil, fail("error", fmt.Sprintf("Couldn't reach %s.", label[platform])), nil
	}
	if !res.OK {
		return nil, Outcome{Code: res.Code, Reason: res.Reason, RetryAfter: res.RetryAfter}, nil
	}
	return &m, Outcome{}, nil
}

func runRead(ctx context.Context, reader ModeReader, sub Subject) (m ChatModes, res SendResult, err error) {
	defer func() {
		if v := recover(); v != nil {
			m, res, err = ChatModes{}, SendResult{}, fmt.Errorf("panic: %v", v)
		}
	}()
	return reader.ReadModes(ctx, sub)
}
