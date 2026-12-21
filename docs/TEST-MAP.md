# Test map

Every test case in multichat's suite at `29a9d2c` (`test/*.test.js`), plus the upstream YouTube cases ported since (`youtube-follow-live.test.js` at `fc7bd97`, #129), and the test in Chatwright that ports it. **174 of 174.**

- The Go tests run with `go test ./...`. The 4 browser-logic files (`dock-logic`, `info-logic`, `overlay-options`, `viewer-bar`) are copied verbatim into `test/` and run with `node --test`, as in multichat.
- Names match the source's where they can, so a case can be found from either side. Where one source case is spread over several Go tests, or a golden table generated from multichat's own code covers it, every place is listed.
- `TestTestMap` checks this file: 174 rows, numbered in order per file, and every Go test or JS file it names exists. A renamed test fails it.

## gate.test.js (9)

| # | multichat | Chatwright |
|---|---|---|
| 1 | loopback addresses | `internal/gate/gate_test.go:TestLoopbackAddresses` |
| 2 | a well-formed local request passes | `internal/gate/gate_test.go:TestWellFormedLocalRequestPasses` |
| 3 | non-loopback peer is refused, whatever else it sends | `internal/gate/gate_test.go:TestNonLoopbackPeerRefused` |
| 4 | a request relayed by a proxy is refused | `internal/gate/gate_test.go:TestProxyRefused` |
| 5 | foreign Host is refused (DNS rebinding) | `internal/gate/gate_test.go:TestForeignHostRefused` |
| 6 | cross-origin is refused | `internal/gate/gate_test.go:TestCrossOriginRefused` |
| 7 | a write with no Origin at all is refused; a read may omit it | `internal/gate/gate_test.go:TestOriginRequiredForWritesOptionalForReads` |
| 8 | token: missing, empty and wrong are refused | `internal/gate/gate_test.go:TestToken` |
| 9 | tokens are long and never repeat | `internal/gate/gate_test.go:TestTokensLongAndUnique` |

## targets.test.js (7)

| # | multichat | Chatwright |
|---|---|---|
| 1 | the only source of a platform becomes its reply target | `internal/targets/view_test.go:TestTheOnlySourceOfAPlatformBecomesItsReplyTarget` |
| 2 | a source added later never takes over — even a YouTube one that is already live | `internal/targets/view_test.go:TestASourceAddedLaterNeverTakesOverEvenALiveYouTubeOne` |
| 3 | removing the pinned source leaves no target; it does not hop to another | `internal/targets/view_test.go:TestRemovingThePinnedSourceLeavesNoTargetItDoesNotHop` |
| 4 | an explicit pick moves the target, and only to a real source of that platform | `internal/targets/view_test.go:TestAnExplicitPickMovesTheTargetOnlyToARealSourceOfThatPlatform` |
| 5 | the key follows the broadcast, so a page showing the old one is caught | `internal/targets/view_test.go:TestTheKeyFollowsTheBroadcast` |
| 6 | the choice is saved by URL and restored on the next start | `internal/targets/view_test.go:TestTheChoiceIsSavedByURLAndRestoredOnTheNextStart` |
| 7 | a YouTube target carries whose stream it is, when the reader could tell | `internal/targets/view_test.go:TestAYouTubeTargetCarriesWhoseStreamItIs` |

## tokens.test.js (8)

| # | multichat | Chatwright |
|---|---|---|
| 1 | missing file reads as empty and is not created by reading | `internal/secrets/store_test.go:TestMissingFileReadsEmptyAndIsNotCreated` |
| 2 | written owner-only, round-trips, sections are independent | `internal/secrets/store_test.go:TestWrittenOwnerOnlyRoundTripsSectionsIndependent` |
| 3 | a file someone loosened is tightened before it is used | `internal/secrets/store_test.go:TestLoosenedFileIsTightenedBeforeUse` |
| 4 | a file that can't be parsed is set aside, reported, and never overwritten in place | `internal/secrets/store_test.go:TestUnparseableFileSetAsideReportedNeverOverwritten` |
| 5 | a file that can't be read is reported and never written over | `internal/secrets/store_test.go:TestUnreadableFileReportedNeverWrittenOver` |
| 6 | two stores on one file see each other's writes and merge by section | `internal/secrets/store_test.go:TestTwoStoresSeeEachOtherAndMergeBySection` |
| 7 | send lock: one process per folder; a dead owner's lock is taken over | `internal/secrets/store_test.go:TestSendLockOnePerFolderDeadOwnerTakenOver` |
| 8 | get returns a copy | `internal/secrets/store_test.go:TestGetReturnsACopy` |

## sendapi.test.js (14)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | session hands the dock its token and platform state | `internal/server/session_test.go:TestSessionHandsOutToken`<br>`internal/server/sending_test.go:TestSessionHandsTheDockItsTokenAndPlatformState` | split: headers/token with no senders, platform state with a fake sender |
| 2 | session refuses a foreign Host, a foreign Origin and a LAN client | `internal/server/session_test.go:TestSessionRefusals` |  |
| 3 | send: one platform | `internal/server/send_test.go:TestSendOnePlatform` |  |
| 4 | send: both, where one fails with the platform's reason | `internal/server/send_test.go:TestSendBothWhereOneFailsWithThePlatformsReason` |  |
| 5 | send: not signed in, no chat connected, platform not built | `internal/server/send_test.go:TestSendNotSignedInNoChatConnectedPlatformNotBuilt` |  |
| 6 | send: rate limit carries retryAfter; a throwing sender does not leak its error | `internal/server/send_test.go:TestSendRateLimitCarriesRetryAfterAThrowingSenderDoesNotLeak` |  |
| 7 | send: bad bodies | `internal/server/send_test.go:TestSendBadBodies` |  |
| 8 | send gating: no token, wrong token, foreign Host, cross-origin, non-loopback | `internal/server/send_test.go:TestSendGating` |  |
| 9 | setup state is gated the same way and carries no secrets | `internal/server/setup_test.go:TestSetupStateIsGated` |  |
| 10 | routes that are not ours fall through | `internal/server/setup_test.go:TestRoutesNotOursFallThrough` |  |
| 11 | reply target: a send only goes where the page said it would | `internal/server/send_test.go:TestReplyTargetASendOnlyGoesWhereThePageSaid` |  |
| 12 | reply target: choosing one is gated and validated | `internal/server/sending_test.go:TestReplyTargetChoosingOneIsGatedAndValidated` |  |
| 13 | length: each platform's own limit, checked for both before anything is sent | `internal/server/send_test.go:TestLengthEachPlatformsOwnLimitCheckedForBothBeforeAnythingIsSent` |  |
| 14 | wrong channel: signed in as one channel while reading another's chat is said, not refused | `internal/server/sending_test.go:TestWrongChannelIsSaidNotRefused`<br>`internal/server/send_test.go:TestWrongChannelStillSends` |  |

## twitch-url.test.js (3)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | plain channel links | `internal/twitch/golden_test.go:TestSmallGoldens` | table-driven: every URL from this case is a row in testdata/twitch/golden/channel-urls.json, expected values generated by multichat lib/twitch.js |
| 2 | popout, moderator, embed and dashboard links | `internal/twitch/golden_test.go:TestSmallGoldens` | same golden table (channel-urls.json) covers all five URLs |
| 3 | things that are not a channel | `internal/twitch/golden_test.go:TestSmallGoldens` | same golden table covers all six inputs (null expected as "") |

## twitch-send.test.js (29)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | device code flow: code shown, polled, signed in, stored owner-only | `internal/twitchsend/send_test.go:TestDeviceCodeFlow` |  |
| 2 | device flow: refused, and expired before approval | `internal/twitchsend/send_test.go:TestDeviceFlowRefusedAndExpired` |  |
| 3 | device flow: cancel stops polling; no client ID is refused before any request | `internal/twitchsend/send_test.go:TestDeviceFlowCancelAndNoClientID` |  |
| 4 | client ID: validated, and changing it signs out | `internal/twitchsend/send_test.go:TestClientIDValidatedAndChangingSignsOut` |  |
| 5 | send: looks the channel up once, posts as the signed-in user | `internal/twitchsend/send_test.go:TestSendLooksUpOncePostsAsSignedInUser` |  |
| 6 | send: Twitch's own reason comes back | `internal/twitchsend/send_test.go:TestSendTwitchsOwnReasonComesBack` |  |
| 7 | send: rate limited — backs off until Ratelimit-Reset and does not retry blind | `internal/twitchsend/send_test.go:TestSendRateLimitedBacksOffUntilReset` |  |
| 8 | send: rate limited with no reset header waits a minute | `internal/twitchsend/send_test.go:TestSendRateLimitedWithNoResetWaitsAMinute` |  |
| 9 | refresh: before expiry, once for concurrent sends, new refresh token persisted | `internal/twitchsend/send_test.go:TestRefreshBeforeExpiryOnceForConcurrentSends`<br>`internal/oauth/session_test.go:TestRefreshBeforeExpiryOnceForConcurrentCallersRotatedTokenPersisted` |  |
| 10 | a 401 gets one refresh and one retry | `internal/twitchsend/send_test.go:TestA401GetsOneRefreshAndOneRetry`<br>`internal/oauth/session_test.go:TestA401GetsOneRefreshAndOneRetry` |  |
| 11 | a dead refresh token signs out and says so | `internal/twitchsend/send_test.go:TestADeadRefreshTokenSignsOutAndSaysSo`<br>`internal/oauth/session_test.go:TestADeadRefreshTokenSignsOutAndSaysSo` |  |
| 12 | sign out revokes the token and forgets it | `internal/twitchsend/send_test.go:TestSignOutRevokesTheTokenAndForgetsIt` |  |
| 13 | Twitch unreachable: a plain failure, tokens kept | `internal/twitchsend/send_test.go:TestTwitchUnreachableIsAPlainFailureTokensKept` |  |
| 14 | over HTTP: sign in from the setup page, send from the dock, no token in any response | `internal/twitchsend/http_test.go:TestOverHTTPSignInFromSetupSendFromTheDock` |  |
| 15 | a refresh in flight when I sign out does not sign me back in | `internal/twitchsend/send_test.go:TestARefreshInFlightWhenISignOutDoesNotSignMeBackIn`<br>`internal/oauth/session_test.go:TestARefreshInFlightWhenISignOutDoesNotSignMeBackIn` |  |
| 16 | a refresh in flight when the client ID changes does not restore the old sign-in | `internal/twitchsend/send_test.go:TestARefreshInFlightWhenTheClientIDChangesDoesNotRestoreTheOldSignIn`<br>`internal/oauth/session_test.go:TestARefreshInFlightWhenTheClientChangesDoesNotRestoreTheOldSignIn` |  |
| 17 | two copies on one folder: the second uses the rotated refresh token instead of signing everyone out | `internal/twitchsend/send_test.go:TestTwoCopiesUseTheRotatedRefreshToken`<br>`internal/oauth/session_test.go:TestTwoCopiesOnOneFolderUseTheRotatedRefreshToken` |  |
| 18 | device flow keeps polling through network errors until the code expires | `internal/twitchsend/send_test.go:TestDeviceFlowKeepsPollingThroughNetworkErrorsUntilTheCodeExpires` |  |
| 19 | a second copy of the server does not send, and says why | `internal/twitchsend/http_test.go:TestASecondCopyDoesNotSendAndSaysWhy` |  |
| 20 | viewers: Get Streams with the dock's sign-in; offline channels are simply absent | `internal/twitchsend/viewers_test.go:TestViewersGetStreamsWithTheDocksSignInOfflineChannelsAreSimplyAbsent` |  |
| 21 | viewers: rate limit holds off, a dead token says signed out, errors are errors | `internal/twitchsend/viewers_test.go:TestViewersRateLimitHoldsOffADeadTokenSaysSignedOutErrorsAreErrors` |  |
| 22 | auth change is announced: sign-in landing, sign-out, client ID change — and a listener that throws breaks nothing | `internal/twitchsend/send_test.go:TestAuthChangeIsAnnounced` | a panicking listener stands in for a throwing one |
| 23 | stream info: an ordinary sign-in asks for chat only, and a save is refused before Twitch hears of it | `internal/twitchsend/info_test.go:TestInfoOrdinarySignInAsksForChatOnlyAndASaveIsRefusedBeforeTwitchHears` |  |
| 24 | stream info: a sign-in from before scopes were recorded counts as chat only | `internal/twitchsend/info_test.go:TestInfoASignInFromBeforeScopesWereRecordedCountsAsChatOnly` |  |
| 25 | stream info: the panel's sign-in asks for both scopes, and later sign-ins keep asking for both | `internal/twitchsend/info_test.go:TestInfoThePanelsSignInAsksForBothScopesAndLaterSignInsKeepAskingForBoth` |  |
| 26 | stream info: save patches my own channel with exactly what the form held | `internal/twitchsend/info_test.go:TestInfoSavePatchesMyOwnChannelWithExactlyWhatTheFormHeld` |  |
| 27 | stream info: Twitch's refusals come back in its words; a missing scope is not a dead sign-in | `internal/twitchsend/info_test.go:TestInfoTwitchsRefusalsComeBackInItsWordsAMissingScopeIsNotADeadSignIn` |  |
| 28 | stream info: category search, and the rules checked before Twitch is asked | `internal/twitchsend/info_test.go:TestInfoCategorySearchAndTheRulesCheckedBeforeTwitchIsAsked` |  |
| 29 | stream info over HTTP: grant from the panel, read, save — no token in any response | `internal/twitchsend/http_test.go:TestStreamInfoOverHTTPGrantFromThePanelReadSave` |  |

## youtube-owner.test.js (3)

| # | multichat | Chatwright |
|---|---|---|
| 1 | owner channel: videoDetails.channelId, past a long title and keywords | `internal/youtube/owner_test.go:TestOwnerChannelPastALongTitleAndKeywords`<br>`internal/youtube/golden_test.go:TestHelperGoldens` |
| 2 | owner channel: not some other channel mentioned earlier or later on the page | `internal/youtube/owner_test.go:TestOwnerChannelNotSomeOtherChannelMentionedEarlierOrLater`<br>`internal/youtube/golden_test.go:TestHelperGoldens` |
| 3 | owner channel: a page that does not say is null, not a guess | `internal/youtube/owner_test.go:TestOwnerChannelAPageThatDoesNotSayIsEmptyNotAGuess`<br>`internal/youtube/golden_test.go:TestHelperGoldens` |

## youtube-follow-live.test.js (4)

Added upstream after `29a9d2c` (multichat 7ff7ba6, b9f26d7); ported for #129.

| # | multichat | Chatwright |
|---|---|---|
| 1 | follow /live: switches from a scheduled broadcast to the one that went live | `internal/youtube/follow_test.go:TestFollowsLiveOffAScheduledBroadcast` |
| 2 | follow /live: same video on recheck keeps the chat it has | `internal/youtube/follow_test.go:TestFollowStaysWhenTheScheduledBroadcastStarts` |
| 3 | follow /live: a broadcast that ended is dropped, and the next one is picked up | `internal/youtube/follow_test.go:TestFollowDropsAnEndedBroadcast` |
| 4 | direct video link: never asks /live, even when the video is scheduled | `internal/youtube/follow_test.go:TestVideoLinkIsNeverFollowed` |

## youtube-send.test.js (35)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | sign-in: authorization URL is exactly the documented installed-app request, with PKCE | `internal/youtubesend/send_test.go:TestAuthorizationURLIsTheDocumentedRequestWithPKCE` |  |
| 2 | sign-in: the callback only honours a state this server issued, once | `internal/youtubesend/send_test.go:TestTheCallbackOnlyHonoursAStateThisServerIssuedOnce` |  |
| 3 | sign-in: cancelled, expired, bad code, no refresh token, no channel | `internal/youtubesend/send_test.go:TestSignInCancelledExpiredBadCodeNoRefreshTokenNoChannel` |  |
| 4 | send: one lookup per broadcast, then liveChatMessages.insert — and never a read | `internal/youtubesend/send_test.go:TestSendOneLookupPerBroadcastThenInsertNeverARead` |  |
| 5 | send: not live yet — no broadcast found, or no active chat on it | `internal/youtubesend/send_test.go:TestSendNotLiveYet` |  |
| 6 | send: YouTube's own reason comes back | `internal/youtubesend/send_test.go:TestSendYouTubesOwnReasonComesBack` |  |
| 7 | send: an ended chat is forgotten, so the next broadcast gets a fresh lookup | `internal/youtubesend/send_test.go:TestAnEndedChatIsForgotten` |  |
| 8 | quota exhausted: says so, says when it resets, and stops calling until then | `internal/youtubesend/send_test.go:TestQuotaExhaustedSaysWhenItResetsAndStopsCalling` |  |
| 9 | Pacific midnight arithmetic | `internal/youtubesend/send_test.go:TestPacificMidnightArithmetic` | the three JS asserts plus extra DST-edge and formatting checks |
| 10 | refresh: before expiry, once for concurrent sends; a 401 gets one refresh and one retry | `internal/youtubesend/send_test.go:TestRefreshBeforeExpiryOnceForConcurrentSendsAnd401Retry`<br>`internal/oauth/session_test.go:TestRefreshBeforeExpiryOnceForConcurrentCallersRotatedTokenPersisted`<br>`internal/oauth/session_test.go:TestA401GetsOneRefreshAndOneRetry` |  |
| 11 | a dead refresh token signs out, keeps the client, and says so | `internal/youtubesend/send_test.go:TestADeadRefreshTokenSignsOutKeepsTheClientAndSaysSo`<br>`internal/oauth/session_test.go:TestADeadRefreshTokenKeepsWhatKeepSays` |  |
| 12 | sign out revokes and forgets the tokens; changing the client forgets everything | `internal/youtubesend/send_test.go:TestSignOutRevokesAndChangingTheClientForgetsEverything` |  |
| 13 | over HTTP: gated, and no token, secret, code or verifier in any response | `internal/youtubesend/send_test.go:TestOverHTTPGatedAndNoSecretInAnyResponse` |  |
| 14 | a refresh in flight when I sign out does not sign me back in | `internal/youtubesend/send_test.go:TestARefreshInFlightWhenISignOutDoesNotSignMeBackIn`<br>`internal/oauth/session_test.go:TestARefreshInFlightWhenISignOutDoesNotSignMeBackIn` |  |
| 15 | a refresh in flight when the client changes does not put the old client back | `internal/youtubesend/send_test.go:TestARefreshInFlightWhenTheClientChangesDoesNotPutTheOldClientBack`<br>`internal/oauth/session_test.go:TestARefreshInFlightWhenTheClientChangesDoesNotRestoreTheOldSignIn` |  |
| 16 | the client changing while the browser is at Google cancels that sign-in | `internal/youtubesend/send_test.go:TestTheClientChangingWhileTheBrowserIsAtGoogleCancelsThatSignIn` |  |
| 17 | callback: a non-ASCII or wrong-length state gets the 400 page, not an exception | `internal/youtubesend/send_test.go:TestCallbackANonASCIIOrWrongLengthStateGetsThe400Page` |  |
| 18 | length: YouTube's 200 characters is enforced before any quota is spent | `internal/youtubesend/send_test.go:TestLengthTwoHundredBeforeAnyQuotaIsSpent` |  |
| 19 | length: a Both that fits Twitch but not YouTube sends to neither | `internal/youtubesend/send_test.go:TestABothThatFitsTwitchButNotYouTubeSendsToNeither` |  |
| 20 | viewers via the API: one videos.list a poll, counted against the quota estimate | `internal/youtubesend/viewers_test.go:TestViewersViaTheAPIOneVideosListAPollCountedAgainstTheQuotaEstimate` |  |
| 21 | viewers via the API: no answer when signed out or out of quota — and nothing is spent asking | `internal/youtubesend/viewers_test.go:TestViewersViaTheAPINoAnswerWhenSignedOutOrOutOfQuotaAndNothingIsSpentAsking` |  |
| 22 | viewer source: free unless switched, switched through the gated setup route | `internal/youtubesend/viewers_test.go:TestViewerSourceFreeUnlessSwitchedThroughTheGatedSetupRoute` |  |
| 23 | auth change is announced: sign-in landing, sign-out, client change — not a failed callback | `internal/youtubesend/send_test.go:TestAuthChangeIsAnnouncedNotAFailedCallback` |  |
| 24 | stream info: finds the live broadcast and its tags in two calls | `internal/youtubesend/info_test.go:TestInfoFindsTheLiveBroadcastAndItsTagsInTwoCalls` |  |
| 25 | stream info: nothing live means the soonest upcoming broadcast; nothing at all says so and stops | `internal/youtubesend/info_test.go:TestInfoNothingLiveMeansTheSoonestUpcomingNothingAtAllSaysSoAndStops` |  |
| 26 | stream info: title and category go through the broadcast for 1 unit, keeping what the form does not hold | `internal/youtubesend/info_test.go:TestInfoTitleAndCategoryGoThroughTheBroadcastFor1Unit` |  |
| 27 | stream info: changed tags go through the video for 50 units, in one call, keeping its description | `internal/youtubesend/info_test.go:TestInfoChangedTagsGoThroughTheVideoFor50UnitsKeepingItsDescription` |  |
| 28 | stream info: a save only lands on the broadcast the page was showing | `internal/youtubesend/info_test.go:TestInfoASaveOnlyLandsOnTheBroadcastThePageWasShowing` |  |
| 29 | stream info: no video under the broadcast's ID — title is saved, tags are left alone and it says so | `internal/youtubesend/info_test.go:TestInfoNoVideoUnderTheBroadcastsIDTitleSavedTagsLeftAlone` |  |
| 30 | stream info: Google's refusals in its words; quota gone stops everything until midnight Pacific | `internal/youtubesend/info_test.go:TestInfoGooglesRefusalsInItsWordsQuotaGoneStopsEverythingUntilMidnight` |  |
| 31 | stream info: categories are asked for once, and only the assignable ones are offered | `internal/youtubesend/info_test.go:TestInfoCategoriesAreAskedForOnceOnlyTheAssignableOnes` |  |
| 32 | stream info: the rules checked before any quota is spent, and the estimate counts what was spent | `internal/youtubesend/info_test.go:TestInfoRulesCheckedBeforeAnyQuotaAndTheEstimateCountsWhatWasSpent` |  |
| 33 | stream info over HTTP: read, pick a category, save to the shown broadcast — no token or secret in any response | `internal/youtubesend/info_test.go:TestStreamInfoOverHTTPReadPickACategorySaveToTheShownBroadcast` |  |
| 34 | sign-in records the handle and the channel ID, so two channels with one title can be told apart | `internal/youtubesend/send_test.go:TestSignInRecordsTheHandleAndTheChannelID` |  |
| 35 | the wrong channel on a real sign-in: the dock says whose name replies go out under | `internal/youtubesend/send_test.go:TestTheWrongChannelSaysWhoseNameRepliesGoOutUnder` |  |

## viewers.test.js (12)

| # | multichat | Chatwright |
|---|---|---|
| 1 | parse: live count, not live, and shapes it can't read | `internal/viewers/viewers_test.go:TestParseLiveCountNotLiveAndShapesItCantRead` |
| 2 | fetch: asks the watch page's interface for one video, and nothing official | `internal/viewers/viewers_test.go:TestFetchAsksTheWatchPagesInterfaceForOneVideoAndNothingOfficial` |
| 3 | poller: no sources, no chips, no requests | `internal/viewers/viewers_test.go:TestPollerNoSourcesNoChipsNoRequests` |
| 4 | poller: live counts, and a change is announced once | `internal/viewers/viewers_test.go:TestPollerLiveCountsAndAChangeIsAnnouncedOnce` |
| 5 | poller: offline is offline, not zero | `internal/viewers/viewers_test.go:TestPollerOfflineIsOfflineNotZero` |
| 6 | poller: Twitch not signed in says so instead of guessing | `internal/viewers/viewers_test.go:TestPollerTwitchNotSignedInSaysSoInsteadOfGuessing` |
| 7 | poller: a failed poll keeps the last number briefly, then admits it doesn't know | `internal/viewers/viewers_test.go:TestPollerAFailedPollKeepsTheLastNumberBrieflyThenAdmitsItDoesntKnow` |
| 8 | poller: several sources of one platform add up; duplicates are asked once | `internal/viewers/viewers_test.go:TestPollerSeveralSourcesOfOnePlatformAddUpDuplicatesAreAskedOnce` |
| 9 | poller: the timer only polls while a page is connected | `internal/viewers/viewers_test.go:TestPollerTheTimerOnlyPollsWhileAPageIsConnected` |
| 10 | poller: after a sign-in it asks again, even if a poll was already on the wire | `internal/viewers/viewers_test.go:TestPollerAfterASignInItAsksAgainEvenIfAPollWasAlreadyOnTheWire` |
| 11 | parse: people waiting for a broadcast to start are not people watching it | `internal/viewers/viewers_test.go:TestParsePeopleWaitingForABroadcastToStartAreNotPeopleWatchingIt` |
| 12 | the bar shows no YouTube number while the broadcast is only scheduled | `internal/viewers/viewers_test.go:TestTheBarShowsNoYouTubeNumberWhileTheBroadcastIsOnlyScheduled` |

## infoapi.test.js (15)

| # | multichat | Chatwright |
|---|---|---|
| 1 | info state: who is ready, what the limits are, presets — and nothing secret | `internal/server/info_test.go:TestInfoStateWhoIsReadyWhatTheLimitsArePresetsAndNothingSecret` |
| 2 | info state: a sender that only sends has no stream info | `internal/server/info_test.go:TestInfoStateASenderThatOnlySendsHasNoStreamInfo` |
| 3 | current: what the platform has now, per platform | `internal/server/info_test.go:TestInfoCurrentWhatThePlatformHasNowPerPlatform` |
| 4 | categories: Twitch is searched, YouTube is a list; an empty search asks nobody | `internal/server/info_test.go:TestInfoCategoriesTwitchIsSearchedYouTubeIsAListAnEmptySearchAsksNobody` |
| 5 | save: one form to both platforms, each told its own category and broadcast | `internal/server/info_test.go:TestInfoSaveOneFormToBothPlatformsEachToldItsOwnCategoryAndBroadcast` |
| 6 | save: category left alone, cleared, or refused as nonsense — per platform | `internal/server/info_test.go:TestInfoSaveCategoryLeftAloneClearedOrRefusedAsNonsensePerPlatform` |
| 7 | save: one side failing does not hide the other side working | `internal/server/info_test.go:TestInfoSaveOneSideFailingDoesNotHideTheOtherSideWorking` |
| 8 | save: a title that fits one platform and not the other saves to neither | `internal/server/info_test.go:TestInfoSaveATitleThatFitsOnePlatformAndNotTheOtherSavesToNeither` |
| 9 | save: bad bodies | `internal/server/info_test.go:TestInfoSaveBadBodies` |
| 10 | save: a sender that throws does not leak its error; a note and a cost come through | `internal/server/info_test.go:TestInfoSaveASenderThatThrowsDoesNotLeakItsErrorANoteAndACostComeThrough` |
| 11 | info gating: every route refuses what the send endpoint refuses | `internal/server/info_test.go:TestInfoGatingEveryRouteRefusesWhatTheSendEndpointRefuses` |
| 12 | a copy that does not own sending does not touch stream info either | `internal/server/info_test.go:TestInfoACopyThatDoesNotOwnSendingDoesNotTouchStreamInfoEither` |
| 13 | presets: kept by name, replaced whatever the case, deleted, capped — and never sent anywhere | `internal/server/info_test.go:TestInfoPresetsKeptByNameReplacedWhateverTheCaseDeletedCappedAndNeverSentAnywhere` |
| 14 | presets and tags from a hand-edited config are cleaned, not trusted | `internal/info/presets_test.go:TestPresetsAndTagsFromAHandEditedConfigAreCleanedNotTrusted` |
| 15 | info state repeats the dock's wrong-channel warning: this panel edits the signed-in channel | `internal/server/info_test.go:TestInfoStateRepeatsTheDocksWrongChannelWarning` |

## server.test.js (11)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | server: dock and setup pages are served, overlay routes are unchanged | `server_test.go:TestPagesServed` | binary-level; also asserts no Cyrillic in the output (the port prints an English banner) |
| 2 | server: session, then a gated send that reports honest state | `server_test.go:TestSessionFromBinary`<br>`server_test.go:TestGatedSendReportsHonestState` | split into session half and send half |
| 3 | server: binds loopback by default | `server_test.go:TestLoopbackByDefault` | checks for the English "On the local network" line; source checks the Russian "По локальной сети" |
| 4 | server: the panel's controls are gated like sending, so nobody else can change the source list | `server_test.go:TestPanelGated` |  |
| 5 | server: the test button sends English samples that say they are a test | `server_test.go:TestTestButton`<br>`internal/app/app_test.go:TestTestMessages` | binary test checks order/kinds; no-Cyrillic and says-test checks are in TestTestMessages |
| 6 | server: dock-logic.js is served, and a null body is a 400 | `server_test.go:TestSendNullBodyIs400` | also checks /dock-logic.js (again in TestViewersAndOverlayFiles) |
| 7 | server: Twitch client ID is saved to config.json and survives; no secrets file until sign-in | `server_test.go:TestTwitchClientIDSavedAndSurvives`<br>`internal/sources/store_test.go:TestTwitchClientIDSurvivesSaves` |  |
| 8 | server: a second copy on the same folder reads chat but will not send; a broken secrets file is set aside and reported | `server_test.go:TestBrokenSecretsFileIsSetAsideAndReported`<br>`server_test.go:TestSecondCopyDoesNotSend`<br>`server_test.go:TestSecondCopySessionSaysWhy`<br>`server_test.go:TestSetupFromBinary`<br>`server_test.go:TestPortFallback` |  |
| 9 | server: YouTube client goes to secrets.json (0600), never config.json; the panel still owns / | `server_test.go:TestYouTubeClientGoesToSecretsAndThePanelKeepsSlash` |  |
| 10 | server: viewer counts ride the event stream; the bar's files are served; the official source is an opt-in saved to config | `server_test.go:TestViewersAndOverlayFiles`<br>`server_test.go:TestYouTubeViewerSourceIsAnOptInSavedToConfig` |  |
| 11 | server: the stream info page is served, its API is gated, and presets land in config.json — nothing else does | `info_test.go:TestStreamInfoPageAPIAndPresetsFromTheBinary` |  |

## dock-logic.test.js (9)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | usable: a platform needs a sign-in and a reply target; Both needs both | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 2 | target lines say, in the page, where each reply goes or why it will not | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 3 | a reply target that moved between two reads is announced | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 4 | expect carries the keys on show, for exactly the platforms being sent to | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 5 | counter: the tightest limit of the target, in characters | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 6 | after a send: all sent clears the box and stays put | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 7 | after a send: half sent aims at the one that failed, then comes back to Both | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 8 | after a send: both failed keeps the text and the target | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 9 | after a send: does not go back to Both if Both stopped being usable | `test/dock-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |

## info-logic.test.js (6)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | tags as typed: split on commas and new lines, trimmed, repeats dropped whatever the case | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 2 | a save goes to the platforms that are ticked and ready, nowhere else | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 3 | the title counter uses the tightest limit among the platforms being saved to | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 4 | what stops a save, said in the page before the server is asked | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 5 | what is shown as "now", and how a result reads | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 6 | what a save sends: only the chosen platforms, the broadcast on show, and a category only where one was picked | `test/info-logic.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |

## overlay-options.test.js (4)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | bg: a percentage becomes the message background alpha | `test/overlay-options.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 2 | bg: zero is a real answer — no background at all | `test/overlay-options.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 3 | bg: over a hundred is opaque, not an error | `test/overlay-options.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 4 | bg: absent or junk leaves the stylesheet value alone | `test/overlay-options.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |

## viewer-bar.test.js (5)

| # | multichat | Chatwright | note |
|---|---|---|---|
| 1 | format: plain below ten thousand, abbreviated above, never invented | `test/viewer-bar.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 2 | options: off unless asked for; the bar sits at the edge messages leave by | `test/viewer-bar.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 3 | chips: one per platform that has a source, in a fixed order | `test/viewer-bar.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 4 | chips: offline and "can't tell" are said, not shown as zero | `test/viewer-bar.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
| 5 | bar height: its own height plus the gap to the edge it is pinned to | `test/viewer-bar.test.js` | copied verbatim (byte-identical); run by `node --test` in CI |
