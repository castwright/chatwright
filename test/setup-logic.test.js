'use strict';
// The sending setup page's wording (public/setup-logic.js).
const test = require('node:test');
const assert = require('node:assert/strict');
const L = require('../public/setup-logic.js');

const EVENTS = ['moderator:read:followers', 'channel:read:redemptions', 'channel:read:hype_train'];
// What /api/setup/state gives the Twitch card (internal/twitchsend SetupState).
const base = {
  scopes: 'user:write:chat', infoScope: 'channel:manage:broadcast',
  eventsScopes: EVENTS.join(' '), missingEventsScopes: EVENTS, eventsWanted: false,
  signedIn: true, hasInfoScope: true,
};

test('chat and stream info, no event permissions: holds two, sign out drops both', () => {
  for (const eventsWanted of [false, true]) {
    const line = L.twitchPermissions({ ...base, eventsWanted });
    assert.match(line, /^Holds two Twitch permissions: user:write:chat .* and channel:manage:broadcast /);
    assert.match(line, /Sign out drops both\.$/);
    for (const s of EVENTS) assert.ok(!line.includes(s), s);
  }
});

test('event permissions granted: lists all five, sign out drops them all', () => {
  const line = L.twitchPermissions({ ...base, missingEventsScopes: [], eventsWanted: true });
  assert.match(line, /^Holds these Twitch permissions: /);
  for (const s of ['user:write:chat', 'channel:manage:broadcast', ...EVENTS]) assert.ok(line.includes(s), s);
  assert.ok(line.includes('see new follows'));
  assert.ok(!line.includes('two'));
  assert.match(line, /Sign out drops them all\.$/);
  // The token still holds them with the toggle off.
  assert.equal(L.twitchPermissions({ ...base, missingEventsScopes: [], eventsWanted: false }), line);
});

test('only what the sign-in holds is listed', () => {
  const line = L.twitchPermissions({ ...base, hasInfoScope: false, missingEventsScopes: EVENTS.slice(1) });
  assert.ok(line.includes('moderator:read:followers'));
  assert.ok(!line.includes('channel:read:redemptions') && !line.includes('channel:manage:broadcast'));
});

test('chat only: one permission', () => {
  assert.equal(L.twitchPermissions({ ...base, hasInfoScope: false }),
    'Asks Twitch for one permission: user:write:chat — send chat messages as you. Nothing else.');
});

test('signed out: says what Sign in will ask for', () => {
  const out = { ...base, signedIn: false, hasInfoScope: false };
  assert.match(L.twitchPermissions(out), /^Asks Twitch for one permission: user:write:chat /);
  const line = L.twitchPermissions({ ...out, eventsWanted: true });
  assert.match(line, /^Asks Twitch for these permissions: user:write:chat /);
  for (const s of EVENTS) assert.ok(line.includes(s), s);
});

test('a permission held for a kind that is off now is still listed', () => {
  const line = L.twitchPermissions({ ...base, missingEventsScopes: [], heldEventsScopes: [...EVENTS, 'channel:read:predictions'] });
  assert.ok(line.includes('channel:read:predictions — see predictions start, lock and end'));
  assert.ok(line.includes('see new follows'));
});

test('signed out with polls on: the sign-in asks for their permission too', () => {
  const line = L.twitchPermissions({ ...base, signedIn: false, hasInfoScope: false, eventsWanted: true, eventsScopes: [...EVENTS, 'channel:read:polls'].join(' ') });
  assert.match(line, /^Asks Twitch for these permissions: /);
  assert.ok(line.includes('channel:read:polls — see polls start and end on your own channel, for Twitch events'));
});

const ACTIONS = ['moderator:manage:banned_users', 'moderator:manage:chat_messages', 'moderator:manage:warnings',
  'moderator:manage:chat_settings', 'moderator:manage:shoutouts', 'moderator:manage:announcements', 'channel:manage:raids'];

test('channel action permissions held are listed, each with what it does', () => {
  const line = L.twitchPermissions({ ...base, hasInfoScope: false, heldActionScopes: ACTIONS });
  assert.match(line, /^Holds these Twitch permissions: user:write:chat /);
  for (const s of ACTIONS) assert.ok(line.includes(`${s} — ${L.ACTION_SCOPES[s]}, for channel actions`), s);
  assert.match(line, /Sign out drops them all\.$/);
  for (const s of ACTIONS) assert.ok(L.ACTION_SCOPES[s], `no words for ${s}`);
});

test('signed out with channel actions on: Sign in asks for their permissions too', () => {
  const line = L.twitchPermissions({ ...base, signedIn: false, hasInfoScope: false, actionsWanted: true, actionScopes: ACTIONS });
  assert.match(line, /^Asks Twitch for these permissions: user:write:chat /);
  for (const s of ACTIONS) assert.ok(line.includes(s), s);
  for (const s of EVENTS) assert.ok(!line.includes(s), `events are off: ${s}`);
});

test('the channel actions switch and its grant prompt', () => {
  const off = L.twitchActions({ ...base, actionScopes: ACTIONS, missingActionScopes: ACTIONS });
  assert.equal(off.on, false);
  assert.equal(off.button, 'Turn on channel actions');
  assert.equal(off.needs, null, 'off: no prompt');
  const on = L.twitchActions({ ...base, actionsWanted: true, actionScopes: ACTIONS, missingActionScopes: ACTIONS });
  assert.equal(on.button, 'Turn off channel actions');
  assert.match(on.needs, /^Channel actions need more permissions: moderator:manage:banned_users .* Sign in again to grant them\.$/);
  const one = L.twitchActions({ ...base, actionsWanted: true, missingActionScopes: ['channel:manage:raids'] });
  assert.equal(one.needs, 'Channel actions need one more permission: channel:manage:raids. Sign in again to grant it.');
  assert.equal(L.twitchActions({ ...base, actionsWanted: true, missingActionScopes: [] }).needs, null);
  assert.equal(L.twitchActions({ ...base, signedIn: false, actionsWanted: true, missingActionScopes: ACTIONS }).needs, null, 'signed out: Sign in asks');
  assert.equal(L.twitchActions({ ...base, pending: {}, actionsWanted: true, missingActionScopes: ACTIONS }).needs, null, 'mid sign-in');
});

test('YouTube channel actions: the switch says the cost, and no new permission', () => {
  const p = { actionsWanted: false, actionCosts: { ban: 200, unban: 200, delete: 20 }, quota: { dailyDefault: 10000 } };
  const off = L.youtubeActions(p);
  assert.equal(off.button, 'Turn on channel actions');
  assert.match(off.text, /No new permission\. A ban or a timeout costs 200 quota units \(about 50 a day with nothing else\), an unban 200, a delete 20\.$/);
  assert.match(L.youtubePermission(p), /and nothing else\.$/);
  const on = L.youtubeActions({ ...p, actionsWanted: true });
  assert.equal(on.button, 'Turn off channel actions');
  assert.match(on.text, /^Channel actions are on: each YouTube message/);
  assert.match(L.youtubePermission({ ...p, actionsWanted: true }), /and moderates from the dock's ⋯ menu\.$/);
});
