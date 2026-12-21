package youtube

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/castwright/chatwright/internal/app"
)

// itemEvent is what a chat item means as a Castwright stream event: a Super
// Chat or Super Sticker with its amount, a new member or a milestone with
// the level's name, a gift of N memberships, or a membership someone was
// gifted. Shaped like the engine's own YouTube API mapping, so either
// provider fills the hit list the same way. ok is false for anything else.
func itemEvent(item any, now time.Time) (ev app.Event, ok bool) {
	o, _ := item.(*Obj)
	if o == nil {
		return ev, false
	}
	base := func(r, author any) app.Event {
		at := now
		if us, err := strconv.ParseInt(str(get(r, "timestampUsec")), 10, 64); err == nil && us > 0 {
			at = time.UnixMicro(us)
		}
		return app.Event{
			PlatformID: str(get(r, "id")), At: app.EventAt(at), Platform: "youtube",
			User: app.EventUser{ID: str(get(r, "authorExternalChannelId")), Display: simpleOrRuns(get(author, "authorName"))},
		}
	}
	switch {
	case get(o, "liveChatPaidMessageRenderer") != nil:
		r := get(o, "liveChatPaidMessageRenderer")
		ev = base(r, r)
		ev.Kind = app.KindSuperChat
		ev.Message = viewerText(get(r, "message", "runs"))
		money(&ev, simpleOrRuns(get(r, "purchaseAmountText")))
	case get(o, "liveChatPaidStickerRenderer") != nil:
		r := get(o, "liveChatPaidStickerRenderer")
		ev = base(r, r)
		ev.Kind = app.KindSuperSticker
		money(&ev, simpleOrRuns(get(r, "purchaseAmountText")))
	case get(o, "liveChatMembershipItemRenderer") != nil:
		r := get(o, "liveChatMembershipItemRenderer")
		ev = base(r, r)
		// A milestone has a header ("Member for 6 months") and the level's
		// name under it; a new member has only "Welcome to <level>!".
		if runsToText(get(r, "headerPrimaryText", "runs")) != "" {
			ev.Kind = app.KindMemberMilestone
			ev.Amount = app.SubsAmount{Count: 1, Tier: simpleOrRuns(get(r, "headerSubtext"))}
			ev.Message = viewerText(get(r, "message", "runs"))
		} else {
			ev.Kind = app.KindMember
			ev.Amount = app.SubsAmount{Count: 1, Tier: welcomeLevel(headerSubtext(r))}
		}
	case get(o, "liveChatSponsorshipsGiftPurchaseAnnouncementRenderer") != nil:
		r := get(o, "liveChatSponsorshipsGiftPurchaseAnnouncementRenderer")
		hr := get(r, "header", "liveChatSponsorshipsHeaderRenderer")
		if hr == nil {
			return ev, false
		}
		ev = base(r, hr)
		ev.Kind = app.KindMemberGift
		n, tier := giftCount(simpleOrRuns(get(hr, "primaryText")))
		ev.Amount = app.SubsAmount{Count: n, Tier: tier}
	case get(o, "liveChatSponsorshipsGiftRedemptionAnnouncementRenderer") != nil:
		r := get(o, "liveChatSponsorshipsGiftRedemptionAnnouncementRenderer")
		ev = base(r, r)
		ev.Kind = app.KindMember
		ev.Amount = app.SubsAmount{Count: 1}
		ev.Gifted = true
	default:
		return ev, false
	}
	return ev, ev.Validate() == nil
}

// viewerText is a message as plain text: a custom emoji as its shortcut
// (":yt:"), not its ID.
func viewerText(runs any) string {
	var b strings.Builder
	for _, run := range list(runs) {
		if t := get(run, "text"); t != nil {
			b.WriteString(str(t))
		} else if e := get(run, "emoji"); e != nil {
			if b2, _ := get(e, "isCustomEmoji").(bool); b2 {
				b.WriteString(first(get(e, "shortcuts")))
			} else if id := str(get(e, "emojiId")); id != "" {
				b.WriteString(id)
			} else {
				b.WriteString(first(get(e, "shortcuts")))
			}
		}
	}
	return b.String()
}

func headerSubtext(r any) string {
	if s := runsToText(get(r, "headerSubtext", "runs")); s != "" {
		return s
	}
	return simpleOrRuns(get(r, "headerSubtext"))
}

var welcomeRE = regexp.MustCompile(`^Welcome to (.+)!$`)

// welcomeLevel is the level in "Welcome to Repair Crew!", or "".
func welcomeLevel(s string) string {
	if m := welcomeRE.FindStringSubmatch(strings.TrimSpace(s)); m != nil {
		return m[1]
	}
	return ""
}

var giftRE = regexp.MustCompile(`^Gifted (\d+) (?:(.+) )?memberships?$`)

// giftCount reads "Gifted 5 Repair Crew memberships": how many, and the
// level. One when the text doesn't say.
func giftCount(s string) (uint32, string) {
	m := giftRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 1, ""
	}
	n, err := strconv.ParseUint(m[1], 10, 32)
	if err != nil || n == 0 {
		n = 1
	}
	return uint32(n), m[2]
}

// symbols are the currency signs YouTube writes with hl=en (CLDR's English
// names). Any other currency it writes as its ISO code ("PLN 20.00").
var symbols = map[string]string{
	"$": "USD", "US$": "USD", "CA$": "CAD", "A$": "AUD", "NZ$": "NZD", "MX$": "MXN", "HK$": "HKD",
	"NT$": "TWD", "R$": "BRL", "€": "EUR", "£": "GBP", "¥": "JPY", "CN¥": "CNY", "₹": "INR",
	"₩": "KRW", "₪": "ILS", "₱": "PHP", "₫": "VND", "₺": "TRY", "₦": "NGN", "₽": "RUB",
	"₴": "UAH", "₡": "CRC", "฿": "THB", "zł": "PLN", "kr": "SEK", "CHF": "CHF",
}

var moneyRE = regexp.MustCompile(`^([^\d\s.,]*)\s*([\d.,]+)\s*([^\d\s.,]*)$`)

// money sets a paid item's amount from its display text ("$5.00",
// "CA$2.79", "€10,00", "PLN 20.00"), and usd_cents when it's US dollars.
// Text it can't read leaves the amount out: the event still counts on the
// hit list, just not in money totals.
func money(ev *app.Event, text string) {
	m, ok := parseMoney(text)
	if !ok {
		return
	}
	ev.Amount = m
	if m.Currency == "USD" {
		c := m.Micros / 10000
		ev.UsdCents = &c
	}
}

func parseMoney(text string) (app.MoneyAmount, bool) {
	text = strings.TrimSpace(strings.ReplaceAll(text, " ", " "))
	m := moneyRE.FindStringSubmatch(text)
	if m == nil || (m[1] == "") == (m[3] == "") {
		return app.MoneyAmount{}, false
	}
	sign := m[1] + m[3]
	cur, ok := symbols[sign]
	if !ok {
		if len(sign) != 3 || strings.ToUpper(sign) != sign || !isLetters(sign) {
			return app.MoneyAmount{}, false
		}
		cur = sign
	}
	micros, ok := micros(m[2])
	if !ok {
		return app.MoneyAmount{}, false
	}
	return app.MoneyAmount{Micros: micros, Currency: cur}, true
}

func isLetters(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 'A' || s[i] > 'Z' {
			return false
		}
	}
	return true
}

// micros reads a number written either way: "1,234.50" or "1.234,50". The
// last separator followed by one or two digits is the decimal point;
// anything else separates thousands.
func micros(s string) (uint64, bool) {
	whole, frac := s, ""
	if i := strings.LastIndexAny(s, ".,"); i >= 0 && len(s)-i-1 <= 2 && len(s)-i-1 > 0 {
		whole, frac = s[:i], s[i+1:]
	}
	whole = strings.NewReplacer(",", "", ".", "").Replace(whole)
	if whole == "" {
		whole = "0"
	}
	w, err := strconv.ParseUint(whole, 10, 64)
	if err != nil || w > 1<<40 {
		return 0, false
	}
	f := uint64(0)
	if frac != "" {
		n, err := strconv.ParseUint(frac, 10, 64)
		if err != nil {
			return 0, false
		}
		if len(frac) == 1 {
			n *= 10
		}
		f = n * 10000
	}
	return w*1_000_000 + f, true
}
