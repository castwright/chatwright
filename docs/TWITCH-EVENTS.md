# Twitch events

Anonymous IRC gives you chat, subs, raids and cheers. It never tells you about follows,
channel-point redemptions, hype trains, polls, predictions, shoutouts, charity donations or ad breaks. Twitch events fills that gap: Chatwright reads them from
[EventSub](https://dev.twitch.tv/docs/eventsub/) over a WebSocket and shows them as lines in
the chat, on the overlay and in the dock.

This isn't in multichat. It's off until you turn it on, and chat works the same with it off.

## What shows

- **Follows.** `Viewer followed!`
- **Custom channel-point rewards.** `Viewer redeemed Hydrate (500)` — the reward's name and
  cost. If the reward asks for text, that text already shows as the viewer's chat message
  (IRC carries it), so the event line doesn't repeat it.
- **Twitch's built-in channel-point rewards.** `Viewer redeemed Highlight My Message (100)`,
  and the same for Send a Message in Sub-Only Mode, Unlock a Random Sub Emote, Choose an
  Emote to Unlock and Modify a Single Emote. A built-in reward Twitch adds later shows under
  its type's words. The viewer's message, on the two that carry one, already shows as chat.

  Both kinds of reward also name the reward in the typed event, for programs reading the
  [event feed](EVENT-FEED.md#stream-events).
- **Hype trains.** One line when a train starts, `Hype Train level 1!`, and one when it ends,
  `Hype Train ended at level 3!`. Golden Kappa and Treasure trains, and trains shared with
  other channels, say so: `Shared Golden Kappa Train level 1!`. Progress in between isn't
  shown; it would be a line for every contribution.
- **Polls** (off unless you tick them). One line when a poll starts, with its choices:
  `Poll: Pizza tonight? — Yes / No`. One when it ends: `Poll ended: Pizza tonight? — Yes
  won with 12 votes`, or `Yes and No tied with 6 votes`, or `no votes`.
- **Predictions** (off unless you tick them). One line when a prediction starts, with its
  outcomes, one when betting locks (`Prediction locked: Win this round?`), and one when it
  ends: `Prediction ended: Win this round? — Yes won`, or `Prediction canceled: …`.
- **Shoutouts received** (off unless you tick them). When another channel gives yours a
  shoutout: `Shoutout from Friendly to 1234 viewers!`. Twitch doesn't send every shoutout:
  one that isn't posted to your activity feed never arrives.
- **Charity donations** (off unless you tick them). A donation to your channel's charity
  campaign: `Viewer donated 5.00 USD to Water.org`, in the currency it was given in.
- **Ad breaks** (off unless you tick them; dock only). One line when an ad break starts:
  `Ad break: 1 min 30 s`, or `Scheduled ad break: 3 min` when Ads Manager started it. It's
  for you, not the viewers (they're watching the ads), so the overlay leaves it out unless
  its URL names it: `?events=ad_break,…`.

Only your own channel: the one you're signed in to Twitch as on `/setup`. That channel also
has to be a source in the panel. The lines go out as that source's lines, so **Clear** and
**Remove** on it work on them as they do on chat.

**Follow floods.** Follow bots can send hundreds of follows a minute. The first five within
10 seconds show one by one. From the sixth on, they go into one line that counts up —
`+1 new follower`, `+2 new followers`, and so on — and replaces itself as it counts. Once
10 seconds pass with no follow, the next one shows on its own line again.

## What doesn't

- **Anything IRC already shows.** Subs, resubs, gift subs, raids, cheers, announcements and
  the rest still come from IRC, as before. EventSub doesn't send a second copy.
- **Hype train progress and top contributors.** Only the start and the end show.
- **Poll and prediction progress.** No line per vote, no running totals, no top predictors.
- **Events while it's reconnecting.** EventSub doesn't replay what it sent while the
  connection was down. Those are lost; chat isn't affected.

## Turning it on

1. Sign in to Twitch on **http://127.0.0.1:3131/setup**, if you haven't
   ([SETUP-SENDING.md](SETUP-SENDING.md#twitch) has the steps).
2. Add your own channel as a source in the panel, if it isn't one.
3. In the panel's **Twitch events** card, press **Turn on**. A row of boxes appears, one
   per kind. Follows, redemptions and hype trains start ticked; tick **Polls**,
   **Predictions**, **Shoutouts received**, **Charity donations** or **Ad breaks** if you
   want those too.
4. Go back to `/setup`. The Twitch section now says the events need more permissions and
   shows **Grant event permissions**. Press it: it's the same device-code sign-in again,
   this time asking for the scopes of the kinds you ticked. Approve the code.

The card should go to **on**. If you sign in with events already turned on, the first
sign-in asks for everything at once and step 4 is skipped. Ticking another kind later means
one more trip to `/setup` for its permission; until then the card's note says
`polls: needs permission on /setup` and the other kinds carry on.

### The permissions

| Scope | What it's for |
|---|---|
| `moderator:read:followers` | see new follows |
| `channel:read:redemptions` | see channel-point redemptions, custom and built-in |
| `channel:read:hype_train` | see hype trains start and end |
| `channel:read:polls` | see polls start and end; asked for only while polls are ticked |
| `channel:read:predictions` | see predictions start, lock and end; asked for only while predictions are ticked |
| `moderator:read:shoutouts` | see shoutouts other channels give you; asked for only while shoutouts are ticked |
| `channel:read:charity` | see donations to your charity campaign; asked for only while charity donations are ticked |
| `channel:read:ads` | see when an ad break starts; asked for only while ad breaks are ticked |

An ordinary sign-in doesn't ask for these. The first three are asked for together. The others
add theirs only while they're ticked, so nobody is asked for a permission they
didn't want. Once any of them is granted, later sign-ins from `/setup` keep asking for every
one that's granted, even for a kind you've unticked since, so signing in again doesn't
quietly take them away. **Sign out** forgets them; while events are on, the next sign-in
from `/setup` asks for them again.

### In `config.json`

The card writes `twitchEvents` to `config.json`. You can set it by hand too:

```json
"twitchEvents": true
```

`true` is the default kinds: `follow`, `redemption` and `hype_train`. A list turns on only
those, and is what the card's boxes write:

```json
"twitchEvents": ["redemption", "poll", "prediction"]
```

The kinds are `follow`, `redemption`, `hype_train`, `poll`, `prediction`, `shoutout`,
`charity` and `ad_break`. Unticking every
box is the same as turning the card off.

Turning the card off removes the key. Turning it on again keeps a list that's already there.
Names it doesn't know are kept, so a newer version's kinds survive a save by an older one.
multichat doesn't know the key and drops it if it saves `config.json`.

## The status line

The card shows one status, apart from the Twitch chat source's. A problem with events never
turns chat red.

| Card says | Means |
|---|---|
| **off** | turned off |
| **connecting…** | opening the connection, or waiting to reconnect; the note says why |
| **on** | connected and subscribed. A note lists any kind that isn't showing, and why |
| **on** · a note, grey dot | turned on, but it can't run yet: not signed in, your own channel isn't a source, or this copy doesn't own sending |
| **error** | it can't go on until something changes: no event permissions, the sign-in expired, or Twitch refused every kind |

The notes say what to do: `sign in to Twitch on /setup`, `add your own channel,
twitch.tv/<you>, as a source`, `Twitch events need permissions; grant them on /setup`,
`Twitch sign-in expired; sign in again on /setup`. When Twitch takes a permission back
(`Twitch permission was removed; sign in again on /setup`), only that kind stops.
Redemptions, hype trains, polls and predictions are each two or three subscriptions under
the hood; if only one of them stops, the note names it (`built-in rewards: …`, `hype train
starts: …`, `prediction locks: …`).

After a drop it reconnects on its own, waiting a little longer each time, up to 30 seconds.

**One copy.** If two copies of Chatwright run from the same folder, only the one that owns
sending reads events. The other one's card says `Twitch events come from the copy of the
server that owns sending.`

## On the overlay and the dock

Event lines are the same system lines the overlay already shows for subs and raids, with
one more class per kind: `ev-follow`, `ev-redemption`, `ev-hype_train`, `ev-poll`,
`ev-prediction`, `ev-shoutout`, `ev-charity`, `ev-ad_break`. A follow-flood line counts as
`ev-follow`. A theme can style or hide one kind in `overlay.css`:

```css
.msg.ev-follow { display: none; }
```

The `events=` parameter does the same from the URL, on the overlay and the dock:

- `http://127.0.0.1:3131/overlay?events=redemption` — only redemptions
- `http://127.0.0.1:3131/overlay?events=none` — no event lines
- `http://127.0.0.1:3131/dock?events=follow` — the dock takes it too

No `events=` shows every kind, except that the overlay leaves ad breaks out unless
`events=` names them. Chat, subs and raids always show; the filter only touches event lines.

Each line also carries an `event` object (`kind`, `at`, `user`, `platform_id`) for anything
that reads the feed. A follow-flood line doesn't have one. Poll, prediction, shoutout and
ad break lines have one, but Castwright doesn't know those kinds, so they aren't sent to it
([CASTWRIGHT.md](CASTWRIGHT.md)). Charity donations are a Castwright kind and go to it with
their amount (`usd_cents` too when it's US dollars).

## Tests

All of it runs against local fakes on `127.0.0.1`; nothing talks to real Twitch.

| What | Where |
|---|---|
| The WebSocket client: handshake, frame lengths, fragments, ping/pong, close, oversized and bad frames, stalls | `internal/ws/ws_test.go`, plus `FuzzReadFrame` |
| Subscribing on welcome, and the follow and redemption lines byte for byte | `internal/twitchevents/client_test.go`: `TestSubscribesAndShows` |
| Built-in channel-point rewards, and the reward in the typed event | `TestBuiltinRewards`, `TestBuiltinName`, `TestRewardLimits` |
| Hype trains: lines, train names, odd payloads, when they're subscribed, one of the pair refused or revoked | `internal/twitchevents/hype_test.go`: `TestHypeTrainSubscribesAndShows`, `TestHypeTrainNames`, `TestHypeTrainOddPayload`, `TestHypeTrainGating`, `TestHypeTrainHalfRefused`, `TestHypeTrainRevocation`, `TestHypeTrainOffDetail` |
| Polls and predictions: lines byte for byte, endings (winner, tie, no votes, stopped early, canceled), archived ends skipped, off unless ticked, one kind's permission missing | `internal/twitchevents/polls_test.go`: `TestPollsAndPredictionsSubscribeAndShow`, `TestPollAndPredictionEndings`, `TestPollsAndPredictionsGating` |
| Shoutouts and charity: lines byte for byte, viewer counts, currencies and decimal places, amounts it can't hold, off unless ticked, one permission missing | `internal/twitchevents/shoutout_test.go`: `TestShoutoutsAndCharitySubscribeAndShow`, `TestShoutoutAndCharityLines`, `TestShoutoutsAndCharityGating` |
| Ad breaks: the line byte for byte, lengths, scheduled ones, off unless ticked, permission missing | `internal/twitchevents/adbreak_test.go`: `TestAdBreakSubscribesAndShows`, `TestAdBreakLines`, `TestAdBreakGating` |
| Each kind subscribes with the scope the sign-in asks for | `internal/twitchevents/scopes_test.go`: `TestScopesMatchTheSignIn` |
| Repeated and stale events dropped | `TestDuplicateAndStaleDropped`, `TestDedupRing` |
| Follow floods | `TestFollowFlood` |
| Missing permissions, Twitch refusing a kind, nothing subscribed | `TestPartialPermissions`, `TestNothingSubscribedGoesIdle` |
| Sign-in expired | `TestSignInExpired` |
| Twitch moving the session; reconnecting; keepalive and backoff | `TestReconnect`, `TestReconnectDialFails`, `TestKeepaliveAndBackoff`, `TestBackoffCaps` |
| Revocations and close codes | `TestRevocation`, `TestCloseCodes` |
| Off, signed out, no source; what restarts a session | `TestWhenItRuns` |
| Rate limits | `TestRateLimited`, `TestRateLimitedTooLong` |
| A panic or a bad event loses one line, not the session | `TestPanicInHandlerIsContained`, `TestInvalidEventShowsWithoutObject` |
| Trouble with events never stops chat | `internal/twitchevents/isolation_test.go`: `TestEventSubTroubleNeverStopsChat`, `TestNoImportOfTheChatReader` |
| The scopes: when they're asked for, kept, reported; a ticked kind asks for its own | `internal/twitchsend/events_test.go`, incl. `TestEventsAnOptInKindAsksForItsOwnScope` |
| The panel has a box per kind; `/setup` explains every scope | `events_test.go`: `TestEventKindsOnThePanelAndSetup`; `test/setup-logic.test.js` |
| `twitchEvents` in `config.json` | `internal/config/config_test.go`: `TestTwitchEventKinds`, `TestTwitchEventsLoadAndSave`; `internal/sources/store_test.go`: `TestTwitchEventsSurviveSaves` |
| The panel card, its per-kind boxes and its route | `internal/app/events_test.go`, `internal/server/events_test.go`, `internal/sources/store_test.go` |
| The `event` object | `internal/app/event_test.go`, goldens in `testdata/events/` |
| The real binary: subscribes and shows a follow; a second copy stays out | `events_test.go`: `TestTwitchEventsFromTheBinary` |
| `ev-<kind>` classes and the `events=` filter | `test/event-lines.test.js` (`node --test`) |
