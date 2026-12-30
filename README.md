<p align="center">
  <img src="assets/logos/icon.svg" alt="Chatwright" width="128">
</p>

# Chatwright

[![License: MIT](https://img.shields.io/github/license/castwright/chatwright)](LICENSE)
[![Release](https://img.shields.io/github/v/release/castwright/chatwright)](https://github.com/castwright/chatwright/releases)
[![Language: Go](https://img.shields.io/badge/language-Go-00ADD8?logo=go&logoColor=white)](https://go.dev/)

Stream chat that goes both ways — read it on the overlay, answer it from the
dock. Chatwright pulls chat from every platform it supports into one feed: a
transparent overlay for OBS, a control panel, a dock you can reply from, and one
form that sets the stream title, category and tags everywhere at once. Supported
today: Twitch and YouTube. It runs on your own machine and talks only to the
platforms you stream on.

Chatwright runs on its own and with OBS. It's also the chat plugin for
[Castwright](https://github.com/castwright/castwright) — see [With Castwright](#with-castwright).

It's a Go port of [megarohas_multichat](https://github.com/IamMrCupp/megarohas_multichat):
same pages, same `config.json`, same behaviour, as one small executable with
nothing to install. If you run multichat today, Chatwright drops into the same
folder and picks up where it left off — see [Coming from multichat](#coming-from-multichat).

- Paste your stream links — messages from every platform show up in one chat
  in arrival order, in real time.
- The overlay is a plain page on `localhost` that OBS shows as a Browser Source,
  with a transparent background.
- Twitch emotes (including BTTV / FFZ / 7TV), YouTube custom emoji, Super Chat /
  Super Sticker, memberships, subs and raids, role badges.
- Moderation is respected: messages deleted by moderators and bans remove the
  messages from the overlay too.
- Messages appear one at a time with a smooth animation, and the top one is
  never cut off — if it doesn't fit, it scrolls away.
- Themes for the overlay and the dock: a few built in, your own as plain CSS
  files or made in the theme editor, picked in the panel and switched live.
  See [Themes](#themes).
- Reading needs no keys and no sign-in. Replying and stream info are opt-in, one
  platform at a time.
- Twitch follows, channel-point redemptions and hype trains — and polls,
  predictions, shoutouts, charity donations and ad breaks if you want them —
  show as lines in the chat. See [Twitch events](#twitch-events).
- Bots and anyone else you pick stay off the overlay. See
  [Ignored chatters](#ignored-chatters).

## Where this comes from

Chatwright is a port of
[megarohas/megarohas_multichat](https://github.com/megarohas/megarohas_multichat)
by megarohas. The chat reading, the overlay and the panel are their design.
The reply dock, the stream info panel, the viewer bar and the loopback-only
default were added in [the fork](https://github.com/IamMrCupp/megarohas_multichat)
this port starts from, at commit `29a9d2c`. Both are MIT-licensed, and
megarohas's copyright notice is kept in [LICENSE](LICENSE).

## Running

Grab the archive for your machine from
[Releases](https://github.com/castwright/chatwright/releases), unpack it, and run
the executable. `config.json`, the `fonts` and `themes` folders and `error.log`
appear next to it, and that's where your own `overlay.css` goes if you restyle
the overlay.

| System | Archive |
|---|---|
| Linux (x64 / ARM) | `chatwright_<version>_linux_amd64.tar.gz` / `_linux_arm64.tar.gz` |
| Windows (x64 / ARM) | `chatwright_<version>_windows_amd64.zip` / `_windows_arm64.zip` |
| macOS (Intel / Apple silicon) | `chatwright_<version>_darwin_amd64.tar.gz` / `_darwin_arm64.tar.gz` |

- Linux / macOS: `./chatwright`
- Windows: `chatwright.exe`
- No macOS archive on the newest release? It's built separately and can land hours
  after the others. Wait for it, or take the newest release that has one.
- macOS builds after 0.23.3 are signed with a Developer ID and notarized by Apple,
  so they run without a Gatekeeper prompt. 0.23.3 and older aren't: clear the
  quarantine flag once with `xattr -d com.apple.quarantine chatwright`.
- `SHA256SUMS` on each release lists every archive's checksum:
  `sha256sum -c SHA256SUMS --ignore-missing` (on macOS,
  `shasum -a 256 -c SHA256SUMS --ignore-missing`).

Then:

- Control panel: **http://127.0.0.1:3131/**
- OBS overlay: **http://127.0.0.1:3131/overlay**

`chatwright --window` opens the panel in its own app window instead of a browser
tab (it uses the `--app` mode of an installed Edge, Chrome or Chromium).
`chatwright --version` prints the version.

The files it writes live beside the executable. To keep them somewhere else, set
`CHATWRIGHT_DIR` to that folder (the old `DUPLEXCHAT_DIR` and multichat's `MULTICHAT_DIR` work too;
`CHATWRIGHT_DIR` wins if more than one is set).

### Network and port

- **It listens on `127.0.0.1` only by default.** OBS on the same machine needs
  nothing more. To show the overlay to another PC or a phone, set
  `"host": "0.0.0.0"` in `config.json`: addresses like `http://192.168.x.x:3131/…`
  are then printed to the console and shown in the panel, and Windows asks for
  firewall permission on first launch. Only the overlay and the feed open up —
  the panel's controls and the reply dock keep working from this machine alone.
  A second OBS machine — overlay only, or a copy of its own — is walked through
  in [docs/OBS-SETUP.md](docs/OBS-SETUP.md).
- If the port is taken, the server picks the next free one and prints the actual
  address.

## Coming from duplexchat

Chatwright is duplexchat, renamed in 2.0 to sit with Castwright. Nothing else
changed. The files, port and URLs are the same, so an upgrade is a swap:

1. Stop duplexchat.
2. Put the `chatwright` executable where `duplexchat` was, then delete the old
   one. If you start it from a script, a service or an OBS launcher, point that
   at the new name.
3. Run it.

`config.json`, `secrets.json`, your themes and `error.log` all stay where they
are, beside the executable. `DUPLEXCHAT_DIR` still works if you set it. The
overlay and dock URLs in OBS don't change.

As a Castwright plugin, unpack 2.0 over the old `plugins/duplexchat/` folder
and rescan. Castwright treats the old `duplexchat` id as Chatwright: scenes
holding `plugin://duplexchat/overlay` keep working, the chat provider stays put,
the grant carries over, and its data keys are copied across. See
[With Castwright](#with-castwright).

## Coming from multichat

Chatwright reads and writes the same files multichat does, in the same shape:
`config.json` (sources, reply targets, presets, the viewer switch),
`secrets.json` (sign-ins), `fonts/` and `error.log`. If you edited multichat's
`public/overlay.css`, copy it into the app folder as `overlay.css`.

1. Stop multichat.
2. Put the Chatwright executable in multichat's folder — or anywhere, with
   `MULTICHAT_DIR` (or `CHATWRIGHT_DIR`) pointing at that folder.
3. Run it.

Your sources come back, the dock still aims at the same chats, and the Twitch
and YouTube sign-ins carry over. The port is the same, so the overlay and dock
URLs in OBS don't change. Nothing is re-entered.

Running multichat and Chatwright on the same folder at once is safe, just not
useful: the second one to start takes the next free port, reads chat, and won't
send — one copy owns the sign-ins, and it says so.

Going back is the same steps the other way. Chatwright doesn't add anything to
the files that multichat doesn't understand.

## Usage

1. Open the panel and paste your links:
   - Twitch: `twitch.tv/channel` (popout chat and mobile links work too)
   - YouTube: `youtube.com/watch?v=…`, `youtube.com/live/…`, `youtu.be/…`
     or just `youtube.com/@channel/live` — in that case you can add the link
     **before the stream starts**: the tool checks the channel every 15 seconds
     and hooks in automatically when the stream goes live. It keeps checking
     while the stream runs, so when the stream ends and a new one starts, it
     moves to the new chat on its own.
2. In OBS, add a "Browser" source with the overlay address (size ~450×700).
   The dock and the info panel go in as custom browser docks — all three in
   [docs/OBS-SETUP.md](docs/OBS-SETUP.md).
3. Use the **Test messages** button in the panel to tune the look without being
   live.

Links are saved to `config.json` and restored on restart.

## Reply dock

The overlay is for viewers. The dock is for you — one page where you read both
chats and answer from the same box.

- Dock: **http://127.0.0.1:3131/dock** — in OBS, *Docks → Custom Browser Docks*,
  paste that URL.
- The merged feed, no fade, with scrollback. Scroll up to read and it stops
  following; a button takes you back to the newest line.
- Pick **Twitch**, **YouTube** or **Both**, type, Enter. Clicking a chat line aims
  the reply at the platform it came from.
- **The dock shows where each reply will go** — `Twitch → #yourchannel`,
  `YouTube → Your Channel · video …` — above the box. The first source you add for
  a platform becomes its reply target and stays that until you pick another in
  the dock. Adding more sources never moves it; removing it leaves that platform
  with no target rather than hopping to another. A send is refused if the target
  changed since the dock last showed it.
- A character counter follows the tightest limit of the chats you're aiming at
  — Twitch takes 500 characters, YouTube 200. A message too long for one of them
  is refused before anything is sent to either.
- **Clear chat**, top right, wipes both chats from the overlay and the dock —
  the panel's button, without leaving OBS. It takes two presses: the first
  turns it into *Clear both chats?*, a second within four seconds clears. A
  double-click counts as one press.
- Your own messages show up when the platform sends them back through the feed —
  there's no local echo, so the dock never shows something your viewers didn't
  get.
- A platform you haven't signed in to is greyed out, not hidden. Setup lives at
  **http://127.0.0.1:3131/setup**.
- Signing in is once per platform and optional per platform — step by step in
  [docs/SETUP-SENDING.md](docs/SETUP-SENDING.md). **Twitch** needs a client ID
  from your own Twitch application and one click; it asks for a single
  permission, `user:write:chat`. **YouTube** is the heavier one: sending has to
  go through the official API, so it needs your own Google Cloud project.
  Reading never uses the API — the quota is spent on replies only, 20 units each
  out of 10,000 a day.
- **One copy sends.** If a second copy ends up running from the same folder, it
  reads chat but won't send, and says so.

Tokens live in `secrets.json` beside `config.json`, owner-readable only. They're
never logged and never sent to a page.

## Stream info panel

Going live on more than one platform means typing the same title into each one's
web page. This is one form for all of them.

- Panel: **http://127.0.0.1:3131/info** — add it as a second OBS browser dock,
  same way as the reply dock.
- Title, category and tags. Tick the platforms it should go to, **Save**, and
  each one answers for itself: `Twitch: saved`, `YouTube: not saved — …`. One
  side failing doesn't hide the other side working.
- **It shows what each platform has now**, above the form, so a save isn't
  blind. The form starts out filled from that.
- One title and one tag list, checked against every ticked platform before
  anything is saved. Twitch allows 140 characters, 10 tags and no spaces in a
  tag; YouTube allows 100 characters and no `<` or `>`. A title that fits one and
  not the other is saved to neither.
- Categories are separate because they are separate things: Twitch's is searched
  by name, YouTube's is a short menu.
- **Presets** keep a title, categories and tags under a name, in `config.json`.
  Keeping one sends nothing to Twitch or YouTube.
- **Twitch** needs one more permission than chat does, `channel:manage:broadcast`.
  It isn't asked for until you press **Grant** in the panel — one more trip
  through the same device-code sign-in.
- **YouTube** is off until the Google client from sending is set up; it needs no
  new permission. It edits the broadcast that's live on the signed-in channel,
  or the next scheduled one, and says which. A save costs 3 quota units, 52 when
  the tags change. No live or upcoming broadcast means nothing to edit, and it
  says so.
- Same rules as sending: this machine only, this server's own page, the session
  token.

Details, permissions and quota arithmetic:
[docs/SETUP-SENDING.md](docs/SETUP-SENDING.md#stream-info).

**Sending is local-only.** The send and setup endpoints refuse anything that
isn't this machine: the request has to come from a loopback address, name this
server in `Host`, come from this server's own pages (`Origin`), and carry a
token the dock page gets from the server at load. The panel's own controls —
add, remove and reconnect a source, clear, test messages — sit behind the same
gate, because the source list decides where replies go. That holds even when the
server is bound to the whole LAN: the overlay and the feed stay reachable from
another PC, changing anything doesn't. Open the dock or the panel from another
machine and it's read-only.

**What the gate doesn't stop:** another program on this same machine. Anything
running locally — including another user account on a shared computer — can ask
the server for the token the same way the dock does, and then send. Treat it as
single-user software on a machine you trust. Closing that needs a secret only
your account can read, carried in the dock's URL; that's proposed in
[multichat#10](https://github.com/IamMrCupp/megarohas_multichat/issues/10), not
built.

## Overlay parameters

Append them to the overlay URL, joined with `&`, for example
`http://127.0.0.1:3131/overlay?size=20&dir=top&fade=30`:

| Parameter | What it does |
|---|---|
| `size=22` | font size, px |
| `font=Name` | font: a system font by name, or a file from the `fonts` folder |
| `bg=88` | how solid the message background is, 0–100. Default 62; higher is darker |
| `dir=top` | chat grows top-down (default is bottom-up) |
| `platform=0` | hide the platform icons (Twitch/YouTube) on messages |
| `badges=0` | hide role badges (moderator, VIP, sub, member, etc.) |
| `fade=20` | hide a message after N seconds |
| `ts=1` | show timestamps |
| `origcolors=1` | native Twitch nickname colors instead of the pastel palette |
| `limit=40` | cap on messages in the DOM (a safety net, default 60) |
| `viewers=1` | show the viewer bar: each platform's graphic and how many are watching. `viewers=top` / `viewers=bottom` pins it; `1` puts it at the edge messages leave by |
| `viewerstyle=inside` | put the number inside the platform graphic (default: beside it) |
| `viewersoffline=hide` | drop a platform's chip while it isn't live |
| `viewersfmt=full` | never abbreviate — `12,345` instead of `12.3K` |
| `events=follow,redemption` | show only these Twitch event lines; `events=none` hides them all. Chat, subs and raids always show. Default: every kind except ad breaks |
| `raid=0` | hide the raid countdown — the "Raiding name 1:12" banner that shows while a raid started from the dock counts down |
| `theme=minimal` | this overlay always uses that theme, whatever the panel says; `theme=default` for the built-in look. See [Themes](#themes) |

**Twitch event lines** (follows, channel-point redemptions, hype trains
starting and ending, and polls, predictions, shoutouts, charity donations and
ad breaks if you tick them) are system lines with one extra class per kind —
`ev-follow`, `ev-redemption`, `ev-hype_train`, `ev-poll`, `ev-prediction`,
`ev-shoutout`, `ev-charity`, `ev-ad_break` — on the overlay
and the dock, so `overlay.css` can style or hide one kind. The dock takes the
same `events=` filter: `/dock?events=redemption`. Turning them on and what they
show: [docs/TWITCH-EVENTS.md](docs/TWITCH-EVENTS.md).

**Custom fonts**: drop a `.ttf` / `.otf` / `.woff` / `.woff2` into the `fonts`
folder; the family name is the file name without the extension:
`fonts/Rubik.ttf` → `?font=Rubik`.

**The look** lives in `overlay.css` — the variables are at the top of the file
(bubble background, corner radius, padding, animation durations, etc.). The
built-in copy is inside the executable; to restyle, save
`http://127.0.0.1:3131/overlay.css` as `overlay.css` in the app folder (next to
`config.json`), edit it, and press **Refresh** on the browser source in OBS. No
restart. While that file is there it replaces the built-in style; delete it to
go back. A new release can add variables to the built-in copy, so compare
against `/overlay.css` after upgrading if something new looks unstyled. For
most restyles a [theme](#themes) is the lighter touch: it only lists what it
changes.

## Themes

Pick a theme for the overlay and one for the dock in the panel's **Themes**
card. Open overlays and docks switch straight away — no Refresh in OBS, which
matters under Castwright, where you can't edit the overlay's address. The pick
is saved in `config.json`.

Built in:

| Page | Theme | Looks like |
|---|---|---|
| Overlay | `default` | the dark bubbles you know |
| Overlay | `minimal` | no bubble — text with a shadow, for over gameplay |
| Overlay | `high-contrast` | solid black bubbles, bigger white text; readable over busy scenes and on small screens |
| Dock | `default` | the dark dock you know |
| Dock | `light` | for a light desktop or OBS theme |
| Dock | `high-contrast` | black and white, bright accent, bigger text |

There's no light overlay theme on purpose — light bubbles over video look out
of place. Write one if you want it.

**The theme editor** — the panel's **Open the theme editor**, or
`/theme-editor` — makes one without opening a CSS file. Pick the overlay or the
dock, start from the built-in look, a preset or one of yours, and change it
with colour pickers, sliders and a font box. The preview is the real overlay or
dock with sample chat from both platforms — a Super Chat, a sub, a raid,
badges, emotes and the viewer bar — and it changes as you do, so what you see
there is what goes on stream. Put a scene behind it to check it over something
busy or light.

**Save** writes the theme to `themes/overlay/` or `themes/dock/`; **Save and
use** also picks it in the panel. Saving over the theme in use updates every
open overlay and dock straight away. You can't save over a preset — save it
under a name of your own and the preset stays as it was.

What it writes is a plain CSS file, the same as one you'd write by hand: the
variables you changed, in one block between two marker comments at the end of
the file. The editor only ever rewrites that block. Open the file later and add
your own rules above or below it — the editor keeps them as they are.

**By hand:** a theme is a CSS file loaded after the page's own style, so it
only needs what it changes — usually a few variables:

```css
/* themes/overlay/brand.css */
:root {
  --bg: rgba(20, 8, 40, 0.8);
  --radius: 0px;
  --font: "Rubik", sans-serif;
}
```

Put it in `themes/overlay/` or `themes/dock/` in the app folder (both are made
on first run) and it's in the panel's list, no restart. The overlay's variables
are at the top of `/overlay.css`; the dock's are at the top of its page
(`--bg`, `--card`, `--ink`, `--acc`, …). The presets are a good starting point:
save `/themes/overlay/minimal.css`, rename it and edit. A file with a preset's
name replaces that preset. Only lower-case `.css` counts.

**Per source:** `?theme=name` on an overlay or dock address pins that one page
to a theme and ignores the panel — for two overlays in one scene, say.
`?size=`, `?bg=` and `?font=` still win over any theme.

Themes sit on top of your app-folder `overlay.css` if you have one.

## Viewer bar

`?viewers=1` adds a strip to the overlay with one chip per platform — the Twitch
and YouTube graphics and the live viewer count, beside the graphic or
(`viewerstyle=inside`) inside it. In the default layout it sits across the top,
so chat scrolls up and slides away under it.

- **Counts, not names.** A platform that isn't live says `off`; one the tool
  can't read says `–`. It never shows a zero nobody measured.
- **Twitch** needs the same sign-in as the reply dock (`/setup`) — the count
  comes from Twitch's official API, no extra permission. Not signed in → `–`.
- **YouTube** needs nothing: the count comes from the watch page's own
  interface, the same free path the chat reader uses. No API quota.
- **Live from [Castwright](#with-castwright)?** The bar counts the engine's
  YouTube broadcast even if no source in your list is on it — an Unlisted
  stream, say. That needs a Chatwright newer than 2.4.0, and it hasn't been
  tried on a real Unlisted stream yet.
- **Skinnable like the rest.** Every colour, size and gap is a `--viewers-*`
  variable at the top of `overlay.css` — strip background, alignment,
  chip padding, the two brand fills, the dimming for an offline platform. The
  chips are plain elements (`.vbar`, `.vchip`, `.vshape`, `.vnum`) if you want to
  go further.

## Twitch events

Anonymous IRC carries chat, subs, raids and cheers, and nothing else. Twitch
events fills the gap: Chatwright reads Twitch's EventSub for your own channel
and shows what it hears as lines in the chat, on the overlay and in the dock.

- **Shown once it's on:** follows, channel-point redemptions (custom and
  Twitch's built-in ones) and hype trains starting and ending.
- **Tick to add:** polls, predictions, shoutouts received, charity donations and
  ad breaks. Ad breaks show on the dock only — the viewers are watching the ads.
- **Off until you turn it on** in the panel. It needs one more Twitch sign-in for
  the permissions, and says which one a ticked kind is missing.

Each kind gets its own CSS class and an `events=` filter on the overlay and the
dock ([Overlay parameters](#overlay-parameters)). What each line says, and how to
turn it on: [docs/TWITCH-EVENTS.md](docs/TWITCH-EVENTS.md).

## Ignored chatters

Nightbot answering `!discord` for the fortieth time doesn't need to be on
stream. The panel's **Ignored chatters** card keeps chosen accounts' chat off the
overlay, the dock and Castwright — it's dropped before it reaches any of them.

- **Twitch** takes the login name (`nightbot`, `@nightbot` or a `twitch.tv/`
  link). **Add common Twitch bots** fills in Nightbot, StreamElements,
  Streamlabs, Moobot, Fossabot, Sery_Bot and WizeBot.
- **YouTube** takes the channel ID (`UC…`) or a `youtube.com/channel/UC…`
  address. Display names there aren't unique, so anyone could call themselves
  Nightbot — the ID can't be faked.
- **Chat only.** A sub, gift, Super Chat or membership from someone on the list
  still shows.
- **Adding someone clears what they already said**, the same way a ban does.
  Taking them off shows their chat again from then on.

The list lives in `config.json` under `ignore`:

```json
"ignore": {
  "twitch": ["nightbot", "streamelements"],
  "youtube": ["UCxxxxxxxxxxxxxxxxxxxxxx"]
}
```

## With Castwright

[Castwright](https://github.com/castwright/castwright) doesn't read chat itself —
Chatwright does it for it. As a Castwright plugin it feeds the engine's chat
stream (messages, deletes, bans, clears), offers the overlay as a browser source
and the reply dock as a booth dock, and turns the dock's controls into actions a
Stream Deck key can call: reply, clear, reply target. When the engine picks it,
it also supplies stream events and the YouTube viewer count. Everything on the
OBS side keeps working the same.

While Castwright is live on YouTube, the engine already holds YouTube's own chat
stream open, so Chatwright takes YouTube chat from it instead of polling. Lines
arrive as YouTube pushes them, at no extra quota. If that feed stops or goes
quiet, Chatwright goes back to polling without a gap. It needs the
`chat:feed:youtube` permission, so after upgrading, approve Chatwright again in
the booth's plugin manager.

**The engine's broadcast wins.** Castwright goes live on the channel that owns
its stream key, and its feed says which broadcast and channel that is. While
it's live on YouTube, Chatwright shows that broadcast's chat even if no source
in your list reads it — an Unlisted test, or a channel you never added — and
sends YouTube replies there. Your own YouTube sources pause until the engine
goes off air, so a list that still points at last week's channel can't put the
wrong chat on screen.

Replies stay on that broadcast for as long as the engine is live, even if its chat
feed errors or gives up — a feed that's struggling doesn't mean the stream is off
air. They go back to the dock's own pick only once the engine says it's stopped
(off air), or Chatwright loses the engine. Without that, a hiccup in the feed would
send replies to whatever chat the dock had saved, which can be another channel's.

You need the engine first. Each [Castwright release](https://github.com/castwright/castwright/releases)
has a `.deb` for Ubuntu and a macOS tarball; the engine's README covers
[installing them](https://github.com/castwright/castwright#install).

To install it, put the release archive's files (they include a
`castwright-plugin.toml`) in `<config>/castwright/plugins/chatwright/` —
`~/.config` on Linux, `~/Library/Application Support` on macOS, `%APPDATA%` on
Windows — then enable Chatwright in the booth's plugin manager. The engine starts
it, watches it and stops it. Already running Chatwright as a service? Make it a
token in the plugin manager and attach it instead:

```bash
chatwright --castwright --castwright-token-file /path/to/token
```

If the engine goes away, Chatwright carries on as the standalone app and
reconnects. It speaks Castwright plugin API **v1**. The details — events,
actions, managed versus attached — are in [docs/CASTWRIGHT.md](docs/CASTWRIGHT.md).

## Free by default, official where you ask for it

Where there's a free way to do something, that's the default. Where the
platform's official API can do the same job, it's an option you switch on — and
[docs/SETUP-SENDING.md](docs/SETUP-SENDING.md) has the steps.

| What | Default | Official option |
|---|---|---|
| Reading Twitch chat | anonymous IRC — free, no sign-in | not built ([multichat#12](https://github.com/IamMrCupp/megarohas_multichat/issues/12)) |
| Reading YouTube chat | the chat page's own interface — free, no quota | not built ([multichat#12](https://github.com/IamMrCupp/megarohas_multichat/issues/12)) |
| YouTube viewer count | the watch page's own interface — free, no quota | `"youtubeViewers": "api"` in `config.json`, or the switch on `/setup` — 1 quota unit a minute |
| Twitch viewer count | — (no free source built) | Twitch's API with the dock's sign-in — always, no cost |
| Sending to either chat | — (there is no free way to send) | the official APIs — always |

## How it works

- **Twitch** — anonymous chat reading through the official IRC gateway
  (`irc.chat.twitch.tv`, login `justinfan…`). This is the standard way to read
  chat, no tokens needed. BTTV/FFZ/7TV emotes are fetched from their public APIs.
- **YouTube** — the same internal API (InnerTube `get_live_chat`) that the chat
  web page itself uses; that's how chat-downloader, yt-dlp and the like work.
  It's unofficial: if YouTube changes its internals, `internal/youtube` will need
  an update.
- The server serves the panel and the overlay and pushes messages over SSE.
  Everything is local; the only outbound requests go to Twitch, YouTube and the
  emote services. Your own programs can read the same feed, chat and typed stream
  events both: [docs/EVENT-FEED.md](docs/EVENT-FEED.md).

## What's different from multichat

Behaviour is meant to be identical — that's the point of the port. What isn't:

- **The name.** The executable, page titles and console banner say Chatwright.
- **`CHATWRIGHT_DIR`** picks the folder, ahead of the old `DUPLEXCHAT_DIR` and
  multichat's `MULTICHAT_DIR` (both still work).
- **`--version`** prints the version. multichat had no such flag.
- **Emote name collisions** between BTTV, FFZ and 7TV resolve in a fixed order —
  BTTV, then FFZ, then 7TV, so 7TV wins. In multichat whichever service answered
  last won, which could change between restarts.
- **Clear chat on the dock.** multichat only had it on the panel.
- **Twitch events.** IRC doesn't carry follows, redemptions, hype trains, polls
  and the rest, so multichat never showed them. See [Twitch events](#twitch-events).
- **Typed stream events on the feed**, for programs that ask. See
  [The event feed](docs/EVENT-FEED.md).
- **Channel actions.** Delete, time out and ban from the dock on Twitch and
  YouTube, plus warnings, chat modes, shoutouts, announcements and raids on
  Twitch. Off until you turn them on. See
  [Channel actions](docs/SETUP-SENDING.md#channel-actions).
- **Ignored chatters.** multichat showed everyone. See
  [Ignored chatters](#ignored-chatters).
- **Themes** for the overlay and the dock, and an editor to make them. See
  [Themes](#themes).
- **Your `overlay.css` lives in the app folder.** In multichat you edited
  `public/overlay.css` in place. Here the pages are built into the executable,
  so your copy goes next to `config.json` and replaces the built-in one while
  it's there.
- **Castwright plugin mode.** Off unless Castwright starts Chatwright or you pass
  `--castwright`. See [With Castwright](#with-castwright).
- **English throughout**, including the comments in the page sources.
- **No Node.** One executable per platform, nothing to install, no runtime
  folder, no start scripts — `--window` replaces `start-window.*`.

## Building

You need [Go](https://go.dev/) (the version in `go.mod`).

```bash
go build -o chatwright .
```

```bash
GOOS=windows GOARCH=amd64 go build -o chatwright.exe .
```

The pages in `public/` are embedded at build time, so the result is a single
file. Cross-compiling needs nothing extra. The Windows icon comes from
`assets/icon.ico` through the committed `rsrc_windows_*.syso` files; after
changing the icon, run `go generate` and commit the result.

## Tests

```bash
go test ./...
```

```bash
node --test
```

The Go suite needs no network — it starts its own fake Twitch, YouTube and
Google servers on loopback. `node --test` runs the pages' own logic (dock, stream
info, overlay options, viewer bar, event lines) from `test/`, as multichat does; Node is
needed for that and nothing else.

## Limitations

- Only public chats are read. YouTube members-only chat requires authentication
  and isn't supported.
- YouTube chat is polled every 2 s (sooner if YouTube asks), so a message can
  sit up to 2 s plus YouTube's own delay before it shows; Twitch is near zero.
  Under a live Castwright engine it comes pushed instead (see
  [With Castwright](#with-castwright)).
  A failing or throttled poll backs off and comes back to 2 s once it recovers.
- `config.json`: `host`/`port` can be changed (e.g. `"host": "0.0.0.0"` if OBS
  is on another machine). `replyTo` is written by the dock — it remembers which
  source each platform replies to. `infoPresets` is written by the stream info
  panel.

## Support

If this saves you time and you'd like to throw a coffee my way:

- [ko-fi.com/iammrcupp](https://ko-fi.com/iammrcupp)
- [buymeacoffee.com/iammrcupp](https://buymeacoffee.com/iammrcupp)

## License

[MIT](LICENSE)
