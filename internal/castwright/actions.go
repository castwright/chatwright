package castwright

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/castwright/chatwright/internal/server"
)

// Actions (#113): the dock's controls as plugin actions, for the desk's
// chat panel, the tablet page and Stream Deck keys. Each calls the code the
// dock's own endpoint calls. The engine has already checked the params
// against the action's schema (castwright/schemas/), so what's checked here
// is only what a schema can't say.
//
// They come down the authenticated plugin socket, not from a page, so the
// page gate (Origin, the dock token) isn't theirs to pass. The dock's own
// sending checks all apply.

// Controls is what the actions drive: Chatwright's server and app.
type Controls interface {
	Reply(ctx context.Context, r server.Reply) ([]string, []server.Outcome, *server.ReplyRefused)
	Platforms() server.Platforms
	PickTarget(platform, source string) bool
	Clear(platform string) // "" for every platform
}

// actionIDs are the actions offered, in the manifest's order.
var actionIDs = []string{"chat.send", "chat.clear", "chat.target.get", "chat.target.set"}

// Error is an action's failure, as plugin.action.result carries it.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// runAction runs one action and returns its result or its error.
func runAction(ctx context.Context, c Controls, action string, params json.RawMessage) (any, *Error) {
	if c == nil {
		return nil, &Error{Code: 404, Message: "Chatwright offers no action called " + action}
	}
	if len(params) == 0 || string(params) == "null" {
		params = json.RawMessage("{}")
	}
	switch action {
	case "chat.send":
		return chatSend(ctx, c, params)
	case "chat.clear":
		var p struct {
			Platform string `json:"platform"`
		}
		if err := json.Unmarshal(params, &p); err != nil || (p.Platform != "" && !knownPlatform(p.Platform)) {
			return nil, &Error{Code: 400, Message: "platform must be twitch or youtube, or left out for both"}
		}
		c.Clear(p.Platform)
		return map[string]any{"cleared": platformOrBoth(p.Platform)}, nil
	case "chat.target.get":
		return targetsView(c.Platforms()), nil
	case "chat.target.set":
		var p struct {
			Platform string `json:"platform"`
			Source   string `json:"source"`
		}
		if err := json.Unmarshal(params, &p); err != nil || !knownPlatform(p.Platform) || p.Source == "" {
			return nil, &Error{Code: 400, Message: "chat.target.set wants a platform (twitch or youtube) and a source id from chat.target.get"}
		}
		if !c.PickTarget(p.Platform, p.Source) {
			return nil, &Error{Code: 400, Message: "No such source for that platform."}
		}
		return targetsView(c.Platforms()), nil
	}
	return nil, &Error{Code: 404, Message: "Chatwright offers no action called " + action}
}

func platformOrBoth(p string) string {
	if p == "" {
		return "both"
	}
	return p
}

// chatSend is chat.send {platform, text, target?}: the dock's send. With
// target, each platform's reply goes out only if its target key is still
// the one given (what the caller was showing); without, replies go wherever
// the targets point now.
func chatSend(ctx context.Context, c Controls, params json.RawMessage) (any, *Error) {
	var p struct {
		Platform string             `json:"platform"`
		Text     *string            `json:"text"`
		Target   map[string]*string `json:"target"`
	}
	if err := json.Unmarshal(params, &p); err != nil || p.Text == nil {
		return nil, &Error{Code: 400, Message: "chat.send wants a platform (twitch, youtube or both) and text"}
	}
	wanted, outcomes, refused := c.Reply(context.WithoutCancel(ctx), server.Reply{
		Target: p.Platform, Text: *p.Text, CheckTarget: p.Target != nil, Expect: p.Target,
	})
	if refused != nil {
		data := map[string]any{"code": refused.Code}
		if refused.Code == "too_long" {
			data["platform"], data["limit"], data["length"] = refused.Platform, refused.Limit, refused.Length
		}
		return nil, &Error{Code: 400, Message: refused.Message, Data: data}
	}
	results := make(map[string]server.Outcome, len(wanted))
	sent := 0
	for i, platform := range wanted {
		results[platform] = outcomes[i]
		if outcomes[i].OK {
			sent++
		}
	}
	if sent > 0 {
		// One of two landing is a result, not an error: the caller reads
		// each platform's outcome, as the dock does.
		return map[string]any{"sent": sent, "results": results}, nil
	}
	// Nothing was sent: an error, with the first platform's reason.
	first := outcomes[0]
	msg := first.Reason
	if len(wanted) > 1 {
		var parts []string
		for i, platform := range wanted {
			parts = append(parts, fmt.Sprintf("%s: %s", platformLabel(platform), outcomes[i].Reason))
		}
		msg = strings.Join(parts, " ")
	}
	return nil, &Error{Code: sendStatus(first), Message: msg, Data: map[string]any{"results": results}}
}

func platformLabel(p string) string {
	if p == "youtube" {
		return "YouTube"
	}
	return "Twitch"
}

// sendStatus is the HTTP status a failed send reads as.
func sendStatus(o server.Outcome) int {
	switch o.Code {
	case "sending_disabled", "not_signed_in", "no_target", "target_changed":
		return 409 // Chatwright's state, not the request
	case "unavailable":
		return 503
	case "rate_limited":
		return 429
	}
	if o.RetryAfter > 0 {
		return 429
	}
	return 502 // the platform said no, or couldn't be reached
}

// TargetView is one platform's reply target for chat.target.get: where
// replies go now, its key (to pass back as chat.send's target), and the
// sources to pick from.
type TargetView struct {
	SignedIn bool         `json:"signed_in"`
	As       *string      `json:"as"`
	Target   *string      `json:"target"`
	Key      *string      `json:"key"`
	Choices  []ChoiceView `json:"choices"`
	Limit    int          `json:"max_length"`
	Note     string       `json:"note,omitempty"`
	Warning  string       `json:"warning,omitempty"`
}

// ChoiceView is a source replies can go to.
type ChoiceView struct {
	Source string `json:"source"`
	Label  string `json:"label"`
}

func targetsView(p server.Platforms) map[string]TargetView {
	one := func(s server.PlatformStatus) TargetView {
		v := TargetView{SignedIn: s.SignedIn, As: s.As, Target: s.Target, Key: s.TargetKey, Limit: s.MaxLength, Warning: s.Warning, Choices: []ChoiceView{}}
		if !s.SignedIn || !s.Available {
			v.Note = s.Detail
		}
		for _, c := range s.Choices {
			v.Choices = append(v.Choices, ChoiceView{Source: c.ID, Label: c.Label})
		}
		return v
	}
	return map[string]TargetView{"twitch": one(p.Twitch), "youtube": one(p.YouTube)}
}
