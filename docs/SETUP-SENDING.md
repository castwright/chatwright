# Setting up sending

Reading chat needs nothing — no keys, no sign-in. Replying from the dock needs you signed in,
once per platform. Each platform is optional and independent: set up Twitch alone and the dock
works for Twitch.

Everything below happens on the machine the server runs on, in an ordinary browser at
**http://127.0.0.1:3131/setup** (use your port if you changed it). The setup page and the
send endpoints refuse requests from anywhere else.

## What "local-only" does and doesn't cover

Sending, signing in, and the panel's controls are refused unless the request comes from a
loopback address, names this server in `Host`, comes from this server's own pages (`Origin`),
and carries the session token. That stops another device on the network, and it stops a web
page in your browser — including one that points its own domain at `127.0.0.1`.

**It does not stop another program on this machine.** The dock gets its token by asking the
server for it, and any local process can ask the same way: a script, or another user account
on a shared computer. That other account can't read `secrets.json` (it's `0600`), but it can
ask this server to send chat as you.

So: run this on a machine where you're the only user, or where you trust the others. That's
a real limit, not a rounding error. A fix that keeps the OBS dock working — a secret only
your account can read, carried in the dock's URL — is written up in
[multichat#10](https://github.com/IamMrCupp/megarohas_multichat/issues/10) and not built yet.

A program running as *you* can read `secrets.json` directly. Nothing this server does can
prevent that; it's the same exposure as any saved login.

### One copy sends

If the port is taken the server starts on the next free one — so it's possible to end up
with two copies running from the same folder. Only the first one sends. The second still
reads chat and serves the overlay, and says on its console, its dock and its setup page that
sending is off and which process owns it. Twitch's refresh tokens are single-use; two copies
taking turns with one would sign each other out.

### If `secrets.json` gets damaged

A file that can't be parsed is moved aside to `secrets.json.broken-<timestamp>` (still
`0600`), the setup page says so, and you sign in again. Nothing is overwritten in place. A
file that can't be *read* — wrong owner, say — is left alone: the setup page reports it and
sending stays off until you fix the permissions.

## Twitch

You create a Twitch application once. It's a **public** client, so there's no secret — just
a client ID, which Twitch itself treats as public.

### 1. Register the application

1. Go to <https://dev.twitch.tv/console> and log in. Twitch requires two-factor
   authentication on the account before it'll let you register an app.
2. **Applications → Register Your Application**.
3. Fill it in:
   - **Name** — anything; it has to be unique across Twitch. `yourname-chatwright` works.
   - **OAuth Redirect URLs** — `http://localhost`. The form wants one; this sign-in flow
     never uses it.
   - **Category** — *Chat Bot*.
   - **Client Type** — **Public**.
4. **Create**, then **Manage** on the new application and copy the **Client ID**.

Twitch's own walkthrough: <https://dev.twitch.tv/docs/authentication/register-app/>.

### 2. Paste it and sign in

1. Open **http://127.0.0.1:3131/setup**.
2. Paste the client ID under **Twitch** and **Save**. It's stored in `config.json` as
   `twitchClientId`.
3. **Sign in**. The page shows a short code and a `twitch.tv/activate` link.
4. Open the link, check the code matches, approve. Sign in there as the account you want to
   chat as — your channel account, normally.
5. The setup page flips to **Signed in as _you_** by itself. Done.

The dock's Twitch button is live from that moment. The dock shows where a reply will go —
`Twitch → #yourchannel (as you)`. That's the first Twitch source you added; if you follow more
than one, pick the reply target in the dock. It never changes by itself.

### What it asks for, and what it stores

- **One scope: `user:write:chat`** — send chat messages as you. That's all the
  [Send Chat Message](https://dev.twitch.tv/docs/api/reference/#send-chat-message) endpoint
  needs with a user token. No moderation, no channel management, no reading.
- Sign-in is Twitch's
  [device code grant flow](https://dev.twitch.tv/docs/authentication/getting-tokens-oauth/#device-code-grant-flow):
  no redirect server, no client secret.
- Tokens go in **`secrets.json`** beside `config.json`, mode `0600`. They're never logged
  and never sent to the dock or the setup page. Don't put the file in a backup you'd share.
- The access token lasts a few hours; the server refreshes it before a send when it's within
  five minutes of expiring. A public client's refresh token is single-use and expires after
  30 days ([Twitch's refresh docs](https://dev.twitch.tv/docs/authentication/refresh-tokens/)) —
  so if you don't send anything for a month, expect to click **Sign in** again. The dock
  tells you; it doesn't fail silently.
- **Sign out** revokes the token at Twitch and deletes the local copy.

### When a send fails

The dock shows Twitch's own reason — banned, timed out, slow mode, followers-only, message too
long (500 characters is Twitch's limit). If Twitch rate-limits the API, the dock says how long
until it'll try again and sends nothing in the meantime.

Reading is separate. It stays on the anonymous connection and keeps working whether or not
any of this is set up, signed in, or broken.

## YouTube

Optional, and more work than Twitch — skip it and the dock still does Twitch.

YouTube has no free way to *send*. Posting to live chat goes through the official YouTube Data
API, and that means your own Google Cloud project with its own daily quota. The split this
tool makes: **reading never touches the API** — it uses the chat page's own interface, same
as before, free. The quota is spent on your replies and nothing else.

### What a reply costs

From [Google's quota table](https://developers.google.com/youtube/v3/determine_quota_cost):

| Call | Units | When |
|---|---|---|
| `liveChatMessages.insert` | 20 | every reply |
| `videos.list` | 1 | once per broadcast, to find its chat ID |
| `channels.list` | 1 | once per sign-in, to learn which channel you are |

A project gets **10,000 units a day** by default — about 500 replies. The quota resets at
**midnight Pacific Time**. When it runs out the dock says so and says how long until the
reset; it doesn't keep trying.

`liveChatMessages.list` — reading chat through the API — costs 5 units a call. Polled every
five seconds, that's the whole day's quota gone in under three hours, before a single reply.
This tool never calls it.

### 1. Create the Google Cloud project and the OAuth client

1. Go to <https://console.cloud.google.com/> and create a project. Any name.
2. **APIs & Services → Library**, find **YouTube Data API v3**, **Enable**.
3. Set up the **OAuth consent screen** (Google Auth Platform → Branding / Audience):
   - User type **External**.
   - App name and your email where it asks.
   - Under **Audience → Test users**, add the Google account that owns your YouTube channel.
4. **Clients → Create client**. Application type: **Desktop app**. Name it anything. **Create**.
5. Copy the **Client ID** and the **Client secret**.

Google's own walkthrough for this flow:
<https://developers.google.com/youtube/v3/guides/auth/installed-apps>.

**The redirect URI** is `http://127.0.0.1:3131` — this server, on loopback, no path. The setup
page shows the exact value for your port. A *Desktop app* client doesn't ask you to register
it. If you'd rather use a *Web application* client, add exactly that URI under **Authorized
redirect URIs**.

The server has to be on the port that redirect URI names when you sign in. If `3131` was
taken and it fell back to another port, the setup page shows the one it's really using.

### 2. Paste it and sign in

1. Open **http://127.0.0.1:3131/setup** in a normal browser — not the OBS dock. Google's
   policy is to refuse sign-in inside embedded browsers, and a dock is one.
2. Under **YouTube**, paste the client ID and the client secret, **Save**.
3. **Sign in with Google**. Pick the account that owns the channel, approve.
4. Google sends the browser back to this server, and the setup page shows
   **Signed in as _your channel_ (@handle) · channel UC…**.

#### One Google account, more than one channel

A Google account can hold several YouTube channels — the personal one plus any brand
channels — and two of them can have the same name. Google asks which one after you pick the
account, and the list doesn't always make them easy to tell apart.

So check what the setup page says after signing in. The name can match on both; the
**@handle** and the **channel ID** can't. A channel nobody set up has a handle YouTube made
for it, usually the name with digits on the end.

If you picked the wrong one, the pages say so. The reader knows which channel the stream
belongs to, and when that isn't the channel you're signed in as, the dock, the stream info
panel and the setup page all show:

> Signed in as _Name (@handle)_ — not the channel this YouTube chat belongs to.

It's a warning, not a block: answering in someone else's chat is a normal thing to do. If
it's your own stream, **Sign out**, **Sign in with Google** again and pick the other entry.
If Google offers only one, switch channels at <https://www.youtube.com/channel_switcher> in
that browser first.

The check costs no quota. The stream's channel comes off the watch page the reader already
fetches; if YouTube changes that page the warning goes quiet, and nothing else breaks. The
handle comes from the same `channels.list` call sign-in already makes. Its `customUrl` field
is documented only as "the channel's custom URL", so it's shown as a handle only when it
looks like one; a sign-in from before this was added shows the channel ID alone until you
sign in again.

Replies go to the broadcast the reader is already following on your YouTube source, and the
dock shows it: `YouTube → Your Channel · video …`, or `not live yet`. That's the first YouTube
source you added; with more than one, pick the reply target in the dock. It never changes by
itself — a second YouTube source that happens to be live doesn't take over.

### What it asks for, and what it stores

- **One scope: `https://www.googleapis.com/auth/youtube.force-ssl`.** The
  [insert call](https://developers.google.com/youtube/v3/live/docs/liveChatMessages/insert)
  accepts that or the plain `youtube` scope, and Google offers nothing chat-only — so the
  consent screen describes more than this tool does. What it actually calls is the three
  rows in the table above.
- The client ID, client secret and tokens all live in **`secrets.json`** beside `config.json`,
  mode `0600`. Never logged, never sent to a page — the setup page shows the
  client ID and the words "secret saved", not the secret.
- Sign-in uses PKCE and a one-time `state` value; the callback is refused unless it comes from
  this machine and matches a sign-in this server started in the last ten minutes.
- Access tokens last about an hour and are refreshed before a send when under five minutes
  remain.
- **Sign out** revokes the token at Google and deletes the local copy. The client stays, so
  signing back in is one click.

### The seven-day catch

While the consent screen's publishing status is **Testing**, Google issues refresh tokens that
**expire after seven days**
([Google's OAuth docs](https://developers.google.com/identity/protocols/oauth2#expiration)).
The dock tells you when that happens — *Google sign-in expired — sign in again* — and it's one
click to fix. To stop it happening, move the app to **In production** on the Audience page.
A refresh token also dies if it goes unused for six months, or if you revoke the app's access
in your Google account.

### When a send fails

The dock shows YouTube's own reason: chat disabled by the owner, chat ended, not allowed to
post (members-only, for instance), message text rejected, posting too fast. Two cases it words
itself:

- **Not live yet** — the reader hasn't found a live broadcast, or the broadcast has no active
  chat. There's nothing to reply in until it's live.
- **Quota used up** — with the time until midnight Pacific.

**Message length.** YouTube live chat takes **200 characters** a message
([YouTube Help](https://support.google.com/youtube/answer/2524549)); Twitch takes 500. The
dock's counter follows whichever applies to what you're aiming at, and the server checks
before sending — so an over-long YouTube reply costs no quota, and a *Both* that fits Twitch
but not YouTube goes to neither rather than to Twitch alone. The 200 is from YouTube's Help
pages; the API reference itself gives no number.

## Channel actions

Moderate from the dock without opening Twitch or YouTube in a browser. On both: delete a
message, time someone out, ban them. On Twitch also: warn, chat modes, shout out, announce,
raid. Each platform has its own switch.

### Turning them on

They're **off by default**, and off means nothing changes: no extra permissions, no menu.

**Twitch:**

1. Open `/setup` → **Twitch** → **Turn on channel actions**.
2. Click **Grant channel action permissions**. That's one more sign-in that adds seven scopes —
   bans, chat messages, warnings, chat settings, shoutouts, announcements and raids — all at
   once, so you don't sign in again per feature.

**YouTube:** open `/setup` → **YouTube** → **Turn on channel actions**. That's it — the
sign-in you send with already covers them. They do cost quota; see
[below](#youtube-every-action-costs-quota).

Turning them off later revokes nothing; **Sign out** does. Actions act as the signed-in
account, so they work in your own channel and in any channel where that account is a
moderator. Anywhere else, the platform says no and the dock tells you.

### Using them

Hover a chat message in the dock (or Tab to it) and click **⋯**:

- **Delete message**, **Timeout 1 min / 10 min / 1 hour**, **Shout out** — one click.
- **Warn…** asks for a reason; Twitch shows it to them.
- **Ban…** takes an optional reason and a second press, so a misclick doesn't ban anyone.

After a timeout or ban, the line under the reply box has **Undo**, which unbans. Removed
messages leave the dock and the overlay the same way any other mod's action removes them —
through the platform's own notice — so there's one path, not two.

On YouTube the menu is shorter — **Delete message**, **Timeout 10 s / 5 min / 1 hour**,
**Ban** — and works a little differently:

- Every item takes a second press, and says what it costs first.
- A ban has no reason field. YouTube doesn't take one.
- A ban or a timeout doesn't remove what they've already said. YouTube leaves it up, so the
  dock and the overlay do too — delete the ones you want gone.
- YouTube doesn't tell someone they're banned. Their messages still show up for them, and for
  nobody else.
- **Undo** is there after a ban, not after a timeout: YouTube won't lift a timeout early, so
  it runs out by itself.
- **Undo** straight after a ban can take 15 seconds. YouTube ignores an unban that comes too
  soon — it says yes and leaves them banned — so Chatwright waits until the ban has settled.
- Unbanning needs the ban's own ID, which only Chatwright's own bans have. Someone banned in
  YouTube Studio or by another mod gets unbanned in Studio.

### YouTube: every action costs quota

From the same daily 10,000 units as replies
([quota table](https://developers.google.com/youtube/v3/determine_quota_cost)):

| Action | Units |
|---|---|
| Ban or timeout | 200 |
| Unban | 200 |
| Delete a message | 20 |

So a ban costs as much as 10 replies, and about 50 bans is a whole day. The second press
shows an estimate of what's left. Run out and replies stop too, until midnight Pacific. For a
raid of bots, YouTube Studio is the better tool — it costs nothing.

There's no menu on the channel owner's messages or on your own.

### The channel panel

**Twitch ▾**, next to **Clear chat** at the top of the dock, opens the controls that are about
a channel rather than a message. With more than one Twitch chat in the panel, pick which one
at the top; it starts on your reply target.

- **Chat modes** — slow mode, followers-only, subs-only, emote-only, unique chat. They're
  read from Twitch when the panel opens, so they show what's actually set, wherever it was
  set. A change goes out as you make it.
- **Shout out** a channel by name, and **Announce** — a highlighted message, in the channel's
  color or one of Twitch's four others.
- **Raid** takes a name and a second press. It always goes from *your* channel — only a
  broadcaster can raid — whichever chat is picked. While Twitch counts it down, the button
  turns into **Raid 1:12**, a bar above the reply box shows the countdown with **Cancel
  raid**, and the overlay shows viewers a **Raiding name 1:12** banner (`?raid=0` on the
  overlay URL hides it). Twitch sends it after about 90
  seconds, or sooner if you click *Raid Now* on Twitch.
- **Clear chat** wipes every message in that Twitch channel, for everyone, and takes a second
  press. Not the same as the dock's own **Clear chat** button, which only clears the overlay
  and the dock.

### When an action fails

The dock shows why: not a moderator there, already banned, the message is gone, YouTube's
quota is used up, or more permissions needed (sign in again on `/setup`). A Twitch rate limit holds actions *and*
replies until Twitch says, same as sending. A shoutout's own limit — one every two minutes,
one per channel an hour — refuses just that shoutout.

The switch is the control that matters here. The menu is a convenience on top of the same
local-only gate as sending: anything that can send from this machine can act once actions
are on.

## Stream info

The panel at **http://127.0.0.1:3131/info** sets the stream's title, category and tags on
both platforms from one form. It uses the sign-ins above; there's nothing new to register.

### Twitch: one more permission

Changing channel information is
[Modify Channel Information](https://dev.twitch.tv/docs/api/reference/#modify-channel-information),
and it wants a scope chat doesn't have: **`channel:manage:broadcast`**. Twitch describes it
as managing "a channel's broadcast configuration, including updating channel configuration
and managing stream markers and stream tags"
([scopes](https://dev.twitch.tv/docs/authentication/scopes/)). This server uses it for the
one call and nothing else.

- It isn't asked for when you sign in from `/setup`. The panel shows **Grant** next to
  Twitch; pressing it starts the same device-code sign-in again, this time asking for both
  scopes. Approve the code and the panel carries on.
- Once granted, later sign-ins from `/setup` keep asking for both, so signing in again
  doesn't quietly take it away. **Sign out** forgets it; the next sign-in is chat-only until
  you press **Grant** again.
- Reading what the channel has now
  ([Get Channel Information](https://dev.twitch.tv/docs/api/reference/#get-channel-information))
  and searching categories
  ([Search Categories](https://dev.twitch.tv/docs/api/reference/#search-categories)) need no
  extra scope.
- It only ever edits the channel you're signed in as. Twitch requires that anyway: the
  broadcaster ID "must match the user ID in the user access token".
- The limits come from the reference: a title is 140 characters at most and can't be empty;
  10 tags at most, 25 characters each, no spaces or special characters. The count, the
  length and the spaces are checked before Twitch is asked. "Special characters" isn't
  defined there, so that one is left to Twitch and its answer is shown as it comes.
- Category is an ID on Twitch's side, which is why the form searches by name. The **×** next
  to the chosen category clears it.

### YouTube: same sign-in, a little quota

No new permission — the `youtube.force-ssl` scope sending already has covers it. What it
costs, from the [quota table](https://developers.google.com/youtube/v3/determine_quota_cost):

| When | Calls | Units |
|---|---|---|
| Opening the panel, or **Reload** | `liveBroadcasts.list` + `videos.list` | 2 |
| The category menu, once per run of the server | `videoCategories.list` | 1 |
| **Save**, tags unchanged | the two reads + `liveBroadcasts.update` | 3 |
| **Save**, tags changed | the two reads + `videos.update` | 52 |

Out of 10,000 a day by default. Add one unit to any row when nothing is live (the second
list call). The panel doesn't poll: it asks when it opens, when you
press **Reload**, and as part of a save.

- **Which broadcast.** Whatever is live on the signed-in channel; if nothing is, the next
  scheduled broadcast. With more than one to choose from, the panel shows a menu. A save
  names the broadcast the panel was showing and is refused if that's no longer the one —
  same idea as the reply target in the dock.
- **No live or upcoming broadcast** means there's nothing to edit. The panel says so and
  Twitch still saves. Create the broadcast in YouTube Studio first.
- **Why two different update calls.** Title and category live on the broadcast
  ([liveBroadcasts.update](https://developers.google.com/youtube/v3/live/docs/liveBroadcasts/update),
  1 unit). Tags don't — a broadcast has none; they belong to its video
  ([videos.update](https://developers.google.com/youtube/v3/docs/videos/update), 50 units).
  So the expensive call is made only when the tags actually changed, and then it carries the
  title and category too.
- **Nothing else is touched.** Both update calls delete any property the request leaves
  out, so each one sends back the description (and the schedule, for a broadcast) exactly as
  it was read a moment earlier.
- The limits: a title is 1 to 100 characters with no `<` or `>`; tags add up to 500
  characters at most, counting the commas between them and two quotation marks for any tag
  with a space in it ([video resource](https://developers.google.com/youtube/v3/docs/videos)).
- YouTube has no "no category", so the menu's first entry is *leave as it is*. The menu is
  the US region's assignable categories.

### Presets

A preset is a named copy of the form — title, the two categories, tags — kept in
`config.json` under `infoPresets`. No tokens, nothing secret, safe to back up. Up to 30.
Keeping or deleting one never contacts Twitch or YouTube.

### Not checked against the real services

The tests run against fake Twitch and fake Google servers built from the references linked
above. Two things there the references don't settle, so the code doesn't assume them:

- Whether a broadcast and its video share an ID. The reference says a broadcast "represents
  exactly one YouTube video" and stops there. The panel looks the video up under the
  broadcast's ID; if nothing answers, the title and category still save and the panel says
  the tags were left alone.
- Whether Twitch's sign-in reports the scopes it granted. If it doesn't, the server records
  the ones it asked for.

## Viewer counts and the official-API switches

The overlay's viewer bar (`?viewers=1`) needs no setup of its own:

- **Twitch** — uses the Twitch sign-in above. Twitch's
  [Get Streams](https://dev.twitch.tv/docs/api/reference/#get-streams) call takes any signed-in
  token and no extra permission, so there's nothing more to approve. Not signed in → the chip
  shows `–`.
- **YouTube** — works with no Google project at all. The count is read from the watch page's
  own interface, like the chat. It's unofficial: if YouTube changes its internals the chip
  shows `–` until `internal/viewers` is updated; nothing else is affected.

### Using the official API for the YouTube count instead

If you'd rather have Google's own number than the page's:

1. Do the YouTube setup above (Google Cloud project, OAuth client, sign in).
2. On **/setup**, under YouTube, click **Use the official API** — or put
   `"youtubeViewers": "api"` in `config.json`.
3. Restart the server so it picks up the slower polling pace.

What it costs: one `videos.list` call a minute while an overlay or dock is open — **1 quota
unit a minute**, about 60 an hour, out of the same 10,000 a day your replies draw on
([quota table](https://developers.google.com/youtube/v3/determine_quota_cost)). A four-hour
stream is about 240 units, twelve replies' worth.

If the API can't answer — signed out, quota used up, or the count hidden on the broadcast
(Google only returns
[`concurrentViewers`](https://developers.google.com/youtube/v3/docs/videos) when it isn't) —
the free source answers instead. Switching back is the same button.

### What isn't switchable yet

Reading chat is free-path only on both platforms. Official reading as an option — Twitch
through its authenticated chat API, YouTube through `liveChatMessages` — is written up in
[multichat#12](https://github.com/IamMrCupp/megarohas_multichat/issues/12). The YouTube half costs
real quota (5 units a poll), which is why it's an option to design carefully and not a
default.
