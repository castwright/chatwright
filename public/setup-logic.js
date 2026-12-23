'use strict';
// The sending setup page's wording, kept out of the page so it can be tested
// in Node (test/setup-logic.test.js) as well as loaded by public/setup.html.
(function (root, factory) {
  if (typeof module === 'object' && module.exports) module.exports = factory();
  else root.SetupLogic = factory();
})(typeof self !== 'undefined' ? self : this, function () {
  // What each Twitch events permission lets Chatwright see.
  const EVENT_SCOPES = {
    'moderator:read:followers': 'see new follows',
    'channel:read:redemptions': 'see channel-point redemptions',
    'channel:read:hype_train': 'see hype trains start and end',
    'channel:read:polls': 'see polls start and end',
    'channel:read:predictions': 'see predictions start, lock and end',
    'moderator:read:shoutouts': 'see shoutouts other channels give you',
    'channel:read:charity': 'see donations to your charity campaign',
    'channel:read:ads': 'see when an ad break starts',
  };

  function eventLine(s, how) { return `${s} — ${EVENT_SCOPES[s] || 'Twitch events'} on your own channel, ${how}`; }

  // What each channel actions permission lets Chatwright do (#109).
  const ACTION_SCOPES = {
    'moderator:manage:banned_users': 'ban, time out and unban chatters',
    'moderator:manage:chat_messages': 'delete messages and clear chat',
    'moderator:manage:warnings': 'warn chatters',
    'moderator:manage:chat_settings': 'change chat modes (slow, followers-only, subs-only, emote-only, unique)',
    'moderator:manage:shoutouts': 'give shoutouts',
    'moderator:manage:announcements': 'post announcements',
    'channel:manage:raids': 'start and cancel raids from your channel',
  };

  function actionLine(s) { return `${s} — ${ACTION_SCOPES[s] || 'channel actions'}, for channel actions from the dock`; }

  // The Twitch permissions line. It has to say what the sign-in holds, not
  // what a first sign-in asks for; signed out, what the next sign-in asks for.
  function twitchPermissions(p) {
    const missing = p.missingEventsScopes || [];
    const events = (p.eventsScopes || '').split(' ').filter(Boolean);
    const chat = `${p.scopes} — send chat messages as you`;
    if (p.signedIn) {
      // Every events permission the token holds, wanted now or not; an
      // older server only says what's missing from the wanted ones.
      const held = p.heldEventsScopes || events.filter(s => !missing.includes(s));
      const heldActions = p.heldActionScopes || [];
      if (held.length || heldActions.length) {
        const lines = [chat];
        if (p.hasInfoScope) lines.push(`${p.infoScope} — change the stream's title, category and tags, granted from the stream info panel`);
        for (const s of held) lines.push(eventLine(s, 'granted for Twitch events'));
        for (const s of heldActions) lines.push(actionLine(s));
        return `Holds these Twitch permissions: ${lines.join('; ')}. Nothing else. Sign out drops them all.`;
      }
      if (p.hasInfoScope) {
        return `Holds two Twitch permissions: ${chat} — and ${p.infoScope} — change the stream's title, category and tags, granted from the stream info panel. Nothing else. Sign out drops both.`;
      }
    } else if ((p.eventsWanted && events.length) || (p.actionsWanted && (p.actionScopes || []).length)) {
      // With Twitch events or channel actions on, Sign in asks for their permissions too.
      const lines = [chat];
      if (p.eventsWanted) lines.push(...events.map(s => eventLine(s, 'for Twitch events')));
      if (p.actionsWanted) lines.push(...p.actionScopes.map(actionLine));
      return `Asks Twitch for these permissions: ${lines.join('; ')}. Nothing else.`;
    }
    return `Asks Twitch for one permission: ${chat}. Nothing else.`;
  }

  // The channel actions block on the Twitch card: what the switch says, and
  // whether the sign-in still lacks permissions (and which).
  function twitchActions(p) {
    const missing = p.missingActionScopes || [];
    const on = !!p.actionsWanted;
    const out = {
      on,
      text: on
        ? 'Channel actions are on: each Twitch message in the dock has a ⋯ menu (delete, time out, warn, shout out, ban), and the dock\'s Twitch ▾ panel does chat modes, clear chat, shoutouts, announcements and raids.'
        : 'Channel actions are off. Turn them on to moderate, raid, shout out and announce from the dock. They need seven more Twitch permissions.',
      button: on ? 'Turn off channel actions' : 'Turn on channel actions',
      needs: null,
    };
    if (on && p.signedIn && !p.pending && missing.length) {
      out.needs = `Channel actions need ${missing.length === 1 ? 'one more permission' : 'more permissions'}: ${missing.join(' ')}. Sign in again to grant ${missing.length === 1 ? 'it' : 'them'}.`;
    }
    return out;
  }

  // The channel actions block on the YouTube card. No new permission: the
  // one sending asks for covers them. They cost quota, so it says how much.
  function youtubeActions(p) {
    const on = !!p.actionsWanted;
    const c = p.actionCosts || {};
    const bans = Math.floor(p.quota.dailyDefault / c.ban);
    return {
      on,
      text: (on
        ? 'Channel actions are on: each YouTube message in the dock has a ⋯ menu (delete, time out, ban).'
        : 'Channel actions are off. Turn them on to delete messages, time people out and ban them from the dock. No new permission.')
        + ` A ban or a timeout costs ${c.ban} quota units (about ${bans} a day with nothing else), an unban ${c.unban}, a delete ${c.delete}.`,
      button: on ? 'Turn off channel actions' : 'Turn on channel actions',
    };
  }

  // What the YouTube sign-in is used for.
  function youtubePermission(p) {
    return 'Asks Google for one permission, youtube.force-ssl — one of the two Google accepts for posting to live chat. '
      + 'Google has no chat-only permission, so the consent screen describes more than this server uses. '
      + `It posts chat messages, saves stream info when you ask, and ${p.actionsWanted ? 'moderates from the dock\'s ⋯ menu' : 'nothing else'}.`;
  }

  return { EVENT_SCOPES, ACTION_SCOPES, twitchPermissions, twitchActions, youtubeActions, youtubePermission };
});
