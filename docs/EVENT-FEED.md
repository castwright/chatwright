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
- **`reward`** is on a `redemption`: which channel-points reward it was, so you can act on one
  and ignore another. `title` is the reward's name; `id` is Twitch's id for it, on custom rewards
  only. Twitch's built-in rewards (Highlight My Message and the like) have no id, so theirs is
  the title alone:

  ```json
  "reward": { "id": "92af127c-7326-4483-a52b-b0da0be61c01", "title": "Hydrate" }
  "reward": { "title": "Highlight My Message" }
  ```

  Match on `id` when you can — a streamer can rename a reward, and the id stays put.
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

## A channel's emotes

`GET /api/emotes` lists the Twitch channels in your sources, with the emotes each one has made:
sub, follower and Bits. It's for programs that want them before chat has used any.

```json
{
  "channels": [
    {
      "login": "examplechannel",
      "id": "1234",
      "emotes": [
        { "name": "exampleHype", "url": "https://static-cdn.jtvnw.net/emoticons/v2/…/default/dark/3.0" }
      ]
    }
  ]
}
```

- **A channel shows up** once Chatwright has joined its chat, a second or so after starting.
- **`emotes` needs a Twitch sign-in** on `/setup`, the one sending uses. It asks for no extra
  permission, and that account doesn't need to be subscribed to anything. Signed out, `emotes` is
  empty and `login` and `id` are still there.
- **BTTV, FFZ and 7TV aren't in it.** They answer to `id`, so ask them yourself.
- **New emotes take up to ten minutes** to appear, because Chatwright remembers Twitch's answer.
