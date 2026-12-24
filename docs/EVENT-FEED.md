# The event feed

`GET /events` is how the overlay and the dock hear about chat, and anything else on the
network that can reach Chatwright can read it too. It's
[server-sent events](https://developer.mozilla.org/en-US/docs/Web/API/Server-sent_events):
one JSON object per `data:` line, each with a `type`. No sign-in, read only.

```text
curl -N "http://127.0.0.1:3131/events?events=1"
```

To read it from another machine, [open Chatwright to the network](../README.md#network-and-port)
first.

## Chat

You get a `hello` with the last 100 messages, then frames as things happen:

| `type` | What it says |
|---|---|
| `hello` | `history`, `sources` and `viewers` as they are now, and `raid` if one's counting down |
| `msg` | A chat line |
| `remove` | Take the line with this `id` away |
| `removeAuthor` | Take everything from `key` in `source` away |
| `clear` | Take everything away, or everything from `source` when there is one |
| `status` | The sources and how each is doing |
| `viewers` | Viewer counts |
| `raid`, `theme` | For Chatwright's own pages |

A comment line arrives every 25 seconds to keep the connection open. More types may come
later, so skip any you don't know.

## Stream events

Subs, cheers and raids show up as chat lines, in English, for people. A program should ask
for the typed version instead: add `?events=1`, and each one also arrives as an `event` frame
right after its line.

```json
{
  "type": "event",
  "source": "abcd1234",
  "platform": "twitch",
  "line": "tw:5f1c",
  "event": {
    "platform_id": "5f1c",
    "at": "2026-12-24T20:00:00Z",
    "platform": "twitch",
    "kind": "raid",
    "user": { "id": "1234", "login": "exampleraider", "display": "ExampleRaider" },
    "amount": { "viewers": 42 }
  }
}
```

- **`line`** is the `id` of the chat line that shows it, so you can match the two.
- **`event`** is the shape Castwright uses for its stream events. Empty fields are left out.
- **`kind`** is one of `follow`, `sub`, `resub`, `gift`, `cheer`, `super_chat`,
  `super_sticker`, `member`, `member_milestone`, `member_gift`, `raid`, `redemption`,
  `hype_train`, `charity` or `donation`. Chatwright's own kinds (polls, predictions, shoutouts and
  ad breaks) aren't sent.
- **`amount`** depends on the kind: `viewers` for a raid, `bits` for a cheer, `count` and
  maybe `tier` for subs and memberships, `micros` and `currency` for money.
- **Gift subs come as a set:** one `gift` with the total, then a `sub` for each person who got
  one, marked `gifted: true`. Count one or the other, not both.
- **`test: true`** means it isn't real. Show it if you like, but don't count it.
- **Events aren't replayed.** They're never in `history`, so reconnecting won't set off the
  same raid twice. It also means one that happens while you're disconnected is gone.
- **Skip a `platform_id` you've already seen.** The same event can arrive more than once, from two
  sources on one channel for example.
- **Some lines carry an `event` field too**, follows for one. With `?events=1` you've got the frame, so
  ignore the field.

Follows, redemptions and hype trains need [Twitch events](TWITCH-EVENTS.md) turned on. Subs,
gifts, cheers and raids don't.

## Channel emotes

`GET /api/emotes` lists the Twitch channels in your sources, each with its id and its own Twitch
emotes: sub, follower and Bits. It's for a program that wants to throw the streamer's emotes
around before chat has used any, without talking to Twitch itself. Like the feed, it needs no
sign-in to read.

```text
curl "http://127.0.0.1:3131/api/emotes"
```

```json
{
  "channels": [
    {
      "login": "examplechannel",
      "id": "1234",
      "emotes": [
        {
          "name": "examplHype",
          "image": "https://static-cdn.jtvnw.net/emoticons/v2/emotesv2_0a1b2c3d4e5f/static/light/2.0",
          "type": "subscriptions",
          "tier": "1000"
        },
        { "name": "examplWave", "image": "https://static-cdn.jtvnw.net/…/2.0", "type": "follower" }
      ]
    }
  ]
}
```

- **`id`** is the channel's Twitch id. Chatwright knows it as soon as it has joined the channel's
  chat, signed in or not, and BTTV, FFZ and 7TV need nothing else to give you their emotes for
  the channel. Signed in, Chatwright can also ask Twitch for a channel whose chat hasn't joined
  yet. Until one of those has happened, there's no `id`.
- **`emotes`** needs the Twitch sign-in on `/setup` — the ordinary one, no extra permission, and
  nobody has to be subscribed to anything. Without it, `emotes` is `null`. A channel with no
  emotes of its own has `[]`.
- **`type`** is Twitch's own word: `subscriptions`, `follower` or `bitstier`. Sub emotes carry
  their **`tier`** too (`1000`, `2000`, `3000`).
- **`image`** is the 2x static picture.
- **`note`**, when it's there, says why something is missing: not signed in, Twitch couldn't be
  reached, or Twitch's rate limit.
- **Poll it as often as you like.** A channel's emotes are kept for 10 minutes and a failure
  holds Twitch off for a minute, so polling never reaches Twitch more than that.
