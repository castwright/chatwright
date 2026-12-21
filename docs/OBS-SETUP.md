# Setting up OBS

OBS and Chatwright on the same machine is the simple case: two URLs and you're
done. A second OBS machine — a DJ rig next to the repair bench, say — takes a
choice first, because the dock only answers the machine it runs on.

- [OBS on the same machine](#obs-on-the-same-machine)
- [A second OBS machine](#a-second-obs-machine)
  - [Its own copy](#its-own-copy) — the DJ machine reads, replies and sets stream info by itself
  - [Overlay only, over the network](#overlay-only-over-the-network) — the DJ machine shows chat from a copy running elsewhere
- [Checking it works](#checking-it-works)

## OBS on the same machine

Start Chatwright, then in OBS:

| What | Where in OBS | URL |
|---|---|---|
| Chat overlay | *Sources → + → Browser*, about 450×700 | **http://127.0.0.1:3131/overlay** |
| Reply dock | *Docks → Custom Browser Docks* | **http://127.0.0.1:3131/dock** |
| Stream info | *Docks → Custom Browser Docks*, a second entry | **http://127.0.0.1:3131/info** |

The overlay takes its look from the URL — size, fade, direction, font, the viewer
bar. The parameters are in the README under
[Overlay parameters](../README.md#overlay-parameters). If the console says it
started on another port, use that port in all three.

Sign-ins for the dock and the info panel happen in an ordinary browser at
**http://127.0.0.1:3131/setup**, not inside OBS — Google's sign-in won't run in a
dock. Steps are in [SETUP-SENDING.md](SETUP-SENDING.md).

## A second OBS machine

**The dock, the info panel and the setup page only work from the machine
Chatwright runs on.** Requests from another address are refused — that's what
keeps someone else on the network from sending chat as you. So the question for
the second machine is whether it needs to reply.

| The DJ machine needs to… | Do this |
|---|---|
| Show chat, reply, set the title | [Its own copy](#its-own-copy) |
| Show chat, while replies happen at the bench | [Overlay only](#overlay-only-over-the-network) |

### Its own copy

Chatwright is one executable with no installer, so the DJ machine runs its own,
independent of the bench's. This is the setup to use when that machine streams by
itself.

1. **Download the archive for that machine** from
   [Releases](https://github.com/castwright/chatwright/releases) — it can be a
   different OS from the bench. Unpack it somewhere it can write: `config.json`,
   `fonts/` and `error.log` land next to the executable (or in `CHATWRIGHT_DIR`).
2. **Sources:** add the DJ streams' links in the panel. To start from the
   bench's sources and presets instead, copy its `config.json` across before the
   first run. Nothing in it is tied to one machine — though a `"host"` set for
   the [network setup](#overlay-only-over-the-network) comes along too.
3. **Fonts:** copy any custom fonts the overlay uses into the new `fonts/`
   folder. A `?font=` the folder doesn't have falls back to a system font of
   that name, or the default.
4. **Sign in again** at **http://127.0.0.1:3131/setup** on the DJ machine. The
   same Twitch application and the same Google OAuth client work here — nothing
   new to register; paste the same client ID (and, for YouTube, secret) and sign
   in.
5. **Add the overlay and the docks** to that machine's OBS with the
   [same three URLs](#obs-on-the-same-machine).

**Don't copy `secrets.json` across.** Twitch's refresh tokens are single-use:
two machines refreshing the same one sign each other out, and whichever loses
finds out mid-stream. Separate sign-ins give each machine its own tokens, and
both can be live at once.

Both copies spend from the same YouTube quota when they share a Google OAuth
client — 20 units a reply out of 10,000 a day, so it's a long way off. If the
consent screen is still in **Testing**, the seven-day expiry applies to each
machine's sign-in separately ([the seven-day catch](SETUP-SENDING.md#the-seven-day-catch)).

### Overlay only, over the network

The bench machine runs Chatwright as usual, and the DJ machine's OBS pulls the
overlay from it. Nothing to install on the DJ machine.

1. **On the bench machine**, stop Chatwright, set `"host": "0.0.0.0"` in its
   `config.json`, and start it again. The console prints the addresses it can
   now be reached on, like `http://192.168.1.20:3131/overlay`; the panel shows
   them too.
2. **Let it through the firewall.** Windows asks on the first launch after the
   change — allow private networks. macOS asks if its firewall is on. On Linux,
   open the port yourself (`sudo ufw allow 3131/tcp`, or your distro's
   equivalent).
3. **In the DJ machine's OBS**, add a Browser source with that address, the same
   way as on the bench: `http://192.168.1.20:3131/overlay`, plus whatever
   parameters you use.

What comes with it and what doesn't:

- **The overlay, the feed and the fonts open up.** Fonts come from the bench's
  `fonts/` folder, so `?font=` works the same on both machines.
- **The dock, the panel's controls, the info panel and setup don't.** Adding
  `http://192.168.1.20:3131/dock` as a dock on the DJ machine gets a page that
  can't do anything. Reply from the bench, or give the DJ machine
  [its own copy](#its-own-copy).
- **The address has to stay put.** If the bench machine's IP changes, the
  overlay goes blank. A DHCP reservation for it on the router fixes that for
  good.
- **The overlay reconnects on its own** if Chatwright restarts on the bench —
  no need to refresh the source.
- **Anyone on the network can read the overlay.** It's the same chat your
  viewers see, so that's usually fine. On a network you don't trust (a venue's
  Wi-Fi), set `"host"` to the bench's address on a network you do trust, or
  use [its own copy](#its-own-copy) instead.

## Checking it works

Open the panel on the machine running Chatwright and press **Test messages**.
They show up in every overlay pointed at it — the local one and, for the network
setup, the DJ machine's — without going live.

For the dock: with a stream live, send a line from the dock and watch for it to
come back through the feed. The dock has no local echo, so a line that shows up
there reached the chat.
