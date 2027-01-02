# Changelog

## [2.4.3](https://github.com/castwright/chatwright/compare/v2.4.2...v2.4.3) (2027-01-02)


### Bug Fixes

* **youtube:** a message removed on YouTube comes down while Castwright is live (refs [#266](https://github.com/castwright/chatwright/issues/266)) ([652da7b](https://github.com/castwright/chatwright/commit/652da7b41f40a2362c9c678781f3be09fda1bec7))

## [2.4.2](https://github.com/castwright/chatwright/compare/v2.4.1...v2.4.2) (2026-12-30)


### Bug Fixes

* **viewers:** leave out other channels' viewers while Castwright is live (refs [#255](https://github.com/castwright/chatwright/issues/255)) ([18425dd](https://github.com/castwright/chatwright/commit/18425dd7d29dc8d0e297211fef2466ebfdd1b78c))

## [2.4.1](https://github.com/castwright/chatwright/compare/v2.4.0...v2.4.1) (2026-12-30)


### Bug Fixes

* **viewers:** count the engine's broadcast when no source is on it ([39b79fb](https://github.com/castwright/chatwright/commit/39b79fb0a9ac6e984e6cb2208acb3a4e483a1c97))
* **viewers:** count the engine's broadcast when no source is on it ([411b127](https://github.com/castwright/chatwright/commit/411b12706e597afd5652f350ecc3f1dd9abb73db))

## [2.4.0](https://github.com/castwright/chatwright/compare/v2.3.1...v2.4.0) (2026-12-30)


### Features

* **build:** the app icon is Chatwright's family logo ([c2270e3](https://github.com/castwright/chatwright/commit/c2270e34738af87f8ea52deba1d483b3fdb6b739))
* **build:** the app icon is Chatwright's family logo ([f8ec20f](https://github.com/castwright/chatwright/commit/f8ec20fdeb55748bf13a7f962140ab6136093cb9))

## [2.3.1](https://github.com/castwright/chatwright/compare/v2.3.0...v2.3.1) (2026-12-29)


### Bug Fixes

* **youtube:** chat carries on past the engine's quota cut on any broadcast (refs [#249](https://github.com/castwright/chatwright/issues/249)) ([efd5e1e](https://github.com/castwright/chatwright/commit/efd5e1edc0aa925e6f5c6f275a286c937daeb61a))
* **youtube:** clearing YouTube takes the engine broadcast's chat too (refs [#250](https://github.com/castwright/chatwright/issues/250)) ([2342b42](https://github.com/castwright/chatwright/commit/2342b42e002292cdd48ca36e275ae8d6fbbde593))

## [2.3.0](https://github.com/castwright/chatwright/compare/v2.2.0...v2.3.0) (2026-12-24)


### Features

* **server:** list the channel's own Twitch emotes at /api/emotes ([#241](https://github.com/castwright/chatwright/issues/241)) ([07220e9](https://github.com/castwright/chatwright/commit/07220e92c456c4c59f6a7d0e71ccf55120eb3bc4))
* **twitch:** name the redeemed reward in the typed event ([b48678d](https://github.com/castwright/chatwright/commit/b48678d3ba44a59ddde839e9cbfa0b2a60d84e64))
* **twitch:** name the redeemed reward in the typed event ([#240](https://github.com/castwright/chatwright/issues/240)) ([e717376](https://github.com/castwright/chatwright/commit/e717376eb89f249dc98d3f339de97d46d376379b))

## [2.2.0](https://github.com/castwright/chatwright/compare/v2.1.2...v2.2.0) (2026-12-24)


### Features

* **server:** send typed stream events on /events?events=1 ([#237](https://github.com/castwright/chatwright/issues/237)) ([6792c94](https://github.com/castwright/chatwright/commit/6792c94917d37d2273d6dfc746ac8f35b4c15d52))

## [2.1.2](https://github.com/castwright/chatwright/compare/v2.1.1...v2.1.2) (2026-12-24)


### Bug Fixes

* **youtube:** an unban right after a ban waits until it will lift it (refs [#234](https://github.com/castwright/chatwright/issues/234)) ([ffca3f7](https://github.com/castwright/chatwright/commit/ffca3f7b1a98c4e6ce0a9cb603808c7591aa1642))

## [2.1.1](https://github.com/castwright/chatwright/compare/v2.1.0...v2.1.1) (2026-12-23)


### Bug Fixes

* **youtube:** a ban made here can still be undone after a restart (refs [#109](https://github.com/castwright/chatwright/issues/109)) ([62f1274](https://github.com/castwright/chatwright/commit/62f1274f6eec610d5de2989c47cda23c3bc01bae))

## [2.1.0](https://github.com/castwright/chatwright/compare/v2.0.0...v2.1.0) (2026-12-23)


### Features

* **youtube:** ban, time out and delete from the dock (refs [#109](https://github.com/castwright/chatwright/issues/109)) ([0d4a6d8](https://github.com/castwright/chatwright/commit/0d4a6d829bb442e590b1afc9f2eaa8bb4390f6d1))


### Bug Fixes

* **viewers:** a poll's caller gets that poll's answer, not a newer one (refs [#213](https://github.com/castwright/chatwright/issues/213)) ([1c5ee10](https://github.com/castwright/chatwright/commit/1c5ee1058d0101be8febe585d9ff313e8f01dc31))

## [2.0.0](https://github.com/castwright/duplexchat/compare/v1.21.0...v2.0.0) (2026-12-21)


### ⚠ BREAKING CHANGES

* rename duplexchat to Chatwright (refs #210)

### Features

* rename duplexchat to Chatwright (refs [#210](https://github.com/castwright/duplexchat/issues/210)) ([0d91e2f](https://github.com/castwright/duplexchat/commit/0d91e2f4bd739757e5c5a9448d492971c8b3fd17))

## [1.21.0](https://github.com/castwright/duplexchat/compare/v1.20.0...v1.21.0) (2026-12-21)


### Features

* **overlay:** a raid countdown on the overlay and in the dock ([3724ff8](https://github.com/castwright/duplexchat/commit/3724ff8084e39a5d38b62d2da860ac34c1fc402f))

## [1.20.0](https://github.com/castwright/duplexchat/compare/v1.19.0...v1.20.0) (2026-12-20)


### Features

* **dock:** a Twitch channel panel for chat modes, clear chat, shoutouts, announcements and raids ([0ba0161](https://github.com/castwright/duplexchat/commit/0ba016155b0a9958ec8e2a7fdaecb6769c023470))

## [1.19.0](https://github.com/castwright/duplexchat/compare/v1.18.0...v1.19.0) (2026-12-20)


### Features

* **dock:** a channel actions menu on each message, and the /setup switch for it ([cc6fe6b](https://github.com/castwright/duplexchat/commit/cc6fe6b64eeb4a344f219aa064d774059362021f))

## [1.18.0](https://github.com/castwright/duplexchat/compare/v1.17.0...v1.18.0) (2026-12-20)


### Features

* **twitch:** raids, shoutouts and announcements for channel actions ([75777f9](https://github.com/castwright/duplexchat/commit/75777f9721ae414429d26b728c65c73cb3fcf124))

## [1.17.0](https://github.com/castwright/duplexchat/compare/v1.16.0...v1.17.0) (2026-12-20)


### Features

* **twitch:** moderation through Helix for channel actions — ban, timeout, unban, delete, warn, clear chat, chat modes ([46650c9](https://github.com/castwright/duplexchat/commit/46650c9e921dfc36860570382424158b2211cddb))

## [1.16.0](https://github.com/castwright/duplexchat/compare/v1.15.2...v1.16.0) (2026-12-20)


### Features

* **actions:** /api/act routes, the Act dispatcher and the per-platform opt-in ([8ef9d64](https://github.com/castwright/duplexchat/commit/8ef9d646116ddee575ab42101e7d52c4fe6d5711))
* **actions:** keep each message's platform IDs beside the feed for channel actions ([94fad8b](https://github.com/castwright/duplexchat/commit/94fad8b5a9b395e436c3c353e7ab28e7f9a5b0aa))

## [1.15.2](https://github.com/castwright/duplexchat/compare/v1.15.1...v1.15.2) (2026-12-18)


### Bug Fixes

* **targets:** keep YouTube replies on the engine's broadcast while it's live ([6b31986](https://github.com/castwright/duplexchat/commit/6b319862f5c51b2752bcac53b76053a030a7e3cf))
* **targets:** keep YouTube replies on the engine's broadcast while it's live ([d420922](https://github.com/castwright/duplexchat/commit/d42092284bd02d42a49a1f58d2578bda4a408d07))

## [1.15.1](https://github.com/castwright/duplexchat/compare/v1.15.0...v1.15.1) (2026-12-16)


### Bug Fixes

* **youtube:** follow the engine's broadcast from chat.youtube.feed, Unlisted included ([2e346c2](https://github.com/castwright/duplexchat/commit/2e346c2acc75a6a3026e98b8d2ee5b7532cdfd99))
* **youtube:** follow the engine's broadcast from chat.youtube.feed, Unlisted included ([84ac124](https://github.com/castwright/duplexchat/commit/84ac124c5a66e186d147c0348e39b1f8deebdc40))

## [1.15.0](https://github.com/castwright/duplexchat/compare/v1.14.2...v1.15.0) (2026-12-16)


### Features

* **youtube:** take YouTube chat from Castwright's engine feed while it's live ([5f3cb2f](https://github.com/castwright/duplexchat/commit/5f3cb2f771968567631eeca41ec2883eea0f1f08))
* **youtube:** take YouTube chat from Castwright's engine feed while it's live ([c98cd1b](https://github.com/castwright/duplexchat/commit/c98cd1bbe33ca31f487a6cddf04010d026f5f67f))

## [1.14.2](https://github.com/castwright/duplexchat/compare/v1.14.1...v1.14.2) (2026-12-16)


### Performance

* **youtube:** poll live chat every 2 s instead of up to 8 s ([860f4b0](https://github.com/castwright/duplexchat/commit/860f4b0da77fb6cb3f926253c26b49202e62374c))
* **youtube:** poll live chat every 2 s instead of up to 8 s ([0b47e65](https://github.com/castwright/duplexchat/commit/0b47e65eace3360ddc8cebef22873b069455e000))

## [1.14.1](https://github.com/castwright/duplexchat/compare/v1.14.0...v1.14.1) (2026-12-13)


### Bug Fixes

* **overlay:** draw poll lines at full strength, like chat ([0da52bd](https://github.com/castwright/duplexchat/commit/0da52bd3962eb4e6699c3faa9a54878eb365d617))
* **overlay:** draw poll lines at full strength, like chat ([b7de8c1](https://github.com/castwright/duplexchat/commit/b7de8c19c1eae5b17eba3b6da414663adaa8b11b))

## [1.14.0](https://github.com/castwright/duplexchat/compare/v1.13.0...v1.14.0) (2026-12-11)


### Features

* **themes:** an in-app theme editor with a live preview ([25a2e33](https://github.com/castwright/duplexchat/commit/25a2e338c1f8c39d5b772401ebc96b0bc42237cd))

## [1.13.0](https://github.com/castwright/duplexchat/compare/v1.12.1...v1.13.0) (2026-12-11)


### Features

* **themes:** theme the overlay and dock from the panel, with built-in presets ([2b944d9](https://github.com/castwright/duplexchat/commit/2b944d95a87ab44703917a2086ed6686ba7a3d77))

## [1.12.1](https://github.com/castwright/duplexchat/compare/v1.12.0...v1.12.1) (2026-12-11)


### Bug Fixes

* **panel:** describe duplexchat as two-way chat in the header ([e679b34](https://github.com/castwright/duplexchat/commit/e679b34ff1a3dd9655b732c3a4da55706a24c399))

## [1.12.0](https://github.com/castwright/duplexchat/compare/v1.11.3...v1.12.0) (2026-12-10)


### Features

* **ignore:** keep chosen chatters and bots off the overlay ([6070bcb](https://github.com/castwright/duplexchat/commit/6070bcb5b151bb7aaefcb8a5483f4dd6769c0429))


### Bug Fixes

* **deps:** build with go1.27.5 for the net/http and encoding/json fixes ([67427ba](https://github.com/castwright/duplexchat/commit/67427ba673ab68dbd27e7e43f4155b9f375f358b))
* **panel:** hide the Twitch event kinds while events are off ([70dff5e](https://github.com/castwright/duplexchat/commit/70dff5ec3d142c63d9f14ea2702006211e5b9483))

## [1.11.3](https://github.com/castwright/duplexchat/compare/v1.11.2...v1.11.3) (2026-12-10)


### Bug Fixes

* **overlay:** serve overlay.css from the app folder when it's there ([d16aee1](https://github.com/castwright/duplexchat/commit/d16aee1b0bf7e3fe905d2b8114a84762e7d83713))

## [1.11.2](https://github.com/castwright/duplexchat/compare/v1.11.1...v1.11.2) (2026-12-09)


### Bug Fixes

* **youtube:** follow a channel's /live while reading, drop an ended broadcast within seconds ([ba219f2](https://github.com/castwright/duplexchat/commit/ba219f217b6168886d898af2c7d10ea1f237ca0b))

## [1.11.1](https://github.com/castwright/duplexchat/compare/v1.11.0...v1.11.1) (2026-12-09)


### Bug Fixes

* **twitchevents:** say when a ticked kind is missing its permission ([1181459](https://github.com/castwright/duplexchat/commit/1181459674490db3964b389f76e7ca4550ed51a7))

## [1.11.0](https://github.com/castwright/duplexchat/compare/v1.10.1...v1.11.0) (2026-12-09)


### Features

* **twitchevents:** ad break notice on the dock ([575b45c](https://github.com/castwright/duplexchat/commit/575b45c445c90c6473a62c3144a31921f545a1ab))
* **twitchevents:** polls and predictions ([7b9169e](https://github.com/castwright/duplexchat/commit/7b9169ee2e2bf77d9ec9639192af1fcfcd430b69))
* **twitchevents:** shoutouts received and charity donations ([501658a](https://github.com/castwright/duplexchat/commit/501658a060054b1b9f7b58c0de43cdd91c359a77))

## [1.10.1](https://github.com/IamMrCupp/duplexchat/compare/v1.10.0...v1.10.1) (2026-12-09)


### Bug Fixes

* **server:** skip a Windows-reserved port instead of quitting ([69cf3db](https://github.com/IamMrCupp/duplexchat/commit/69cf3dbc01b94ce584747823c85d48c4bd5512a0))

## [1.10.0](https://github.com/IamMrCupp/duplexchat/compare/v1.9.0...v1.10.0) (2026-12-09)


### Features

* **castwright:** stream events and YouTube viewer count for the slots duplexchat provides ([dbecbec](https://github.com/IamMrCupp/duplexchat/commit/dbecbecb01a82addbc89abb91aecbf673a9fc040))

## [1.9.0](https://github.com/IamMrCupp/duplexchat/compare/v1.8.0...v1.9.0) (2026-12-09)


### Features

* **castwright:** Castwright plugin mode — hello, chat publish, health and shutdown ([008c1be](https://github.com/IamMrCupp/duplexchat/commit/008c1bee5e7ed0af2bb56d55070b593906c3dfb8))

## [1.8.0](https://github.com/IamMrCupp/duplexchat/compare/v1.7.0...v1.8.0) (2026-12-09)


### Features

* **twitchevents:** show Twitch's built-in channel-point rewards too ([5ee2532](https://github.com/IamMrCupp/duplexchat/commit/5ee25320fbaf7563ad59960311abc51b0b36fd58))

## [1.7.0](https://github.com/IamMrCupp/duplexchat/compare/v1.6.1...v1.7.0) (2026-12-09)


### Features

* **twitchevents:** hype train begin and end ([efae4c6](https://github.com/IamMrCupp/duplexchat/commit/efae4c622502d6893a369fc62ee87fefc87cd421))


### Bug Fixes

* **secrets:** wait out another copy's rename or read on Windows ([8c26d5f](https://github.com/IamMrCupp/duplexchat/commit/8c26d5fd3a8dd0909ca75374ca2028c55b40201d))
* **setup:** list the event permissions on the Twitch card ([5a0c6a3](https://github.com/IamMrCupp/duplexchat/commit/5a0c6a3451d778d76bdc18b12d92720a1d9f6ca1))

## [1.6.1](https://github.com/IamMrCupp/duplexchat/compare/v1.6.0...v1.6.1) (2026-12-08)


### Bug Fixes

* **signin:** clear the old problem before a new sign-in's tokens land ([c8ac403](https://github.com/IamMrCupp/duplexchat/commit/c8ac403e269b7ed44bf53e10cadb3a1ae22f5271))

## [1.6.0](https://github.com/IamMrCupp/duplexchat/compare/v1.5.0...v1.6.0) (2026-12-08)


### Features

* **overlay:** event classes and an events filter on overlay and dock ([d4183fe](https://github.com/IamMrCupp/duplexchat/commit/d4183fe0c15ad7d1eeef4b2ad54e51af6e03a0cd))

## [1.5.0](https://github.com/IamMrCupp/duplexchat/compare/v1.4.0...v1.5.0) (2026-12-08)


### Features

* **twitchevents:** EventSub session with follows and channel-point redemptions ([1034f13](https://github.com/IamMrCupp/duplexchat/commit/1034f13bb3390723b5e37f54fafbfd619075d530))


### Bug Fixes

* **twitchevents:** finish renaming the socket context ([f174adc](https://github.com/IamMrCupp/duplexchat/commit/f174adcbe8fde30b05062e5110fafd71fd639d4d))
* **twitchevents:** say goodbye with a close frame when a session is cancelled ([0b625e8](https://github.com/IamMrCupp/duplexchat/commit/0b625e8c9796eb78c6dac0384cb41d275f868c92))

## [1.4.0](https://github.com/IamMrCupp/duplexchat/compare/v1.3.0...v1.4.0) (2026-12-08)


### Features

* **app:** typed event object on system lines ([101561b](https://github.com/IamMrCupp/duplexchat/commit/101561b80253ec1dfb0300a0de0c5d95268b1de1))

## [1.3.0](https://github.com/IamMrCupp/duplexchat/compare/v1.2.0...v1.3.0) (2026-12-08)


### Features

* **config:** twitchEvents setting and panel toggle ([d6b76b4](https://github.com/IamMrCupp/duplexchat/commit/d6b76b4f048c8c25fedee5aa61a1371e9d708a5b))

## [1.2.0](https://github.com/IamMrCupp/duplexchat/compare/v1.1.0...v1.2.0) (2026-12-08)


### Features

* **twitchsend:** ask for event scopes when events are turned on ([df3c7d9](https://github.com/IamMrCupp/duplexchat/commit/df3c7d947ebc3a59d8de92bae738f42c3d20ea96))

## [1.1.0](https://github.com/IamMrCupp/duplexchat/compare/v1.0.0...v1.1.0) (2026-12-08)


### Features

* **ws:** minimal RFC 6455 client on the standard library ([17e1724](https://github.com/IamMrCupp/duplexchat/commit/17e1724189344e90722847639ddfb1d717f71e92))


### Bug Fixes

* **ws:** report a handshake timeout as the context's error every time ([44dc037](https://github.com/IamMrCupp/duplexchat/commit/44dc037db6134e22a47fd1148033f83eac9bb861))

## [1.0.0](https://github.com/IamMrCupp/duplexchat/compare/v0.23.4...v1.0.0) (2026-12-07)


### Chores

* **release:** release 1.0.0 ([baea93f](https://github.com/IamMrCupp/duplexchat/commit/baea93f748ffba4d2560002fee5a1eae82b6c323))

## [0.23.4](https://github.com/IamMrCupp/duplexchat/compare/v0.23.3...v0.23.4) (2026-12-07)


### Bug Fixes

* **emotes:** load emotes over HTTP/1.1 so a slow 7TV doesn't drop channel sets ([46f7e5b](https://github.com/IamMrCupp/duplexchat/commit/46f7e5b2f1e21da8ba87243a2b338903497a34e6))

## [0.23.3](https://github.com/IamMrCupp/duplexchat/compare/v0.23.2...v0.23.3) (2026-12-03)


### Bug Fixes

* **youtube:** follow a channel off a scheduled broadcast to the one that went live ([507ea63](https://github.com/IamMrCupp/duplexchat/commit/507ea63fc2b9a88a59545362a466c60c47887718))

## [0.23.2](https://github.com/IamMrCupp/duplexchat/compare/v0.23.1...v0.23.2) (2026-11-29)


### Bug Fixes

* **dock:** a double-click on Clear chat arms it, it doesn't clear (refs [#92](https://github.com/IamMrCupp/duplexchat/issues/92)) ([c43ac0a](https://github.com/IamMrCupp/duplexchat/commit/c43ac0ab9012b0006a711edbe0d280d070f0528a))

## [0.23.1](https://github.com/IamMrCupp/duplexchat/compare/v0.23.0...v0.23.1) (2026-11-29)


### Bug Fixes

* **pages:** the dock and stream info titles say duplexchat ([41e0461](https://github.com/IamMrCupp/duplexchat/commit/41e046160c1c3b298640612f375f08161f86f034))

## [0.23.0](https://github.com/IamMrCupp/duplexchat/compare/v0.22.0...v0.23.0) (2026-11-29)


### Features

* **dock:** clear both chats from the dock, two presses to fire (closes [#92](https://github.com/IamMrCupp/duplexchat/issues/92)) ([9c1981d](https://github.com/IamMrCupp/duplexchat/commit/9c1981df7598bd04a857aa9678993c66dc4dd014))

## [0.22.0](https://github.com/IamMrCupp/duplexchat/compare/v0.21.0...v0.22.0) (2026-11-29)


### Features

* **build:** the Windows executable carries multichat's icon (refs [#19](https://github.com/IamMrCupp/duplexchat/issues/19)) ([d120ff1](https://github.com/IamMrCupp/duplexchat/commit/d120ff108ad73d3b15b5990d1f9fd071c6370998))

## [0.21.0](https://github.com/IamMrCupp/duplexchat/compare/v0.20.0...v0.21.0) (2026-11-28)


### Features

* **youtube:** read and save stream info (refs [#17](https://github.com/IamMrCupp/duplexchat/issues/17)) ([ce4d8c0](https://github.com/IamMrCupp/duplexchat/commit/ce4d8c06bb0e4a63220d88a56946f2f730cb37c5))

## [0.20.0](https://github.com/IamMrCupp/duplexchat/compare/v0.19.0...v0.20.0) (2026-11-28)


### Features

* **twitch:** read and save stream info (refs [#17](https://github.com/IamMrCupp/duplexchat/issues/17)) ([ccd4870](https://github.com/IamMrCupp/duplexchat/commit/ccd4870a4b141cb9ff5979a53662dcaee0aacc9c))

## [0.19.0](https://github.com/IamMrCupp/duplexchat/compare/v0.18.0...v0.19.0) (2026-11-28)


### Features

* **info:** stream info API and presets (refs [#17](https://github.com/IamMrCupp/duplexchat/issues/17)) ([2704cf6](https://github.com/IamMrCupp/duplexchat/commit/2704cf6e8815e4b192b6277c6b7d65488f3b2bb4))

## [0.18.0](https://github.com/IamMrCupp/duplexchat/compare/v0.17.0...v0.18.0) (2026-11-28)


### Features

* **viewers:** the official YouTube count as an opt-in ([#14](https://github.com/IamMrCupp/duplexchat/issues/14)) ([d9fdbbc](https://github.com/IamMrCupp/duplexchat/commit/d9fdbbc0e6212dc2a9f83612d9480347f1d17831))

## [0.17.0](https://github.com/IamMrCupp/duplexchat/compare/v0.16.1...v0.17.0) (2026-11-28)


### Features

* **viewers:** live viewer counts for the overlay bar (refs [#14](https://github.com/IamMrCupp/duplexchat/issues/14)) ([2fd22d5](https://github.com/IamMrCupp/duplexchat/commit/2fd22d5d99daf11785cd7914506b5a6bee4d65b4))

## [0.16.1](https://github.com/IamMrCupp/duplexchat/compare/v0.16.0...v0.16.1) (2026-11-28)


### Bug Fixes

* **oauth:** read the tokens and join a refresh in one step ([dc5ded2](https://github.com/IamMrCupp/duplexchat/commit/dc5ded243b5b1d8e8dcaa9baf3dcd9ee6357350d))

## [0.16.0](https://github.com/IamMrCupp/duplexchat/compare/v0.15.0...v0.16.0) (2026-11-28)


### Features

* **youtube:** PKCE sign-in, quota guard and sending ([#12](https://github.com/IamMrCupp/duplexchat/issues/12)) ([ae240bb](https://github.com/IamMrCupp/duplexchat/commit/ae240bb0b9b6351bb2dd1dd3ff45422680b7ae1d))

## [0.15.0](https://github.com/IamMrCupp/duplexchat/compare/v0.14.0...v0.15.0) (2026-11-28)


### Features

* **twitch:** device-code sign-in and sending ([#11](https://github.com/IamMrCupp/duplexchat/issues/11)) ([7e8b73f](https://github.com/IamMrCupp/duplexchat/commit/7e8b73f3ef10e15c060320504b69fedb63b0a0f1))

## [0.14.0](https://github.com/IamMrCupp/duplexchat/compare/v0.13.0...v0.14.0) (2026-11-27)


### Features

* **setup:** setup state, actions and the sign-in callback (refs [#13](https://github.com/IamMrCupp/duplexchat/issues/13)) ([23d0469](https://github.com/IamMrCupp/duplexchat/commit/23d04698237179987fec99ef6c10129b9c2a3180))

## [0.13.0](https://github.com/IamMrCupp/duplexchat/compare/v0.12.0...v0.13.0) (2026-11-27)


### Features

* **dock:** send replies through the gate ([#10](https://github.com/IamMrCupp/duplexchat/issues/10)) ([e7877c3](https://github.com/IamMrCupp/duplexchat/commit/e7877c35f2a013d4df669d5ef54e5b0ba544be50))

## [0.12.0](https://github.com/IamMrCupp/duplexchat/compare/v0.11.0...v0.12.0) (2026-11-27)


### Features

* **auth:** reply targets and platform status for the dock ([#9](https://github.com/IamMrCupp/duplexchat/issues/9)) ([69ec532](https://github.com/IamMrCupp/duplexchat/commit/69ec532d4df4dcb22a810728da74cf500be3439e))

## [0.11.0](https://github.com/IamMrCupp/duplexchat/compare/v0.10.0...v0.11.0) (2026-11-27)


### Features

* **auth:** token session with single-use refresh and one 401 retry (refs [#9](https://github.com/IamMrCupp/duplexchat/issues/9)) ([1968518](https://github.com/IamMrCupp/duplexchat/commit/19685189dc8ca1991facfa3f0cee5efbcc019dbd))


### Bug Fixes

* **auth:** make the secrets store safe for concurrent use (refs [#9](https://github.com/IamMrCupp/duplexchat/issues/9)) ([f75a429](https://github.com/IamMrCupp/duplexchat/commit/f75a4293fdddd617009b30a656de6819214bcfce))

## [0.10.0](https://github.com/IamMrCupp/duplexchat/compare/v0.9.0...v0.10.0) (2026-11-27)


### Features

* **auth:** secrets.json store and sending lock (refs [#9](https://github.com/IamMrCupp/duplexchat/issues/9)) ([b5cf2f2](https://github.com/IamMrCupp/duplexchat/commit/b5cf2f2d83790aa5468f7905269b69c69b656cfa))

## [0.9.0](https://github.com/IamMrCupp/duplexchat/compare/v0.8.0...v0.9.0) (2026-11-26)


### Features

* **cli:** open the panel in an app window with --window ([#5](https://github.com/IamMrCupp/duplexchat/issues/5)) ([956c6e6](https://github.com/IamMrCupp/duplexchat/commit/956c6e6ece4def65bd8e077a9d71ceaebe564f7b))

## [0.8.0](https://github.com/IamMrCupp/duplexchat/compare/v0.7.0...v0.8.0) (2026-11-26)


### Features

* **youtube:** read live chat through InnerTube ([#8](https://github.com/IamMrCupp/duplexchat/issues/8)) ([c6f1a22](https://github.com/IamMrCupp/duplexchat/commit/c6f1a2276a4f7ee468b1346a4380d95862b7f9d9))

## [0.7.0](https://github.com/IamMrCupp/duplexchat/compare/v0.6.0...v0.7.0) (2026-11-26)


### Features

* **emotes:** 7TV, BTTV and FFZ emotes ([#7](https://github.com/IamMrCupp/duplexchat/issues/7)) ([cf255d4](https://github.com/IamMrCupp/duplexchat/commit/cf255d4a3c1b3b12f13888c0cec0ab6e9f1c315b))

## [0.6.0](https://github.com/IamMrCupp/duplexchat/compare/v0.5.0...v0.6.0) (2026-11-26)


### Features

* **twitch:** read chat over anonymous IRC ([#6](https://github.com/IamMrCupp/duplexchat/issues/6)) ([707c1a1](https://github.com/IamMrCupp/duplexchat/commit/707c1a132b58bd5a9bc4d944f462bc7ba0ff75ea))

## [0.5.0](https://github.com/IamMrCupp/duplexchat/compare/v0.4.0...v0.5.0) (2026-11-26)


### Features

* **panel:** sources, test and clear behind the gate ([#16](https://github.com/IamMrCupp/duplexchat/issues/16)) ([fa578dc](https://github.com/IamMrCupp/duplexchat/commit/fa578dc07cab47f63dfa2c8b77ad930af2ddafb2))

## [0.4.0](https://github.com/IamMrCupp/duplexchat/compare/v0.3.0...v0.4.0) (2026-11-26)


### Features

* **gate:** port the write-route gate and session token ([#32](https://github.com/IamMrCupp/duplexchat/issues/32)) ([849f122](https://github.com/IamMrCupp/duplexchat/commit/849f122a599347681c90818748d281f1748a162c))

## [0.3.0](https://github.com/IamMrCupp/duplexchat/compare/v0.2.0...v0.3.0) (2026-11-26)


### Features

* **server:** state, fonts, port fallback and banner ([#4](https://github.com/IamMrCupp/duplexchat/issues/4)) ([d3e75ab](https://github.com/IamMrCupp/duplexchat/commit/d3e75abf2b685e9ebb73993e9c77ac39e03a007a))

## [0.2.0](https://github.com/IamMrCupp/duplexchat/compare/v0.1.0...v0.2.0) (2026-11-26)


### Features

* **server:** SSE hub with history and heartbeat ([389ccec](https://github.com/IamMrCupp/duplexchat/commit/389ccec1d5d25eb7597395f66e268c238ad6b145))

## 0.1.0 (2026-11-26)


### Features

* **config:** load and save config.json like multichat (refs [#4](https://github.com/IamMrCupp/duplexchat/issues/4)) ([7f19a90](https://github.com/IamMrCupp/duplexchat/commit/7f19a9053ebfba3a2fc250f9b6838fd0548878f1))
