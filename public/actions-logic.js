'use strict';
// Channel actions in the dock (#109): what a message's menu offers, what to
// send for each item, and how to say Twitch's or YouTube's answer. Kept out
// of the page so it can be tested in Node (test/actions-logic.test.js) as
// well as loaded by public/dock.html.
(function (root, factory) {
  if (typeof module === 'object' && module.exports) module.exports = factory();
  else root.ActionsLogic = factory();
})(typeof self !== 'undefined' ? self : this, function () {
  const LABEL = { twitch: 'Twitch', youtube: 'YouTube' };

  // Timeouts the menu offers. YouTube's are its own (the plan's OQ-7).
  const TIMEOUTS = {
    twitch: [[60, '1 min'], [600, '10 min'], [3600, '1 hour']],
    youtube: [[10, '10 s'], [300, '5 min'], [3600, '1 hour']],
  };

  // A message's menu, in this order, as far as the platform has each.
  const ON_MESSAGE = ['delete', 'timeout', 'warn', 'shoutout', 'ban'];

  // What has to be confirmed with a second press: a ban, and every YouTube
  // action (each one costs quota). A guard against misclicks, not security.
  function confirms(platform, name) {
    return name === 'ban' || platform === 'youtube';
  }

  function same(a, b) {
    return typeof a === 'string' && typeof b === 'string' && a.toLowerCase() === b.toLowerCase();
  }

  // isMine: is this name the account the dock is signed in as? YouTube's is
  // "Title (@handle)", and a chat line has one or the other.
  function isMine(platforms, p, name) {
    const me = platforms && platforms[p] && platforms[p].as;
    if (!me || !name) return false;
    if (same(me, name)) return true;
    const m = p === 'youtube' && /^(.*) \((@[^()]+)\)$/.exec(me);
    return !!m && (same(m[1], name) || same(m[2], name));
  }

  // menuFor is a message line's menu, or null when the line has none:
  //   line      {platform, kind, name, roles}
  //   acts      GET /api/act/state
  //   platforms /api/dock/session's platforms (for who the dock is signed in as)
  // A menu either has items, or a note saying why not (and whether /setup
  // fixes it).
  function menuFor(line, acts, platforms) {
    const p = line && line.platform;
    const st = acts && acts[p];
    if (!st || !st.enabled || !st.actions || !st.actions.length) return null;
    if (line.kind !== 'chat' && line.kind !== 'super') return null;
    // the channel's owner can't be moderated, and the dock's own messages
    // don't need it
    if ((line.roles || []).includes('owner')) return null;
    if (isMine(platforms, p, line.name)) return null;
    if (!st.signedIn) return { items: [], note: `Not signed in to ${LABEL[p]}.`, setup: true };
    if (st.missing && st.missing.length) {
      return { items: [], note: `${LABEL[p]} needs more permissions for channel actions.`, setup: true };
    }
    const items = [];
    for (const name of ON_MESSAGE) {
      if (!st.actions.includes(name)) continue;
      switch (name) {
        case 'delete': items.push({ name, label: 'Delete message' }); break;
        case 'timeout':
          for (const [seconds, span] of TIMEOUTS[p] || []) items.push({ name, seconds, span, label: `Timeout ${span}` });
          break;
        case 'warn': items.push({ name, label: 'Warn…', reason: 'required' }); break;
        case 'shoutout': items.push({ name, label: 'Shout out' }); break;
        // YouTube takes no reason with a ban
        case 'ban': items.push(p === 'youtube' ? { name, label: 'Ban' } : { name, label: 'Ban…', reason: 'optional' }); break;
      }
    }
    for (const it of items) it.confirm = confirms(p, it.name);
    return { items, note: '', setup: false };
  }

  // costText is what an action takes from the platform's daily quota, or ''
  // for one that has none (Twitch). What's left is an estimate.
  function costText(acts, platform, name) {
    const q = acts && acts[platform] && acts[platform].quota;
    const cost = q && q.costs && q.costs[name];
    if (!cost) return '';
    const left = q.exhausted ? 0 : Math.max(0, q.daily - q.usedToday);
    return `${cost} of about ${left.toLocaleString('en-US')} quota units left today`;
  }

  // confirmText is the armed item's label: press again to do it. cost is
  // costText's answer.
  function confirmText(platform, item, who, cost) {
    const text = ask(item, who);
    return cost ? `${text} (${cost})` : text;
  }
  function ask(item, who) {
    switch (item.name) {
      case 'ban': return `Ban ${who}? Press again`;
      case 'timeout': return `Time out ${who} for ${item.span}? Press again`;
      case 'delete': return 'Delete it? Press again';
      case 'unban': return `Unban ${who}? Press again`;
      default: return `${item.label.replace(/…$/, '')}? Press again`;
    }
  }

  // request is what to POST for an item on a message, or {error} when the
  // dock can't send it yet (a warning without a reason).
  function request(platform, item, messageId, reason) {
    const body = { message: messageId };
    const r = typeof reason === 'string' ? reason.trim() : '';
    if (item.name === 'timeout') body.seconds = item.seconds;
    if (item.reason === 'required' && !r) return { error: 'A warning needs a reason.' };
    if (item.reason && r) body.reason = r;
    return { path: `/api/act/${platform}/${item.name}`, body };
  }

  // busyText is the state line while an action is on its way. YouTube ignores
  // an unban too soon after the ban, so the server may hold one (#234).
  function busyText(platform, item, who) {
    if (platform === 'youtube' && item.name === 'unban') return `${LABEL.youtube}: unbanning ${who} — can take 15 s…`;
    return `${LABEL[platform]}: …`;
  }

  // done is what a successful action says.
  function done(item, who) {
    switch (item.name) {
      case 'delete': return 'message deleted';
      case 'timeout': return `${who} timed out for ${item.span}`;
      case 'ban': return `${who} banned`;
      case 'unban': return `${who} unbanned`;
      case 'warn': return `${who} warned`;
      case 'shoutout': return `shouted out ${who}`;
      case 'raid': return `raiding ${who} — Twitch sends it in about 90 seconds`;
      case 'raid-cancel': return 'raid cancelled';
      case 'announce': return 'announcement posted';
      case 'clear-chat': return 'chat cleared';
      case 'modes': return 'chat settings changed';
      default: return 'done';
    }
  }

  // resultLine says an answer on the dock's state line:
  //   status, j  the HTTP status and JSON body of POST /api/act/…
  // undo: the ban or timeout can be lifted from the line ("unban").
  // refresh: re-read /api/act/state (the switch or the permissions changed).
  function resultLine(platform, item, who, status, j) {
    const L = LABEL[platform];
    if (status !== 200 || !j || !j.result) {
      const code = j && j.code;
      const text = `${L}: not done — ${(j && j.error) || 'HTTP ' + status}`;
      return { cls: 'bad', text, setup: code === 'actions_off', refresh: code === 'actions_off' };
    }
    const r = j.result;
    if (r.ok) {
      // YouTube can't lift a timeout early; it can be left to run out
      const undo = item.name === 'ban' || (item.name === 'timeout' && platform !== 'youtube');
      const note = r.reason ? ` — ${r.reason}` : '';
      return { cls: 'ok', text: `${L}: ${done(item, who)}${note}`, undo: undo && !note ? 'unban' : '' };
    }
    let text = `${L}: ${r.reason || r.code}`;
    if (r.retryAfter) text += ` (try again in ${Math.ceil(r.retryAfter)}s)`;
    switch (r.code) {
      case 'not_signed_in': return { cls: 'bad', text: `${L}: not signed in`, setup: true, refresh: true };
      case 'needs_permission': return { cls: 'bad', text, setup: true, refresh: true };
      case 'already': return { cls: '', text };
      default: return { cls: 'bad', text };
    }
  }

  // holdUntil is when the platform's items work again after a rate limit
  // (ms), or 0.
  function holdUntil(j, now) {
    const r = j && j.result;
    if (!r || r.ok || r.code !== 'rate_limited' || !r.retryAfter) return 0;
    return now + Math.ceil(r.retryAfter) * 1000;
  }

  // ---------- the channel panel (Twitch) ----------
  // Chat modes, clear chat, raid, shoutout by name and announcements: things
  // about a channel, not a message, so they live in one panel in the dock's
  // header rather than on a line.

  const SLOW = [[0, 'Off'], [3, '3 s'], [5, '5 s'], [10, '10 s'], [20, '20 s'], [30, '30 s'], [60, '1 min'], [120, '2 min']];
  const FOLLOWERS = [[-1, 'Off'], [0, 'Any follower'], [10, '10 min'], [30, '30 min'], [60, '1 hour'], [1440, '1 day'],
    [10080, '1 week'], [43200, '1 month'], [129600, '3 months']];
  const COLORS = ['primary', 'blue', 'green', 'orange', 'purple'];
  const LOGIN = /^[A-Za-z0-9_]{1,25}$/;
  const RAID_SECONDS = 90;

  // choices is a select's options, with the current value added when Twitch
  // has one the list doesn't (set from Twitch itself, say).
  function choices(list, current, unit) {
    if (current == null || list.some(([v]) => v === current)) return list.slice();
    return list.concat([[current, `${current} ${unit}`]]).sort((a, b) => a[0] - b[0]);
  }

  // panelFor is what the channel panel offers, or null when there's no
  // panel: Twitch actions off, or nothing built.
  //   sources  the dock session's Twitch choices, [{id, label}]
  //   target   the reply target's source ID, the panel's first pick
  function panelFor(acts, sources, target) {
    const st = acts && acts.twitch;
    if (!st || !st.enabled || !st.actions || !st.actions.length) return null;
    if (!st.signedIn) return { note: 'Not signed in to Twitch.', setup: true };
    if (st.missing && st.missing.length) return { note: 'Twitch needs more permissions for channel actions.', setup: true };
    const has = n => st.actions.includes(n);
    const list = sources || [];
    const source = list.some(c => c.id === target) ? target : (list[0] && list[0].id) || '';
    return {
      note: list.length ? '' : 'Add a Twitch chat in the panel first.',
      sources: list, source,
      modes: has('modes') && !!source, clear: has('clear-chat') && !!source,
      shoutout: has('shoutout') && !!source, announce: has('announce') && !!source,
      raid: has('raid'), raidCancel: has('raid-cancel'),
    };
  }

  // channelRequest is what a panel control sends, or {error} when it can't
  // go yet. The raid needs no source: it always leaves your own channel.
  function channelRequest(name, source, input) {
    const v = input || {};
    const path = `/api/act/twitch/${name}`;
    switch (name) {
      case 'modes': return { path, body: Object.assign({ source }, v.modes) };
      case 'clear-chat': return { path, body: { source } };
      case 'raid-cancel': return { path, body: {} };
      case 'raid':
      case 'shoutout': {
        const to = (v.to || '').trim().replace(/^@/, '');
        if (!LOGIN.test(to)) return { error: to ? `${to} isn't a Twitch name.` : 'Type a Twitch name first.' };
        return { path, body: name === 'raid' ? { to } : { source, to } };
      }
      case 'announce': {
        const text = (v.text || '').trim();
        if (!text) return { error: 'Type the announcement first.' };
        if (Array.from(text).length > 500) return { error: 'Announcements are 500 characters at most.' };
        const body = { source, text };
        if (v.color && v.color !== 'primary') body.color = v.color;
        return { path, body };
      }
    }
    return { error: `No such control: ${name}` };
  }

  // modesChange is the one setting a control changes, as Modes takes it.
  function modesChange(key, value) {
    switch (key) {
      case 'slow': case 'followers': return { [key]: Number(value) };
      case 'subs': case 'emoteOnly': case 'unique': return { [key]: !!value };
    }
    return {};
  }

  // raidLeft is the seconds left on Twitch's raid countdown, or null with
  // no raid. It's an estimate: Twitch says nothing when the raid goes out.
  // The server's endsAt wins; a start time alone means Twitch's 90 s.
  function raidLeft(raid, now) {
    if (!raid) return null;
    let ends = Date.parse(raid.endsAt || '');
    if (Number.isNaN(ends)) ends = Date.parse(raid.startedAt || '') + RAID_SECONDS * 1000;
    if (Number.isNaN(ends)) return null;
    return Math.max(0, Math.ceil((ends - now) / 1000));
  }

  // raidBanner is what the overlay and the dock's bar show for a raid, or
  // null once there's nothing to count down.
  function raidBanner(raid, now) {
    const left = raidLeft(raid, now);
    if (left == null || left <= 0 || !raid.to) return null;
    return { to: raid.to, left, clock: clock(left), text: `Raiding ${raid.to} · ${clock(left)}` };
  }
  function clock(seconds) {
    return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
  }

  return {
    LABEL, TIMEOUTS, ON_MESSAGE, confirms, isMine, menuFor, costText, confirmText, request, busyText, done, resultLine, holdUntil,
    SLOW, FOLLOWERS, COLORS, RAID_SECONDS, choices, panelFor, channelRequest, modesChange, raidLeft, raidBanner, clock,
  };
});
