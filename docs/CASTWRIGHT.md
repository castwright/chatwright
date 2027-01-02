# Chatwright as a Castwright plugin

[Castwright](https://github.com/castwright/castwright) doesn't read chat itself.
It relays a chat stream, and Chatwright is what fills it. The same binary still
runs on its own for OBS — this mode only adds a connection to the engine. The
overlay, dock, panel, `/info`, `config.json` and your sign-ins work the same
either way.

**Supported plugin API majors: 1.** A new major gets added in a minor
release; an old one is dropped only in a later release.

## What it does

- Connects to the engine's `/ws` with its plugin token and says
  `plugin.hello`, with the address Chatwright is really serving on (3131, or
  wherever the port fallback put it).
- Publishes chat to the engine: messages, moderator deletes, bans and
  timeouts, and clears. Only for the platforms the engine picked Chatwright
  for (`chat.twitch` and `chat.youtube`, both by default).
- Takes YouTube chat from the engine while the engine is live on YouTube,
  instead of polling YouTube's chat page (below).
- Publishes stream events and the YouTube viewer count when the engine makes
  Chatwright that provider (below). By default it doesn't: the engine reads
  Twitch EventSub and YouTube's official API itself.
- Offers the overlay as a browser source (`plugin://chatwright/overlay`) and
  the reply dock as a booth dock (`plugin://chatwright/dock`). `/info` isn't
  offered — under Castwright the engine owns the title, category and tags.
  Their addresses are fixed, so `?theme=` doesn't apply: pick the overlay's
  and dock's themes in Chatwright's panel, and both switch live. Themes made in
  the theme editor show up there too.
- Offers the dock's controls as actions, for the booth's chat panel, the
  tablet page and Stream Deck keys (below).
- Answers `GET /healthz`, which the engine checks every 10 s.
- If the engine goes away, Chatwright carries on as the standalone app and
  reconnects — 1 s, doubling to 30 s. Its own pages never wait on the engine.

## YouTube chat from the engine

While Castwright is live on YouTube it holds YouTube's own live chat stream
open, and YouTube pushes each message down it as it's sent. With
`chat:feed:youtube` granted, Chatwright takes YouTube chat from there
(castwright/castwright#529) instead of the chat page. It's the same overlay
and dock either way.

- **Takes over** when the engine says its feed is reading a broadcast.
  Lines the engine heard before then are shown if they're newer than the
  chat page's last line. Lines it already showed are dropped.
- **Follows the engine's broadcast**, not your list. The feed names the
  broadcast and channel the engine is live on — Unlisted included. Its chat
  shows even when no source reads it, YouTube replies go to it, and your own
  YouTube sources pause until the engine goes off air. The overlay's viewer
  bar counts it too, in versions newer than 2.4.0, and leaves out the paused
  ones.
- **Hands back** when the feed stops (off air), pauses (YouTube quota),
  fails, goes quiet past the time the engine said, or the engine goes away.
  While the engine is still live, that means the engine's broadcast only —
  Unlisted included, with a reader of Chatwright's own if no source has it —
  and your other YouTube sources keep waiting. So past the quota cut, chat
  carries on without the API.
  The chat page picks up where it was, and drops what the feed already
  showed. The two don't share message ids, so both hand-overs go by when
  each line was sent.
- **Removals still come off the chat page.** Take a message down on YouTube and
  the engine's feed doesn't always say so; the chat page does. So while the
  engine is live, Chatwright keeps one reader on that page that shows nothing
  and only listens for removed messages and bans. It costs no API quota. It
  also covers a message the feed hasn't sent yet: that one never shows. In
  versions newer than 2.4.2.
- **Not when Chatwright provides `events.youtube`:** the feed carries chat,
  not the typed events that slot publishes, so the chat page keeps the chat.
- **What's different:** the engine's feed has the Data API's text, so a
  channel's custom emoji are images only when Chatwright has seen them on the
  chat page this run, and a member's badge only when it's seen theirs. Super
  Chat colours come from YouTube's tier. Super Stickers show the amount
  without the sticker.
- **How fast** depends on the engine. YouTube closes its stream every ~10 s
  and the engine reopens it as soon as the day's quota allows — about every
  12 s on a fresh day, stretching toward 60 s as the quota runs down. Chat
  sent between opens arrives with the next one.
  `CASTWRIGHT_YOUTUBE_EVENTS_MIN_GAP_S` on the engine sets a floor between
  opens, to spend less quota at the cost of latency.

The log says when it switches: `YouTube chat: taking it from Castwright's
feed` and `… reading the chat page again`.

**Upgrading:** the manifest now asks for `chat:feed:youtube`, so after the
upgrade the engine holds Chatwright in `needs-approval` until you approve the
new permission in the booth's plugin manager. It needs an engine that knows the
scope (castwright/castwright#529); an older one marks the manifest invalid.

## Events and viewer counts

The engine picks one provider per slot (plugin API §10). For `events.twitch`,
`events.youtube` and `viewers.youtube` the default is the engine. Set one to
`chatwright` and Chatwright publishes what its readers already see:

| From | Castwright events |
|---|---|
| Twitch IRC `USERNOTICE` | `sub`, `resub` (with the tier and its rough price), `gift` for a gift of N subs plus a gifted `sub` for each recipient, `raid` with its viewers |
| Twitch IRC `PRIVMSG` with `bits` | `cheer`, with its bits and message |
| Twitch EventSub (if it's on in the panel) | `follow`, `redemption`, `hype_train`, and `charity` if ticked. Polls, predictions, shoutouts and ad breaks stay in Chatwright's own overlay and dock: Castwright has no such kinds |
| YouTube InnerTube | `super_chat`, `super_sticker`, `member`, `member_milestone` (with the level), `member_gift` (how many), a gifted `member` |

- Each event keeps the platform's own id, so a redelivery after a reconnect
  is dropped by the engine.
- Super Chat amounts come from YouTube's display text (`$5.00`, `CA$2.79`,
  `PLN 20.00`): YouTube's chat doesn't give a currency code. Text it can't
  read leaves the amount out. `usd_cents` is set for US dollars and Twitch
  subs and bits only.
- A moderator's delete takes the event with it: a deleted Super Chat hides
  that event, a deleted cheer or resub message drops its text. A ban hides
  that user's events.
- An event marked `test` isn't sent: the engine clears that flag on
  publish and would count it as real.
- With `viewers.youtube` set to `chatwright`, the count goes to the
  `viewers.youtube` data key, `null` while there's nothing to count. It's
  polled while the engine wants it, with or without a page open. Which way
  it's read (free, or the official API) is the panel's switch, as always.

InnerTube is unofficial. It's the fallback for when the API quota is tight,
not the default.

## Actions

Each one runs the same code as the reply dock, with the same checks. They
come down Chatwright's own authenticated socket, so the page gate (Origin, the
dock token) doesn't apply. The JSON Schemas ship in the archive's `schemas/`.

| Action | Params | Does |
|---|---|---|
| `chat.send` | `{platform: twitch\|youtube\|both, text, target?}` | Sends as the signed-in account. Each platform's length limit applies, and a `both` that's too long for either sends nothing. `target` is the reply target keys the caller was showing (`{twitch: "<key>"}`); a platform whose key moved is refused with `target_changed`. Without it, messages go wherever the targets point now. |
| `chat.clear` | `{platform?}` | Clears the overlay, the dock and the engine's chat stream: one platform's, or both. Nothing is deleted on Twitch or YouTube. |
| `chat.target.get` | none | Where each platform's replies go: the target, its key, the sources to pick from, the sign-in. |
| `chat.target.set` | `{platform, source}` | Picks a source from `chat.target.get`'s choices, as the dock does. Saved. |

`chat.send` answers `{sent, results}` when at least one platform took the
message — each platform's outcome is in `results`, as the dock reads it. When
none did, it's an error: 400 for a bad request (too long, empty), 409 for
Chatwright's own state (not signed in, no target, target moved, another copy
owns sending), 429 for a rate limit, 502 when the platform said no or couldn't
be reached.

**Grant every permission Chatwright asks for.** A plugin can't see its grant
until after it says hello, and the engine refuses a hello that offers actions,
sources or docks it wasn't granted — so with `actions:provide`,
`sources:provide` or `docks:provide` left out, Chatwright can't connect.

## Managed: Castwright starts it

Each release archive has a `castwright-plugin.toml` beside the executable. Put
the archive's files in a folder named `chatwright` in Castwright's plugins
folder:

| OS | Folder |
|---|---|
| Linux | `~/.config/castwright/plugins/chatwright/` |
| macOS | `~/Library/Application Support/castwright/plugins/chatwright/` |
| Windows | `%APPDATA%\castwright\plugins\chatwright\` |

Then enable Chatwright in the booth's plugin manager. The engine starts it,
watches it, and stops it on exit. Chatwright's `config.json`, `secrets.json`
and `error.log` live in that folder too — or wherever `CHATWRIGHT_DIR` points,
so a copy you already use keeps its sources and sign-ins.

**Upgrading from duplexchat.** Before 2.0 the plugin was `duplexchat`, in
`plugins/duplexchat/`. Unpack 2.0 over that folder and rescan: Castwright
accepts the old folder name for Chatwright and treats the old id as Chatwright.
Scenes holding `plugin://duplexchat/overlay` still render, a chat provider set
to `duplexchat` stays on Chatwright, the grant carries over, and
`plugin.duplexchat.*` data is copied to `plugin.chatwright.*`. Each of those is
saved under the new name the next time it's written. For a tidy folder, stop
the engine, rename the folder to `plugins/chatwright/`, and start it again.

On `plugin.shutdown` a managed copy exits within the 2 seconds the engine
gives it. If the engine disappears without saying so, a managed copy waits
15 s for it to come back, then exits.

## Attached: it's already running

When Chatwright already runs as a service — the streaming machine's systemd
unit, say — make a token for it in the plugin manager and save it to a file
only you can read. Then start Chatwright with:

```bash
chatwright --castwright --castwright-token-file /path/to/token
```

`--castwright-api` points it at an engine that isn't on
`http://127.0.0.1:4466`. The token file is read on every connect, so a new
token takes effect on the next reconnect. The token is never printed or
logged.

An attached copy treats `plugin.shutdown` as "the engine is going", not
"stop": it keeps serving OBS and connects again when the engine is back. If
the engine turned the plugin off (`disabled`, `revoked`) it tries again only
once a minute.

## Not in this build

Built with `-tags nocastwright`, Chatwright leaves the adapter out
completely. The flags still parse and say the mode is off.
