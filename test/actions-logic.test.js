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
  assert.deepEqual(names(m), ['Delete message', 'Timeout 10 s', 'Timeout 5 min', 'Timeout 1 hour', 'Ban']);
  assert.ok(m.items.every(i => !i.reason), 'YouTube takes no reason');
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

test('a YouTube confirm says what it costs and what is left; Twitch has no quota', () => {
  const quota = { costs: { ban: 200, timeout: 200, unban: 200, delete: 20 }, daily: 10000, usedToday: 340, exhausted: false };
  const a = acts({}, { quota });
  assert.equal(A.costText(a, 'youtube', 'ban'), '200 of about 9,660 quota units left today');
  assert.equal(A.confirmText('youtube', { name: 'delete' }, 'x', A.costText(a, 'youtube', 'delete')), 'Delete it? Press again (20 of about 9,660 quota units left today)');
  assert.equal(A.confirmText('youtube', { name: 'unban' }, 'SomeViewer', ''), 'Unban SomeViewer? Press again');
  assert.match(A.costText(acts({}, { quota: { ...quota, exhausted: true } }), 'youtube', 'ban'), /about 0 /);
  assert.match(A.costText(acts({}, { quota: { ...quota, usedToday: 12000 } }), 'youtube', 'ban'), /about 0 /);
  assert.equal(A.costText(a, 'twitch', 'ban'), '');
  assert.equal(A.costText(null, 'youtube', 'ban'), '');
});

test('a YouTube ban can be undone, a YouTube timeout can\'t', () => {
  const ok = { result: { ok: true } };
  assert.equal(A.resultLine('youtube', { name: 'ban' }, 'SomeViewer', 200, ok).undo, 'unban');
  assert.equal(A.resultLine('youtube', { name: 'timeout', span: '5 min' }, 'SomeViewer', 200, ok).undo, '');
  assert.ok(A.confirms('youtube', 'unban') && !A.confirms('twitch', 'unban'));
  // the server holds an unban that comes right after its ban (#234)
  assert.equal(A.busyText('youtube', { name: 'unban' }, 'SomeViewer'), 'YouTube: unbanning SomeViewer — can take 15 s…');
  assert.equal(A.busyText('youtube', { name: 'ban' }, 'SomeViewer'), 'YouTube: …');
  assert.equal(A.busyText('twitch', { name: 'unban' }, 'SomeViewer'), 'Twitch: …');
  assert.deepEqual(A.resultLine('youtube', { name: 'ban' }, 'SomeViewer', 200, { result: { ok: true, reason: 'Couldn\'t save it.' } }),
    { cls: 'ok', text: 'YouTube: SomeViewer banned — Couldn\'t save it.', undo: '' });
});

test('your own YouTube messages have no menu, by title or by handle', () => {
  const me = { youtube: { as: 'Example Channel (@example)' } };
  for (const name of ['Example Channel', '@Example', 'Example Channel (@example)']) assert.ok(A.isMine(me, 'youtube', name), name);
  assert.ok(!A.isMine(me, 'youtube', '@someone') && !A.isMine({}, 'youtube', '@example') && !A.isMine(me, 'youtube', ''));
  assert.equal(A.menuFor(viewer({ platform: 'youtube', name: '@example' }), acts(), me), null);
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

// ---------- the channel panel ----------
const srcs = [{ id: 'aaaa1111', label: '#examplechannel' }, { id: 'bbbb2222', label: '#partner' }];

test('the channel panel: none while Twitch actions are off; a note when it can\'t act', () => {
  assert.equal(A.panelFor(acts({ enabled: false }), srcs, 'aaaa1111'), null);
  assert.equal(A.panelFor(acts({ actions: [] }), srcs, 'aaaa1111'), null);
  assert.equal(A.panelFor(null, srcs, 'aaaa1111'), null);
  assert.deepEqual(A.panelFor(acts({ signedIn: false }), srcs), { note: 'Not signed in to Twitch.', setup: true });
  assert.deepEqual(A.panelFor(acts({ missing: ['channel:manage:raids'] }), srcs), { note: 'Twitch needs more permissions for channel actions.', setup: true });
});

test('the channel panel starts on the reply target, and offers what the build has', () => {
  const p = A.panelFor(acts(), srcs, 'bbbb2222');
  assert.equal(p.source, 'bbbb2222');
  assert.deepEqual([p.modes, p.clear, p.shoutout, p.announce, p.raid, p.raidCancel], [true, true, true, true, true, true]);
  assert.equal(A.panelFor(acts(), srcs, 'gone').source, 'aaaa1111');
  const raidOnly = A.panelFor(acts(), [], null);
  assert.equal(raidOnly.note, 'Add a Twitch chat in the panel first.');
  assert.deepEqual([raidOnly.modes, raidOnly.announce, raidOnly.raid], [false, false, true]);
  assert.deepEqual([A.panelFor(acts({ actions: ['raid'] }), srcs, 'aaaa1111').modes], [false]);
});

test('each panel control sends the source and only what it needs', () => {
  assert.deepEqual(A.channelRequest('modes', 'aaaa1111', { modes: A.modesChange('slow', '30') }), { path: '/api/act/twitch/modes', body: { source: 'aaaa1111', slow: 30 } });
  assert.deepEqual(A.modesChange('followers', '-1'), { followers: -1 });
  assert.deepEqual(A.modesChange('emoteOnly', true), { emoteOnly: true });
  assert.deepEqual(A.channelRequest('clear-chat', 'aaaa1111'), { path: '/api/act/twitch/clear-chat', body: { source: 'aaaa1111' } });
  assert.deepEqual(A.channelRequest('raid', 'aaaa1111', { to: ' @Friend_1 ' }), { path: '/api/act/twitch/raid', body: { to: 'Friend_1' } });
  assert.deepEqual(A.channelRequest('raid-cancel', 'aaaa1111'), { path: '/api/act/twitch/raid-cancel', body: {} });
  assert.deepEqual(A.channelRequest('shoutout', 'aaaa1111', { to: 'friend' }), { path: '/api/act/twitch/shoutout', body: { source: 'aaaa1111', to: 'friend' } });
  assert.deepEqual(A.channelRequest('shoutout', 'aaaa1111', { to: 'two words' }), { error: 'two words isn\'t a Twitch name.' });
  assert.deepEqual(A.channelRequest('raid', 'aaaa1111', { to: '' }), { error: 'Type a Twitch name first.' });
  assert.deepEqual(A.channelRequest('announce', 'aaaa1111', { text: ' Raffle at 9 ', color: 'purple' }), { path: '/api/act/twitch/announce', body: { source: 'aaaa1111', text: 'Raffle at 9', color: 'purple' } });
  assert.deepEqual(A.channelRequest('announce', 'aaaa1111', { text: 'hi', color: 'primary' }).body, { source: 'aaaa1111', text: 'hi' });
  assert.deepEqual(A.channelRequest('announce', 'aaaa1111', { text: '  ' }), { error: 'Type the announcement first.' });
  assert.deepEqual(A.channelRequest('announce', 'aaaa1111', { text: 'x'.repeat(501) }), { error: 'Announcements are 500 characters at most.' });
});

test('a setting Twitch has that the list doesn\'t is still shown', () => {
  assert.deepEqual(A.choices(A.SLOW, 30, 's'), A.SLOW);
  const odd = A.choices(A.SLOW, 45, 's');
  assert.deepEqual(odd.find(([v]) => v === 45), [45, '45 s']);
  assert.deepEqual(odd.map(([v]) => v), [0, 3, 5, 10, 20, 30, 45, 60, 120]);
});

test('the raid countdown runs from Twitch\'s start time and stops at zero', () => {
  const started = Date.parse('2026-12-20T10:00:00Z');
  const raid = { to: 'friend', startedAt: '2026-12-20T10:00:00Z' };
  assert.equal(A.raidLeft(raid, started), 90);
  assert.equal(A.raidLeft(raid, started + 25500), 65);
  assert.equal(A.raidLeft(raid, started + 200000), 0);
  assert.equal(A.raidLeft(null, started), null);
  assert.equal(A.clock(65), '1:05');
  assert.equal(A.resultLine('twitch', { name: 'raid' }, 'friend', 200, { result: { ok: true } }).text, 'Twitch: raiding friend — Twitch sends it in about 90 seconds');
});

test('the raid banner counts to the server\'s endsAt and goes at zero', () => {
  const now = Date.parse('2026-12-20T10:00:20Z');
  const raid = { to: 'friend', startedAt: '2026-12-20T10:00:00Z', endsAt: '2026-12-20T10:01:00Z' };
  assert.deepEqual(A.raidBanner(raid, now), { to: 'friend', left: 40, clock: '0:40', text: 'Raiding friend · 0:40' });
  assert.equal(A.raidLeft({ to: 'friend', startedAt: '2026-12-20T10:00:00Z' }, now), 70);
  assert.equal(A.raidBanner(raid, Date.parse('2026-12-20T10:01:00Z')), null);
  assert.equal(A.raidBanner(null, now), null);
  assert.equal(A.raidBanner({ to: 'friend', endsAt: 'garbage' }, now), null);
});
