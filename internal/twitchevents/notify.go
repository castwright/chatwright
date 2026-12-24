package twitchevents

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/castwright/chatwright/internal/app"
)

const (
	// dedupSize is how many message ids are remembered: Twitch delivers at
	// least once, and a redelivery keeps its id.
	dedupSize = 500
	// maxAge drops anything older, as Twitch advises against replays.
	maxAge = 10 * time.Minute
	// More than floodCount follows within floodWindow become one line that
	// counts up, until a floodWindow passes with no follow.
	floodCount  = 5
	floodWindow = 10 * time.Second
)

// handle shows one notification. A panic here loses that one event, never
// the session (as safeHandle does for IRC).
func (c *Client) handle(w want, data []byte, live map[string]bool) {
	defer func() {
		if v := recover(); v != nil {
			c.logf(v)
		}
	}()
	var env envelope
	if json.Unmarshal(data, &env) != nil || env.Metadata.MessageType != "notification" {
		return
	}
	id := env.Metadata.MessageID
	if id == "" || c.dup(id) {
		return
	}
	if at, err := time.Parse(time.RFC3339Nano, env.Metadata.MessageTimestamp); err == nil && c.Now().Sub(at) > maxAge {
		return
	}
	typ := env.Metadata.SubscriptionType
	if typ == "" {
		typ = env.Payload.Subscription.Type
	}
	s, ok := subByType[typ]
	if !ok || !live[s.typ] {
		return
	}
	switch s.typ {
	case "channel.follow":
		c.follow(w, id, env.Payload.Event)
	case "channel.channel_points_custom_reward_redemption.add":
		c.redemption(w, id, env.Payload.Event)
	case "channel.channel_points_automatic_reward_redemption.add":
		c.builtinRedemption(w, id, env.Payload.Event)
	case "channel.hype_train.begin", "channel.hype_train.end":
		c.hypeTrain(w, id, s.typ == "channel.hype_train.end", env.Payload.Event)
	case "channel.poll.begin", "channel.poll.end":
		c.poll(w, id, s.typ == "channel.poll.end", env.Payload.Event)
	case "channel.prediction.begin", "channel.prediction.lock", "channel.prediction.end":
		c.prediction(w, id, strings.TrimPrefix(s.typ, "channel.prediction."), env.Payload.Event)
	case "channel.shoutout.receive":
		c.shoutout(w, id, env.Payload.Event)
	case "channel.charity_campaign.donate":
		c.charity(w, id, env.Payload.Event)
	case "channel.ad_break.begin":
		c.adBreak(w, id, env.Payload.Event)
	}
}

// dup remembers id and says whether it was already seen this run.
func (c *Client) dup(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.seen == nil {
		c.seen = map[string]bool{}
	}
	if c.seen[id] {
		return true
	}
	c.seen[id] = true
	c.seenRing = append(c.seenRing, id)
	if len(c.seenRing) > dedupSize {
		delete(c.seen, c.seenRing[0])
		c.seenRing = c.seenRing[1:]
	}
	return false
}

type eventUser struct {
	UserID    string `json:"user_id"`
	UserLogin string `json:"user_login"`
	UserName  string `json:"user_name"`
}

func (u eventUser) author() app.Author {
	name := u.UserName
	if name == "" {
		name = u.UserLogin
	}
	login := u.UserLogin
	return app.Author{Name: name, Roles: []string{}, Key: &login}
}

func (u eventUser) user() app.EventUser {
	return app.EventUser{ID: u.UserID, Login: u.UserLogin, Display: u.author().Name}
}

// at is the event's own time when Twitch gives one, else now.
func (c *Client) at(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return app.EventAt(t)
	}
	return app.EventAt(c.Now())
}

// publish sends one line through the source's handlers. An event that
// wouldn't pass Castwright's checks still shows, without the event object.
func (c *Client) publish(w want, id string, author app.Author, text string, ev app.Event) {
	fields := app.EventLine(id, author, text, ev)
	if err := ev.Validate(); err != nil {
		c.logf("event " + id + ": " + err.Error())
		fields = fields[:len(fields)-1]
	}
	if w.h.Message != nil {
		w.h.Message(fields)
	}
}

// follow is channel.follow v2.
func (c *Client) follow(w want, id string, raw json.RawMessage) {
	var e struct {
		eventUser
		FollowedAt string `json:"followed_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("follow event: " + err.Error())
		return
	}
	if c.flooded(w, id) {
		return
	}
	a := e.author()
	c.publish(w, "tw:es:"+id, a, a.Name+" followed!", app.Event{
		PlatformID: id, At: c.at(e.FollowedAt), Platform: "twitch", Kind: app.KindFollow, User: e.user(),
	})
}

// followFlood is the follow counter for bot floods.
type followFlood struct {
	recent []time.Time
	id     string // the first follow of the flood; "" when there's none
	n      int
	last   time.Time
	shown  string // the line on screen now
}

// flooded counts one follow and says whether it went into a flood line
// instead of a line of its own. The line counts up by replacing itself:
// the pages keep the first line with any id, so each count is a new one.
func (c *Client) flooded(w want, msgID string) bool {
	now := c.Now()
	c.mu.Lock()
	f := &c.follows
	keep := f.recent[:0]
	for _, t := range f.recent {
		if now.Sub(t) <= floodWindow {
			keep = append(keep, t)
		}
	}
	f.recent = append(keep, now)
	if f.id != "" && now.Sub(f.last) > floodWindow {
		f.id, f.n, f.shown = "", 0, ""
	}
	if f.id == "" && len(f.recent) <= floodCount {
		c.mu.Unlock()
		return false
	}
	if f.id == "" {
		f.id = msgID
	}
	f.n++
	f.last = now
	old := f.shown
	// The pages read this prefix as a follow line (public/event-lines.js).
	f.shown = "tw:es:follows:" + f.id + ":" + strconv.Itoa(f.n)
	id, n := f.shown, f.n
	c.mu.Unlock()

	if old != "" && w.h.Remove != nil {
		w.h.Remove(old)
	}
	text := fmt.Sprintf("+%d new followers", n)
	if n == 1 {
		text = "+1 new follower"
	}
	if w.h.Message != nil {
		w.h.Message([]app.Field{
			{Key: "id", Value: id},
			{Key: "kind", Value: "system"},
			{Key: "author", Value: app.Author{Name: "Twitch", Roles: []string{}}},
			{Key: "parts", Value: []app.Part{}},
			{Key: "system", Value: text},
		})
	}
	return true
}

// redemption is channel.channel_points_custom_reward_redemption.add v1.
// The viewer's text isn't repeated: IRC already shows it as chat.
func (c *Client) redemption(w want, id string, raw json.RawMessage) {
	var e struct {
		eventUser
		RedeemedAt string `json:"redeemed_at"`
		Reward     struct {
			ID    string `json:"id"`
			Title string `json:"title"`
			Cost  int64  `json:"cost"`
		} `json:"reward"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("redemption event: " + err.Error())
		return
	}
	a := e.author()
	c.publish(w, "tw:es:"+id, a, fmt.Sprintf("%s redeemed %s (%d)", a.Name, e.Reward.Title, e.Reward.Cost), app.Event{
		PlatformID: id, At: c.at(e.RedeemedAt), Platform: "twitch", Kind: app.KindRedemption, User: e.user(),
		Reward: reward(e.Reward.ID, e.Reward.Title),
	})
}

// reward is the typed event's reward, cut to Castwright's limits so the
// engine never refuses the event over it. Nil when Twitch named nothing.
func reward(id, title string) *app.Reward {
	r := app.Reward{ID: cut(id, app.MaxEventPlatformID), Title: cut(title, app.MaxEventName)}
	if r == (app.Reward{}) {
		return nil
	}
	return &r
}

// cut is s to at most n characters.
func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// builtinRewards are Twitch's names for its built-in rewards, as the
// channel's reward list shows them.
var builtinRewards = map[string]string{
	"single_message_bypass_sub_mode":   "Send a Message in Sub-Only Mode",
	"send_highlighted_message":         "Highlight My Message",
	"random_sub_emote_unlock":          "Unlock a Random Sub Emote",
	"chosen_sub_emote_unlock":          "Choose an Emote to Unlock",
	"chosen_modified_sub_emote_unlock": "Modify a Single Emote",
}

// builtinName is a built-in reward's name. A type Twitch adds later reads
// as its words: "gigantify_an_emote" → "Gigantify An Emote".
func builtinName(typ string) string {
	if n, ok := builtinRewards[typ]; ok {
		return n
	}
	words := strings.Fields(strings.ReplaceAll(typ, "_", " "))
	if len(words) == 0 {
		return "a built-in reward"
	}
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// builtinRedemption is channel.channel_points_automatic_reward_redemption.add
// v2: Twitch's built-in rewards. Like a custom reward's line, it names the
// reward only. Twitch gives a built-in reward no id, so the typed event's
// reward has the title alone. On the two kinds that carry a message, IRC already shows
// that message as a chat line.
func (c *Client) builtinRedemption(w want, id string, raw json.RawMessage) {
	var e struct {
		eventUser
		RedeemedAt string `json:"redeemed_at"`
		Reward     struct {
			Type          string `json:"type"`
			ChannelPoints int64  `json:"channel_points"`
		} `json:"reward"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("built-in redemption event: " + err.Error())
		return
	}
	a := e.author()
	name := builtinName(e.Reward.Type)
	c.publish(w, "tw:es:"+id, a, fmt.Sprintf("%s redeemed %s (%d)", a.Name, name, e.Reward.ChannelPoints), app.Event{
		PlatformID: id, At: c.at(e.RedeemedAt), Platform: "twitch", Kind: app.KindRedemption, User: e.user(),
		Reward: reward("", name),
	})
}

// hypeTrain is channel.hype_train.begin and .end v2: one line when a train
// starts and one when it ends. Progress isn't shown (it fires on every
// contribution), nor are the top contributors. Begin and end of one train
// share its id but not their message ids, so both show.
func (c *Client) hypeTrain(w want, id string, ended bool, raw json.RawMessage) {
	var e struct {
		Type      string `json:"type"`
		Shared    bool   `json:"is_shared_train"`
		Level     int64  `json:"level"`
		Total     int64  `json:"total"`
		Goal      int64  `json:"goal"`
		StartedAt string `json:"started_at"`
		EndedAt   string `json:"ended_at"`
	}
	if err := json.Unmarshal(raw, &e); err != nil {
		c.logf("hype train event: " + err.Error())
		return
	}
	level := uint32(min(max(e.Level, 0), math.MaxUint32))
	amount := app.HypeTrainAmount{Level: level, Total: uint64(max(e.Total, 0)), Ended: ended}
	name := trainName(e.Type, e.Shared)
	text := fmt.Sprintf("%s level %d!", name, level)
	at := e.StartedAt
	if ended {
		text = fmt.Sprintf("%s ended at level %d!", name, level)
		at = e.EndedAt
	} else if e.Goal > 0 {
		g := uint64(e.Goal)
		amount.Goal = &g
	}
	c.publish(w, "tw:es:"+id, app.Author{Name: "Hype Train", Roles: []string{}}, text, app.Event{
		PlatformID: id, At: c.at(at), Platform: "twitch", Kind: app.KindHypeTrain, Amount: amount,
	})
}

// trainName is what the line calls the train. v2's type is regular,
// golden_kappa, treasure or mythic, and a train may be shared between
// channels. Mythic and unknown types read as a plain Hype Train.
func trainName(typ string, shared bool) string {
	name := "Hype Train"
	switch typ {
	case "golden_kappa":
		name = "Golden Kappa Train"
	case "treasure":
		name = "Treasure Train"
	}
	if shared {
		name = "Shared " + name
	}
	return name
}
