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
    const me = platforms && platforms[p] && platforms[p].as;
    if (me && same(me, line.name)) return null;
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
        case 'ban': items.push({ name, label: 'Ban…', reason: 'optional' }); break;
      }
    }
    for (const it of items) it.confirm = confirms(p, it.name);
    return { items, note: '', setup: false };
  }

  // confirmText is the armed item's label: press again to do it.
  function confirmText(platform, item, who) {
    switch (item.name) {
      case 'ban': return `Ban ${who}? Press again`;
      case 'timeout': return `Time out ${who} for ${item.span}? Press again`;
      case 'delete': return 'Delete it? Press again';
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

  // done is what a successful action says.
  function done(item, who) {
    switch (item.name) {
      case 'delete': return 'message deleted';
      case 'timeout': return `${who} timed out for ${item.span}`;
      case 'ban': return `${who} banned`;
      case 'unban': return `${who} unbanned`;
      case 'warn': return `${who} warned`;
      case 'shoutout': return `shouted out ${who}`;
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
      return { cls: 'ok', text: `${L}: ${done(item, who)}`, undo: item.name === 'ban' || item.name === 'timeout' ? 'unban' : '' };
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

  return { LABEL, TIMEOUTS, ON_MESSAGE, confirms, menuFor, confirmText, request, done, resultLine, holdUntil };
});
