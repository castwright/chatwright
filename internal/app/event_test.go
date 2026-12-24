package app

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/castwright/chatwright/internal/golden"
	"github.com/castwright/chatwright/internal/sources"
)

var update = flag.Bool("update", false, "rewrite testdata/events from the code")

func u64(n uint64) *uint64 { return &n }

// eventLines are the lines #110 step 5 will publish, as the hub sends them.
var eventLines = []struct {
	name   string
	fields []Field
}{
	{"follow", EventLine("tw:es:f1", Author{"Viewer", nil, []string{}, str("viewer")}, "Viewer followed!", Event{
		PlatformID: "f1", At: "2026-12-06T20:01:02.123Z", Platform: "twitch", Kind: KindFollow,
		User: EventUser{ID: "123", Login: "viewer", Display: "Viewer"},
	})},
	{"redemption", EventLine("tw:es:r1", Author{"Viewer", nil, []string{}, str("viewer")}, "Viewer redeemed Hydrate (500)", Event{
		PlatformID: "r1", At: "2026-12-06T20:01:02Z", Platform: "twitch", Kind: KindRedemption,
		User:   EventUser{ID: "123", Login: "viewer", Display: "Viewer"},
		Reward: &Reward{ID: "92af127c-7326-4483-a52b-b0da0be61c01", Title: "Hydrate"},
	})},
	{"hype_train_begin", EventLine("tw:es:h1", Author{"Hype Train", nil, []string{}, nil}, "Hype Train level 1!", Event{
		PlatformID: "h1", At: "2026-12-06T20:01:02Z", Platform: "twitch", Kind: KindHypeTrain,
		User: EventUser{}, Amount: HypeTrainAmount{Level: 1, Total: 137, Goal: u64(500)},
	})},
	{"hype_train_end", EventLine("tw:es:h2", Author{"Hype Train", nil, []string{}, nil}, "Hype Train ended at level 3!", Event{
		PlatformID: "h2", At: "2026-12-06T20:06:02Z", Platform: "twitch", Kind: KindHypeTrain,
		User: EventUser{}, Amount: HypeTrainAmount{Level: 3, Total: 1800, Ended: true},
	})},
	{"gift_anonymous", EventLine("tw:g1", Author{"AnAnonymousGifter", nil, []string{}, str("ananonymousgifter")}, "An anonymous user gifted 5 Tier 1 Subs!", Event{
		PlatformID: "g1", At: "2026-12-06T20:01:02Z", Platform: "twitch", Kind: KindGift,
		User: EventUser{Display: "AnAnonymousGifter", Anonymous: true}, Amount: SubsAmount{Count: 5, Tier: "1000"},
	})},
	{"super_chat", EventLine("yt:s1", Author{"Fan", nil, []string{}, str("UCfan")}, "Fan sent €2.00", Event{
		PlatformID: "s1", At: "2026-12-06T20:01:02Z", Platform: "youtube", Kind: KindSuperChat,
		User: EventUser{ID: "UCfan", Display: "Fan"}, Amount: MoneyAmount{Micros: 2000000, Currency: "EUR"},
		Message: "<b>hi</b> & bye", GifterTotal: nil,
	})},
}

// Each line, through BuildMsg, matches its golden frame byte for byte.
func TestEventLineGoldens(t *testing.T) {
	for _, c := range eventLines {
		e := sources.Entry{ID: "abcd1234", Platform: c.fields[5].Value.(Event).Platform, Channel: "iammrcupp"}
		got := BuildMsg(c.fields, e, time.UnixMilli(1765051262000)).JSON
		path := golden.Path("events", c.name+".json")
		if *update {
			if err := os.WriteFile(path, append(got, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want := bytes.TrimSuffix(golden.Read(t, "events", c.name+".json"), []byte("\n"))
		if !bytes.Equal(got, want) {
			t.Errorf("%s:\n got %s\nwant %s", c.name, got, want)
		}
		var ev map[string]any
		if err := json.Unmarshal(got, &struct{ Event *map[string]any }{&ev}); err != nil || ev == nil {
			t.Errorf("%s: no event object: %v", c.name, err)
		}
	}
}

// The JSON is Castwright's: these are the strings its own tests expect
// (castwright-core stream_events.rs, amounts and a hype train).
func TestAmountsMatchCastwright(t *testing.T) {
	cases := []struct {
		a    Amount
		want string
	}{
		{MoneyAmount{Micros: 2000000, Currency: "EUR"}, `{"micros":2000000,"currency":"EUR"}`},
		{BitsAmount{Bits: 100}, `{"bits":100}`},
		{SubsAmount{Count: 5, Tier: "1000"}, `{"count":5,"tier":"1000"}`},
		{SubsAmount{Count: 1}, `{"count":1}`},
		{ViewersAmount{Viewers: 42}, `{"viewers":42}`},
		{HypeTrainAmount{Level: 3, Total: 1200, Goal: u64(1800)}, `{"level":3,"total":1200,"goal":1800}`},
		{HypeTrainAmount{Level: 4, Total: 2000, Ended: true}, `{"level":4,"total":2000,"ended":true}`},
	}
	for _, c := range cases {
		if got, _ := json.Marshal(c.a); string(got) != c.want {
			t.Errorf("%T: %s, want %s", c.a, got, c.want)
		}
	}
	// empty optional fields are left out; display and the required keys aren't
	got, _ := json.Marshal(Event{At: "2026-12-06T20:00:00Z", Platform: "youtube", Kind: KindSuperSticker})
	if string(got) != `{"at":"2026-12-06T20:00:00Z","platform":"youtube","kind":"super_sticker","user":{"display":""}}` {
		t.Errorf("bare event = %s", got)
	}
	got, _ = json.Marshal(Event{PlatformID: "p", At: "x", Platform: "twitch", Kind: KindGift,
		User: EventUser{ID: "1", Login: "l", Display: "D", Anonymous: true}, Amount: SubsAmount{Count: 1},
		Message: "m", GifterTotal: u64(0), Test: true})
	want := `{"platform_id":"p","at":"x","platform":"twitch","kind":"gift","user":{"id":"1","login":"l","display":"D","anonymous":true},"amount":{"count":1},"message":"m","gifter_total":0,"test":true}`
	if string(got) != want {
		t.Errorf("full event =\n %s\nwant %s", got, want)
	}
}

func TestEventValidate(t *testing.T) {
	ok := func() Event {
		return Event{At: "2026-12-06T20:00:00Z", Platform: "twitch", Kind: KindFollow, User: EventUser{Display: "V"}}
	}
	if err := ok().Validate(); err != nil {
		t.Fatalf("a good follow: %v", err)
	}
	good := []func(*Event){
		func(e *Event) { e.At = "2026-12-06t20:00:00.123456789+05:30" },
		func(e *Event) { e.At = EventAt(time.UnixMilli(1765051262123)) },
		func(e *Event) { e.Kind = "poll" }, // Chatwright's own: fine, just not forwarded
		func(e *Event) { e.User.Display = strings.Repeat("é", MaxEventName) },
		func(e *Event) { e.Message = strings.Repeat("ü", MaxEventMessage) },
		func(e *Event) { e.PlatformID = strings.Repeat("x", MaxEventPlatformID) },
		func(e *Event) { e.Kind, e.Amount = KindCheer, BitsAmount{100} },
		func(e *Event) { e.Kind, e.Amount = KindCharity, MoneyAmount{1, "usd"} },
		func(e *Event) { e.Kind, e.Amount = KindMemberGift, SubsAmount{Count: 1} },
		func(e *Event) { e.Kind, e.Amount = KindHypeTrain, ViewersAmount{3} },
		func(e *Event) { e.Kind, e.Amount = KindHypeTrain, HypeTrainAmount{Level: 1} },
		func(e *Event) { e.Kind, e.Amount = KindRaid, ViewersAmount{0} },
	}
	for i, f := range good {
		e := ok()
		f(&e)
		if err := e.Validate(); err != nil {
			t.Errorf("good %d: %v", i, err)
		}
	}
	bad := []struct {
		f    func(*Event)
		want string
	}{
		{func(e *Event) { e.Platform = "external" }, "platform"},
		{func(e *Event) { e.Platform = "" }, "platform"},
		{func(e *Event) { e.Kind = "" }, "kind"},
		{func(e *Event) { e.User.ID = strings.Repeat("1", MaxEventName+1) }, "user.id"},
		{func(e *Event) { e.User.Login = strings.Repeat("l", MaxEventName+1) }, "user.login"},
		{func(e *Event) { e.User.Display = strings.Repeat("é", MaxEventName+1) }, "user.display"},
		{func(e *Event) { e.Message = strings.Repeat("m", MaxEventMessage+1) }, "message"},
		{func(e *Event) { e.PlatformID = strings.Repeat("p", MaxEventPlatformID+1) }, "platform_id"},
		{func(e *Event) { e.Reward = &Reward{ID: strings.Repeat("r", MaxEventPlatformID+1)} }, "reward.id"},
		{func(e *Event) { e.Reward = &Reward{Title: strings.Repeat("t", MaxEventName+1)} }, "reward.title"},
		{func(e *Event) { e.At = "" }, "`at`"},
		{func(e *Event) { e.At = "2026-12-06 20:00:00Z" }, "`at`"},
		{func(e *Event) { e.At = "2026-12-06T20:00:00" }, "`at`"},
		{func(e *Event) { e.At = "2026-12-06T20:0a:00Z" }, "`at`"},
		{func(e *Event) { e.At = "2026-12-06T20:00:00Z" + strings.Repeat("0", 21) }, "`at`"},
		{func(e *Event) { e.Amount = BitsAmount{1} }, "doesn't fit a `follow`"},
		{func(e *Event) { e.Kind, e.Amount = KindCheer, MoneyAmount{1, "USD"} }, "doesn't fit"},
		{func(e *Event) { e.Kind, e.Amount = KindSub, SubsAmount{Count: 0} }, "doesn't fit"},
		{func(e *Event) { e.Kind, e.Amount = KindRedemption, ViewersAmount{1} }, "doesn't fit"},
		{func(e *Event) { e.Kind, e.Amount = KindRaid, HypeTrainAmount{} }, "doesn't fit"},
		{func(e *Event) { e.Kind, e.Amount = KindCheer, &BitsAmount{1} }, "doesn't fit"},
		{func(e *Event) { e.Kind, e.Amount = KindDonation, MoneyAmount{1, "US$"} }, "currency"},
		{func(e *Event) { e.Kind, e.Amount = KindDonation, MoneyAmount{1, "USDT"} }, "currency"},
		{func(e *Event) { e.Kind, e.Amount = KindDonation, MoneyAmount{1, "U{D"} }, "currency"},
	}
	for i, c := range bad {
		e := ok()
		c.f(&e)
		if err := e.Validate(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("bad %d: %v, want it to mention %s", i, err, c.want)
		}
	}
	for _, l := range eventLines {
		if err := l.fields[5].Value.(Event).Validate(); err != nil {
			t.Errorf("golden %s doesn't validate: %v", l.name, err)
		}
	}
}

func TestForwardedAndEventAt(t *testing.T) {
	for _, k := range []string{KindFollow, KindRedemption, KindHypeTrain, KindGift, KindSuperChat, KindDonation} {
		if !(Event{Kind: k}).Forwarded() {
			t.Errorf("%s isn't forwarded", k)
		}
	}
	for _, k := range []string{"poll", "prediction", "ad_break", "shoutout", ""} {
		if (Event{Kind: k}).Forwarded() {
			t.Errorf("%q is forwarded", k)
		}
	}
	loc := time.FixedZone("x", 5*3600)
	for in, want := range map[time.Time]string{
		time.UnixMilli(1765051262123).In(loc): "2025-12-06T20:01:02.123Z",
		time.UnixMilli(1765051262000).In(loc): "2025-12-06T20:01:02Z",
		time.UnixMilli(1765051262100):         "2025-12-06T20:01:02.1Z",
	} {
		if got := EventAt(in); got != want {
			t.Errorf("EventAt = %s, want %s", got, want)
		}
	}
}

// The feed edits history by id, source and author key: an event line is
// removed with its author like any chat line.
func TestEventLineIsEditable(t *testing.T) {
	m := BuildMsg(eventLines[0].fields, sources.Entry{ID: "abcd1234", Platform: "twitch"}, time.Unix(0, 0))
	if m.ID != "tw:es:f1" || m.Source != "abcd1234" || m.AuthorKey == nil || *m.AuthorKey != "viewer" {
		t.Fatalf("msg = %+v", m)
	}
}
