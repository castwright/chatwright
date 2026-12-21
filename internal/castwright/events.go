package castwright

import (
	"encoding/json"
	"strings"

	"github.com/castwright/chatwright/internal/app"
)

// The feed's stream events, mapped onto the engine's (plugin API §9, §10):
// stream-events.publish for each event, stream-events.remove when a
// moderator takes a line or a user away, and data.set for viewer counts.
// The caller checks the scope and the slot for each; this only says what.

// outCall is one call to make, and what it needs: a scope, and the slot
// that makes this copy the provider.
type outCall struct {
	method string
	params any
	scope  string
	slot   string
}

// eventRef is what a removal needs to know about a published event.
type eventRef struct {
	platform   string
	platformID string
	user       app.EventUser
}

// eventHead is the part of an event this side reads; the rest passes
// through as the reader wrote it.
type eventHead struct {
	PlatformID string        `json:"platform_id"`
	Platform   string        `json:"platform"`
	Kind       string        `json:"kind"`
	User       app.EventUser `json:"user"`
	Test       bool          `json:"test"`
}

// eventFrame is a feed frame that carries an event: the listener-only
// "event" note (app.EventNote) or an EventSub "msg" line.
type eventFrame struct {
	Type    string                 `json:"type"`
	ID      string                 `json:"id"`
	Line    string                 `json:"line"`
	Source  string                 `json:"source"`
	Key     string                 `json:"key"`
	Event   json.RawMessage        `json:"event"`
	Viewers map[string]viewerCount `json:"viewers"`
}

type viewerCount struct {
	State string   `json:"state"`
	Count *float64 `json:"count"`
}

// removal is stream-events.remove's params.
type removal struct {
	Platform  string      `json:"platform"`
	User      removalUser `json:"user"`
	MessageID string      `json:"message_id,omitempty"`
	EventID   string      `json:"event_id,omitempty"`
}

// dataSet is data.set's params.
type dataSet struct {
	Key   string   `json:"key"`
	Value *float64 `json:"value"`
}

// eventMapper keeps what removals and counts need. One per connection,
// used by one goroutine.
type eventMapper struct {
	platformOf func(source string) string
	lines      map[string]eventRef // chat line id → its event
	lineOrder  []string
	users      map[string]app.EventUser // platform + "\x00" + author key → who
	userOrder  []string
	viewers    map[string]*float64 // what each viewers.<platform> was last set to
}

func newEventMapper(platformOf func(string) string) *eventMapper {
	return &eventMapper{platformOf: platformOf, lines: map[string]eventRef{}, users: map[string]app.EventUser{}, viewers: map[string]*float64{}}
}

// mapFrame is the calls a feed frame makes, if any.
func (m *eventMapper) mapFrame(raw []byte) []outCall {
	var f eventFrame
	if json.Unmarshal(raw, &f) != nil {
		return nil
	}
	switch f.Type {
	case "event":
		return m.event(f.Line, f.Event)
	case "msg":
		if len(f.Event) > 0 && string(f.Event) != "null" {
			return m.event(f.ID, f.Event)
		}
	case "remove":
		ref, ok := m.lines[f.ID]
		if !ok {
			ref, ok = m.lines[strings.TrimSuffix(f.ID, ":msg")]
		}
		if !ok || ref.platformID == "" {
			return nil
		}
		r := removal{Platform: ref.platform, User: who(ref.user)}
		if ref.platform == "youtube" {
			r.EventID = ref.platformID // the item that was the event is gone: so is the event
		} else {
			r.MessageID = ref.platformID // a deleted message: its text goes
		}
		return []outCall{m.call("stream-events.remove", r, ref.platform)}
	case "removeAuthor":
		p := m.platformOf(f.Source)
		if !knownPlatform(p) || f.Key == "" {
			return nil
		}
		u, ok := m.users[p+"\x00"+f.Key]
		if !ok {
			if p != "youtube" {
				return nil // a Twitch login isn't the id its events carry
			}
			u = app.EventUser{ID: f.Key} // a YouTube key is the channel id events carry
		}
		return []outCall{m.call("stream-events.remove", removal{Platform: p, User: who(u)}, p)}
	case "viewers":
		var out []outCall
		for _, p := range []string{"twitch", "youtube"} {
			c, ok := f.Viewers[p]
			if !ok {
				continue
			}
			var v *float64
			switch c.State {
			case "live":
				v = c.Count
			case "offline", "none":
			default:
				continue // unknown or error: leave the last count
			}
			if old, seen := m.viewers[p]; seen && sameCount(old, v) {
				continue
			}
			out = append(out, outCall{"data.set", dataSet{"viewers." + p, v}, "data:write:own", "viewers." + p})
		}
		return out
	}
	return nil
}

// sent records that a call went out, so a count isn't set twice.
func (m *eventMapper) sent(c outCall) {
	if d, ok := c.params.(dataSet); ok {
		m.viewers[strings.TrimPrefix(d.Key, "viewers.")] = d.Value
	}
}

func sameCount(a, b *float64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func (m *eventMapper) call(method string, params any, platform string) outCall {
	return outCall{method, params, "events:publish:" + platform, "events." + platform}
}

// event publishes one event: never a test, never a kind only Chatwright
// knows.
func (m *eventMapper) event(line string, raw json.RawMessage) []outCall {
	var h eventHead
	if json.Unmarshal(raw, &h) != nil || h.Test || !knownPlatform(h.Platform) || !(app.Event{Kind: h.Kind}).Forwarded() {
		return nil
	}
	if line != "" {
		if _, ok := m.lines[line]; !ok {
			remember(m.lines, &m.lineOrder, line, eventRef{h.Platform, h.PlatformID, h.User})
		}
	}
	if !h.User.Anonymous {
		key := h.User.ID // YouTube's author key is the channel id
		if h.Platform == "twitch" {
			key = h.User.Login // Twitch's is the login
		}
		if key != "" {
			remember(m.users, &m.userOrder, h.Platform+"\x00"+key, h.User)
		}
	}
	return []outCall{m.call("stream-events.publish", raw, h.Platform)}
}

// removalUser is whose events go: matched by id, else login.
type removalUser struct {
	ID    string `json:"id,omitempty"`
	Login string `json:"login,omitempty"`
}

// who is a user as a removal names them: as the events did.
func who(u app.EventUser) removalUser {
	return removalUser{ID: u.ID, Login: u.Login}
}

// remember keeps the last recentCap entries.
func remember[V any](m map[string]V, order *[]string, k string, v V) {
	if _, ok := m[k]; !ok {
		*order = append(*order, k)
		if len(*order) > recentCap {
			delete(m, (*order)[0])
			*order = (*order)[1:]
		}
	}
	m[k] = v
}
