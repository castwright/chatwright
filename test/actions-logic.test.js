'use strict';
// The dock's channel actions menu (#109), from the same file the page loads.
const test = require('node:test');
const assert = require('node:assert/strict');
const A = require('../public/actions-logic');

const ALL_TWITCH = ['delete', 'timeout', 'ban', 'unban', 'warn', 'shoutout', 'clear-chat', 'modes', 'raid', 'raid-cancel', 'announce'];
const acts = (tw = {}, yt = {}) => ({
  twitch: { enabled: true, signedIn: true, missing: [], actions: ALL_TWITCH, ...tw },
  youtube: { enabled: true, signedIn: true, missing: [], actions: ['delete', 'timeout', 'ban', 'unban'], ...yt },
});
const platforms = { twitch: { as: 'example_user' }, youtube: { as: 'Example Channel' } };
const viewer = (extra = {}) => ({ platform: 'twitch', kind: 'chat', name: 'SomeViewer', roles: [], ...extra });
const names = m => m.items.map(i => i.label);

test('a Twitch message offers delete, three timeouts, warn, shoutout and ban, in that order', () => {
  const m = A.menuFor(viewer(), acts(), platforms);
  assert.deepEqual(names(m), ['Delete message', 'Timeout 1 min', 'Timeout 10 min', 'Timeout 1 hour', 'Warn…', 'Shout out', 'Ban…']);
  assert.equal(m.note, '');
  assert.deepEqual(m.items.filter(i => i.confirm).map(i => i.name), ['ban']);
  assert.deepEqual(m.items.filter(i => i.name === 'timeout').map(i => i.seconds), [60, 600, 3600]);
});

test('YouTube has its own timeouts, and every YouTube item takes a second press', () => {
  const m = A.menuFor(viewer({ platform: 'youtube', kind: 'super' }), acts(), platforms);
  assert.deepEqual(names(m), ['Delete message', 'Timeout 10 s', 'Timeout 5 min', 'Timeout 1 hour', 'Ban…']);
  assert.ok(m.items.every(i => i.confirm));
});

test('only what the build can do is offered', () => {
  const m = A.menuFor(viewer(), acts({ actions: ['delete', 'ban'] }), platforms);
  assert.deepEqual(names(m), ['Delete message', 'Ban…']);
});

test('no menu: actions off, nothing built, not a chat line, the owner, or the dock\'s own message', () => {
  assert.equal(A.menuFor(viewer(), acts({ enabled: false }), platforms), null);
  assert.equal(A.menuFor(viewer(), acts({ actions: [] }), platforms), null);
  assert.equal(A.menuFor(viewer(), null, platforms), null);
  assert.equal(A.menuFor(viewer({ kind: 'system' }), acts(), platforms), null);
  assert.equal(A.menuFor(viewer({ kind: 'member' }), acts(), platforms), null);
  assert.equal(A.menuFor(viewer({ roles: ['sub', 'owner'] }), acts(), platforms), null);
  assert.equal(A.menuFor(viewer({ name: 'Example_User' }), acts(), platforms), null);
  // a moderator is still a viewer to the menu: Twitch decides who outranks whom
  assert.ok(A.menuFor(viewer({ roles: ['mod'] }), acts(), platforms).items.length);
});

test('signed out or missing permissions: a note pointing at /setup, no items', () => {
  assert.deepEqual(A.menuFor(viewer(), acts({ signedIn: false }), platforms), { items: [], note: 'Not signed in to Twitch.', setup: true });
  assert.deepEqual(A.menuFor(viewer(), acts({ missing: ['moderator:manage:warnings'] }), platforms),
    { items: [], note: 'Twitch needs more permissions for channel actions.', setup: true });
});

test('a menu item sends the message ID, and only what the action needs', () => {
  const m = A.menuFor(viewer(), acts(), platforms);
  const item = name => m.items.find(i => i.name === name);
  assert.deepEqual(A.request('twitch', item('delete'), 'tw:abc', ''), { path: '/api/act/twitch/delete', body: { message: 'tw:abc' } });
  assert.deepEqual(A.request('twitch', m.items[2], 'tw:abc', ''), { path: '/api/act/twitch/timeout', body: { message: 'tw:abc', seconds: 600 } });
  assert.deepEqual(A.request('twitch', item('ban'), 'tw:abc', '  '), { path: '/api/act/twitch/ban', body: { message: 'tw:abc' } });
  assert.deepEqual(A.request('twitch', item('ban'), 'tw:abc', ' spam '), { path: '/api/act/twitch/ban', body: { message: 'tw:abc', reason: 'spam' } });
  assert.deepEqual(A.request('twitch', item('warn'), 'tw:abc', 'rule 2'), { path: '/api/act/twitch/warn', body: { message: 'tw:abc', reason: 'rule 2' } });
  assert.deepEqual(A.request('twitch', item('warn'), 'tw:abc', ''), { error: 'A warning needs a reason.' });
  assert.deepEqual(A.request('twitch', { name: 'unban' }, 'tw:abc'), { path: '/api/act/twitch/unban', body: { message: 'tw:abc' } });
});

test('the armed item says what a second press does', () => {
  const m = A.menuFor(viewer({ platform: 'youtube' }), acts(), platforms);
  assert.equal(A.confirmText('youtube', m.items[2], 'SomeViewer'), 'Time out SomeViewer for 5 min? Press again');
  assert.equal(A.confirmText('youtube', m.items[0], 'SomeViewer'), 'Delete it? Press again');
  assert.equal(A.confirmText('twitch', { name: 'ban', label: 'Ban…' }, 'SomeViewer'), 'Ban SomeViewer? Press again');
});

test('answers become the dock\'s state line; bans and timeouts can be undone', () => {
  const ok = { result: { ok: true } };
  assert.deepEqual(A.resultLine('twitch', { name: 'timeout', span: '10 min' }, 'SomeViewer', 200, ok),
    { cls: 'ok', text: 'Twitch: SomeViewer timed out for 10 min', undo: 'unban' });
  assert.deepEqual(A.resultLine('twitch', { name: 'ban' }, 'SomeViewer', 200, ok), { cls: 'ok', text: 'Twitch: SomeViewer banned', undo: 'unban' });
  assert.deepEqual(A.resultLine('twitch', { name: 'delete' }, 'SomeViewer', 200, ok), { cls: 'ok', text: 'Twitch: message deleted', undo: '' });
  assert.deepEqual(A.resultLine('twitch', { name: 'unban' }, 'SomeViewer', 200, ok), { cls: 'ok', text: 'Twitch: SomeViewer unbanned', undo: '' });

  const no = (code, reason, extra) => ({ result: { ok: false, code, reason, ...extra } });
  assert.deepEqual(A.resultLine('twitch', { name: 'ban' }, 'x', 200, no('not_moderator', 'You\'re not a moderator in somechannel.')),
    { cls: 'bad', text: 'Twitch: You\'re not a moderator in somechannel.' });
  assert.deepEqual(A.resultLine('twitch', { name: 'ban' }, 'x', 200, no('already', 'Already banned.')), { cls: '', text: 'Twitch: Already banned.' });
  assert.deepEqual(A.resultLine('twitch', { name: 'ban' }, 'x', 200, no('not_signed_in', 'Not signed in to Twitch.')),
    { cls: 'bad', text: 'Twitch: not signed in', setup: true, refresh: true });
  assert.deepEqual(A.resultLine('twitch', { name: 'warn' }, 'x', 200, no('needs_permission', 'Sign in again on /setup.')),
    { cls: 'bad', text: 'Twitch: Sign in again on /setup.', setup: true, refresh: true });
  assert.equal(A.resultLine('twitch', { name: 'delete' }, 'x', 200, no('rate_limited', 'Twitch rate limit hit — holding off.', { retryAfter: 11.2 })).text,
    'Twitch: Twitch rate limit hit — holding off. (try again in 12s)');

  assert.deepEqual(A.resultLine('twitch', { name: 'ban' }, 'x', 403, { error: 'Channel actions are off for Twitch — turn them on in /setup.', code: 'actions_off' }),
    { cls: 'bad', text: 'Twitch: not done — Channel actions are off for Twitch — turn them on in /setup.', setup: true, refresh: true });
  assert.deepEqual(A.resultLine('twitch', { name: 'delete' }, 'x', 404, { error: 'That message is too old to act on — use the name.', code: 'unknown_message' }),
    { cls: 'bad', text: 'Twitch: not done — That message is too old to act on — use the name.', setup: false, refresh: false });
  assert.equal(A.resultLine('youtube', { name: 'delete' }, 'x', 0, { error: 'no connection to the server' }).text, 'YouTube: not done — no connection to the server');
});

test('a rate limit holds the platform\'s items until Twitch says; a cooldown doesn\'t', () => {
  assert.equal(A.holdUntil({ result: { ok: false, code: 'rate_limited', retryAfter: 4.5 } }, 1000), 6000);
  assert.equal(A.holdUntil({ result: { ok: false, code: 'cooldown', reason: 'Twitch allows one shoutout every 2 minutes.' } }, 1000), 0);
  assert.equal(A.holdUntil({ result: { ok: true } }, 1000), 0);
  assert.equal(A.holdUntil({ error: 'x' }, 1000), 0);
});
