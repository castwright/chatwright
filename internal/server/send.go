package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/castwright/chatwright/internal/gate"
	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/targets"
)

// POST /api/send (lib/sendapi.js at 29a9d2c). A reply goes only where the
// page said it would: the dock sends back the target keys it was showing.

// SendResult is a sender's answer. OK with an optional ID, or a failure
// with the platform's code and reason; RetryAfter is in whole seconds.
type SendResult struct {
	OK         bool
	ID         string
	Code       string
	Reason     string
	RetryAfter int
}

// Outcome is one platform's answer to a reply: a SendResult as the dock
// reads it.
type Outcome struct {
	OK         bool   `json:"ok"`
	ID         string `json:"id,omitempty"`
	Code       string `json:"code,omitempty"`
	Reason     string `json:"reason,omitempty"`
	RetryAfter int    `json:"retryAfter,omitempty"`
}

func fail(code, reason string) Outcome { return Outcome{Code: code, Reason: reason} }

var breaks = regexp.MustCompile(`[\r\n\t]+`)

// jsTrim is String#trim.
func jsTrim(s string) string { return jsjson.Trim(s) }

// send is POST /api/send.
func (s *Server) send(w http.ResponseWriter, r *http.Request) {
	if !s.gated(w, r, gate.Require, true) {
		return
	}
	body, err := readJSON(r)
	if err != nil {
		apiJSON(w, http.StatusBadRequest, apiError{err.Error(), "bad_request"})
		return
	}
	tv, _ := body.Get("target")
	target, _ := tv.(string)
	raw, _ := body.Get("text")
	text, _ := raw.(string)
	// The dock always says where it expects each reply to go. A key that's
	// missing or isn't a string matches no target.
	expect := map[string]*string{}
	if ev, _ := body.Get("expect"); ev != nil {
		if o, ok := ev.(*jsjson.Object); ok {
			for _, p := range platforms {
				if v, _ := o.Get(p); v != nil {
					if k, isString := v.(string); isString {
						expect[p] = &k
					}
				}
			}
		}
	}
	// a send carries on if the page goes away: it may already be on the wire
	wanted, results, refused := s.Reply(context.WithoutCancel(r.Context()), Reply{Target: target, Text: text, Expect: expect, CheckTarget: true})
	if refused != nil {
		apiJSON(w, http.StatusBadRequest, refused.body())
		return
	}
	apiJSON(w, http.StatusOK, struct {
		Results resultsJSON `json:"results"`
	}{resultsJSON{wanted, results}})
}

// Reply is one reply, from the dock or from another program on this
// machine (Castwright's chat.send, #113).
type Reply struct {
	Target string // twitch, youtube or both
	Text   string // trimmed, line breaks folded to spaces

	// CheckTarget sends only where the caller expects: Expect[platform] must
	// be that platform's current target key, and a nil or missing key
	// matches nothing. The dock always checks. A caller that doesn't show
	// the target leaves it false and sends wherever it now points.
	CheckTarget bool
	Expect      map[string]*string
}

// ReplyRefused is a reply refused before anything was sent: a bad target,
// nothing to send, or too long for a platform.
type ReplyRefused struct {
	Message  string
	Code     string // bad_target, empty or too_long
	Platform string // too_long: the platform with the lowest limit it broke
	Limit    int
	Length   int
}

func (e *ReplyRefused) body() any {
	if e.Code != "too_long" {
		return apiError{e.Message, e.Code}
	}
	return struct {
		Error    string `json:"error"`
		Code     string `json:"code"`
		Platform string `json:"platform"`
		Limit    int    `json:"limit"`
		Length   int    `json:"length"`
	}{e.Message, e.Code, e.Platform, e.Limit, e.Length}
}

// Reply sends text where r says, with the dock's checks: the target is
// twitch, youtube or both, there's something to send, it fits every
// platform's limit (checked before anything is sent, so a "both" can't land
// on one chat only), and, when asked, the target hasn't moved. It returns
// the platforms tried, in order, with each one's outcome.
func (s *Server) Reply(ctx context.Context, r Reply) (wanted []string, outcomes []Outcome, refused *ReplyRefused) {
	switch {
	case r.Target == "both":
		wanted = platforms
	case label[r.Target] != "":
		wanted = []string{r.Target}
	default:
		return nil, nil, &ReplyRefused{Message: "target must be twitch, youtube or both", Code: "bad_target"}
	}
	text := jsTrim(breaks.ReplaceAllString(r.Text, " "))
	if text == "" {
		return nil, nil, &ReplyRefused{Message: "Nothing to send.", Code: "empty"}
	}
	length := utf8.RuneCountInString(text)
	var over []string
	for _, p := range wanted {
		if length > s.limit(p) {
			over = append(over, p)
		}
	}
	sort.SliceStable(over, func(i, j int) bool { return s.limit(over[i]) < s.limit(over[j]) })
	if len(over) > 0 {
		p := over[0]
		return nil, nil, &ReplyRefused{
			Message: fmt.Sprintf("Too long for %s — %d characters at most, this is %d. Nothing was sent.", label[p], s.limit(p), length),
			Code:    "too_long", Platform: p, Limit: s.limit(p), Length: length,
		}
	}
	all := s.targets()
	outcomes = make([]Outcome, len(wanted))
	var wg sync.WaitGroup
	for i, p := range wanted {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcomes[i] = s.sendOne(ctx, p, text, all, r.CheckTarget, r.Expect[p])
		}()
	}
	wg.Wait()
	return wanted, outcomes, nil
}

// resultsJSON keeps the platforms in a fixed order. (Node's follows which
// send finished first; the dock reads them by name.)
type resultsJSON struct {
	keys []string
	vals []Outcome
}

func (r resultsJSON) MarshalJSON() ([]byte, error) {
	var b strings.Builder
	b.WriteByte('{')
	for i, k := range r.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		v, err := marshalNoEscape(r.vals[i])
		if err != nil {
			return nil, err
		}
		fmt.Fprintf(&b, "%q:%s", k, v)
	}
	b.WriteByte('}')
	return []byte(b.String()), nil
}

// marshalNoEscape is json.Marshal without HTML escaping, as JSON.stringify.
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func (s *Server) sendOne(ctx context.Context, p, text string, all map[string]targets.Target, check bool, expect *string) (res Outcome) {
	if off := s.disabled(); off != "" {
		return fail("sending_disabled", off)
	}
	snd := s.opts.Senders[p]
	if snd == nil {
		return fail("unavailable", fmt.Sprintf("Sending to %s isn't in this build.", label[p]))
	}
	if !snd.Status().SignedIn {
		return fail("not_signed_in", fmt.Sprintf("Not signed in to %s — open /setup.", label[p]))
	}
	t, ok := all[p]
	if !ok || !t.Pinned {
		if len(t.Choices) > 0 {
			return fail("no_target", fmt.Sprintf("No %s reply target is chosen — pick one in the dock.", label[p]))
		}
		return fail("no_target", fmt.Sprintf("No %s chat is connected in the panel.", label[p]))
	}
	// the page says where the reply is going; send only if that's still true
	if check && (expect == nil || *expect != t.Key) {
		return fail("target_changed", fmt.Sprintf("The %s reply target is now %s — check it and send again.", label[p], t.Label))
	}
	defer func() {
		if v := recover(); v != nil {
			s.opts.Log("send:"+p, v)
			res = fail("error", fmt.Sprintf("Couldn't reach %s.", label[p]))
		}
	}()
	r, err := snd.Send(ctx, text, t)
	if err != nil {
		s.opts.Log("send:"+p, err)
		return fail("error", fmt.Sprintf("Couldn't reach %s.", label[p]))
	}
	if r.OK {
		return Outcome{OK: true, ID: r.ID}
	}
	code, reason := r.Code, r.Reason
	if code == "" {
		code = "failed"
	}
	if reason == "" {
		reason = "The platform refused the message."
	}
	return Outcome{Code: code, Reason: reason, RetryAfter: r.RetryAfter}
}
