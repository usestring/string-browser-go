# Changelog

## 0.5.0

To upgrade from 0.4.0: nothing to change. Every addition is optional.

With the String Browser release that serves macOS:

- `OSMacOS` is served. Set `OS: OSMacOS` on `SessionCreateParams` (a create, `Sessions.ConnectURL` and a preset's config) or on `ScreenshotParams`, `PDFParams` and `ContentParams` for a session whose browser presents macOS. Unset, a session is `OSWindows`, as before, so nothing changes for code that does not set it. No type changed: the fields and constants were already there, and the comments on `OS` and `OSMacOS` no longer say that `OSMacOS` is not served.
- How the API refuses `OS`, each with `Field` `"/os"`: any other value gets 400 with `CodeInvalidRequest`; `OSMacOS` with `Proxy.State` or `Proxy.City` gets 400 with `CodeUnsupportedCombination`; and a create that names a profile made for the other OS gets 409 with `CodeProfileOSMismatch` (this SDK does not create profiles or start a session from one yet).
- `Session.OS` is the operating system the session's browser presents, on a create's answer, `Sessions.Get` and each session of `Sessions.List`, so a create that named none can read which it was given. It is empty only for a session with none recorded.

## 0.4.0

To upgrade from 0.3.0: rename `InputPacing` to `Humanize` wherever you set it. The API refuses `inputPacing`, so 0.3.0 code that sets it has its creates and connect URLs refused.

Changes that need a change in your code:

- `SessionCreateParams.InputPacing` is renamed `Humanize`, and its type and constants with it: `Humanize`, `HumanizeOff`, `HumanizePace` and `HumanizeFull`. The API renamed the option `inputPacing` to `humanize` and refuses the old name, so code built on an earlier version that sets it has its creates and connect URLs refused. The values, the default and what each value does are unchanged. A preset version published with the old name keeps working, and its config reads back with `humanize`. The option is not the `Humanize` CDP methods, which a client can call whatever it says.

Changes in how the API behaves, with the release that renames `inputPacing`, with no change to a type:

- A session created with no `Solve` is a `SolvePaid` session once the organization has made its first payment, where it was a `SolveFree` one: a challenge that needs a paid solve is solved and billed, where it was left unsolved at no charge. `Session.Solve` reports the value in force. Set `SolveFree` to keep a session from buying solves. Nothing changes for an organization whose paid solves are not unlocked, or for one with zero data retention. The same holds for `Sessions.ConnectURL`, `Screenshot`, `PDF` and `Content`.

New:

- Sessions: `SessionCreateParams.Size` (`SizeStandard`, `SizeLarge`) is the size of the machine the browser runs on, `SizeStandard` when unset: today 2 vCPUs for `SizeStandard` and 4 for `SizeLarge`, and what a size holds may change without a change to the API. An hour on `SizeLarge` is billed at twice the plan's browser hour; paused time, traffic and solves cost the same at either size. `Sessions.ConnectURL` and a preset take it too, and `Session.Size` is the size a session runs on, always set. The API refuses `SizeLarge` on the Free plan with 403 and `CodeNotInPlan`, and where it is not served with 400 and `CodeInvalidRequest`; any other value is 400 and `CodeInvalidRequest`. `Field` is `"/size"` each time. `Screenshot`, `PDF` and `Content` take `Size` at `SizeStandard` only: `SizeLarge` there, or in their preset, is refused with 400, `CodeUnsupportedCombination` and `Field` `"/size"`.

## 0.3.0

To upgrade from 0.2.0: remove every `SolveWidgets` setting and use `Solve`, with `SolveManual` where you set `SolveWidgetsOnRequest`. The API refuses `solveWidgets`, so 0.2.0 code that sets it has its creates refused.

Changes that need a change in your code:

- `SolveWidgets` is removed: the field on `SessionCreateParams`, `Session`, `ScreenshotParams`, `PDFParams` and `ContentParams`, the type, and `SolveWidgetsOnRequest` and `SolveWidgetsAuto`. The API refuses the setting. `Solve` is the one solving choice and gains `SolveManual`. Where you set `SolveWidgetsOnRequest`, set `Solve: stringbrowser.SolveManual`; where you set `SolveWidgetsAuto`, delete the line. `SolveManual` also leaves a challenge page, which `SolveWidgetsOnRequest` did not, and a solve you ask for under it is a paid one, billed, where only a paid solve clears the challenge.

- `Files.UpdateSettings` takes a `*FilesSettingsUpdateParams` in place of a `*FilesSettings`. Write `&stringbrowser.FilesSettingsUpdateParams{KeepFor: stringbrowser.KeepFor30d}`.
- These fields were a `string` and are now a named string type with constants: `TimelineEvent.Type` (`TimelineEventType`), `DeniedBy` (`DeniedBy`), `Outcome` (`ProxyRuleOutcome`) and `Status` (`ToolCallStatus`); `ConsoleEntry.Kind` (`ConsoleKind`); `UsageReport.Currency` (`Currency`); `SpendCap.Period` (`SpendCapPeriod`). A comparison with a string literal still compiles; passing the field where a `string` is wanted needs `string(...)`.
- `webhook.Unwrap` returns `*webhook.FileReady`, `*webhook.FileNotKept`, `*webhook.FileExported` and `*webhook.FileExportFailed` for the four file events, which arrived as `*webhook.Unknown` before. A handler that read them from `Unknown.Data` must switch on the new types.

Changes in how the API behaves, with the release that removes `SolveWidgets`, with no change to a type:

- A session with `SolveFree`, the default, solves a widget inside a page as it is detected, where it reported it and waited to be asked. The tab's commands wait while it is solved, for at most 25 seconds, and nothing is charged. Set `SolveManual` to keep choosing the moment.
- A session created with no `SiteWalls` on `ProxyDatacenter` or `ProxyResidential` gets `SiteWallsNewExit`, where it got `SiteWallsReport`: on a site's own bot wall its IP address can change mid-session. A session with a custom proxy, one started from a profile, and one with `SolveManual` or `SolveOff` still gets `SiteWallsReport`. Set `SiteWallsReport` to keep one IP address.

Changes in how the API behaves, as of its release of 2026-12-22, with no change to a type:

- A connected client holds off a session's idle end for as long as it stays connected, whether or not it sends anything: a CDP client or a takeover viewer, and not a watch-only viewer. `Idle` counts from when the last one goes, so a session whose client stays connected and silent runs, and bills, until its `Timeout`. Set `Timeout` to bound a program that may hang.
- On a plan whose sessions do not pause (Free), a `KeepAlive` session is served and does not pause: it runs at the active rate until its `Idle` or `Timeout` ends it, and reports no `PauseDelay`. There `Sessions.Pause` is refused with 403 and `CodeNotInPlan`, and a create that sets `PauseDelay` with 400, `CodeInvalidRequest` and `Field` `"/pauseDelay"`.

New:

- Sessions: `SessionCreateParams.ByteCap` ends a session once it has carried that many bytes through its proxy, up and down together: `ByteCap: new(int64(500_000_000))`. The session ends with `EndReasonByteCapReached`, and is not paused. `Sessions.ConnectURL` and a preset take it, `Session.ByteCap` reports it, and `Screenshot`, `PDF` and `Content` have no such setting.
- Sessions: `Proxy.State` and `Proxy.City` ask the residential proxy for a US state and for a city. Both are best effort, and `Session.Exit` says where the session is. On a create, a preset, `Screenshot`, `PDF` and `Content`, and in `Sessions.ConnectURL`.
- Sessions: `EndReasonSolveManualNotServed` is the end of a session created with `SolveManual` and a `Build` that predates it.
- Sessions: `SessionCreateParams.PauseDelay` is how long a `KeepAlive` session goes with no client before it pauses, 10s to 1h and no longer than its `Idle` or `Timeout`; 10s when unset. A client that reconnects within the delay finds the browser running, and the wait bills at the active rate. `Sessions.ConnectURL` and a preset take it too, and `Session.PauseDelay` is the delay a `KeepAlive` session runs with.
- Sessions: `SessionCreateParams.SiteWalls` (`SiteWallsReport`, `SiteWallsNewExit`) says what a session does when a site answers with its own bot wall; `RecordWindow` adds a track of the whole browser window to the recording of a session created with `Takeover`; `InputPacing` gains `InputPacingPace` and `InputPacingFull`. `Sessions.ConnectURL` takes all three (it refused `InputPacing` before), and `Screenshot`, `PDF` and `Content` take `SiteWalls`.
- Sessions: `Session.Usage` (`SessionUsage`) is what a session has used so far: `ActiveMs`, `PausedMs` and `EgressBytes` by egress class. The figures are provisional until `Final` is true.
- Sessions: `Proxy.StrictGeo` keeps a session whose exit is lost in its time zone; it ends with `EndReasonExitLost` when no exit is left there. For the datacenter and residential proxies, on a create only.
- Logs: a page of `Sessions.Logs` has `Ended`, the limit that left events out (`LogBoundEvents` or `LogBoundBytes`), and `FramesEnded`, the limit that left pictures out (`LogBoundFrames` or `LogBoundBytes`).
- Limits: `Limits.DefaultTimeout` is the `Timeout` a create runs with when it names none.
- Files: `FilesSettings.MaxKeepFor` is the longest `KeepFor` the plan allows, and `CodeNotInPlan` is the refusal for a longer one.
- Recordings: `SessionRecording.Window` is the browser window's track, and each `RecordingTab` has the `Title` of the first page it recorded.
- Files: `FilesSettings.Destination` is the bucket kept downloads are pushed to (`DestinationS3`, `DestinationAzure`), with its check's `State`. Set it with `FilesSettingsUpdateParams.Destination`, remove it with `RemoveDestination`.
- Webhooks: the `webhook` package has an event type for each of a session's download events: kept (`FileReady`), not kept (`FileNotKept`, with `NotKeptReason`), pushed to your bucket (`FileExported`) and not pushed within 24 hours (`FileExportFailed`).
- Usage: `UsageReport.IncludedSolves` (`IncludedSolves`) is the account's included standard paid solves for the current UTC month: `Month`, `Included`, `Used` and `Left`. Each started hour of a session's active time adds 5 to `Included`, `Used` counts the standard paid solves they covered, and `Left` is how many more they cover; past that a standard paid solve is charged. It is present only on plans that include standard paid solves, and nil on any other, and it does not depend on the report's window.
- Usage: `UsageReport.ToppedUp` says whether the account may use the residential proxy and paid solves; a create that asks for either without it is refused with `CodeTopUpRequired`.
- Timeline: `TimelineEvent` has `Cause` and `TimezoneMismatch` for an exit change and `Site` and `ProxyType` for a routed site, and the event types `TimelineProxyRouted` and `TimelineKeySpendCapReached`.
- Error codes: `CodeTopUpRequired`, `CodeSessionNotEnded`, `CodeSessionDataCopying`, `CodeAssertionInvalid`, `CodeAssertionNotAllowed`, `CodeInvalidOrigin`, `CodeLoginExists`, `CodeLoginRunOpen` and `CodeLoginRun`. End reason: `EndReasonLoginRunDone`. The API does not serve logins yet, so the three login codes and that end reason are not returned.
- The notes that file settings, an ended session's kept files and usage alerts were not yet served are gone: the API serves them.
- The comments on `Tier` and `TierPriority` say that `TierPriority` is not served yet and that a create that sends it gets 400 with `CodeInvalidRequest` and `Field` `"/tier"`. The comment on `SessionCreateParams.Build` says that the API accepts only the region's current build today and refuses any other with 400, `CodeInvalidRequest` and `Field` `"/build"`.
- The comments on `OS` and `OSMacOS` say that the API accepts only the operating systems it serves, that `OSMacOS` is not served in production yet, and that a refused value gets 400 with `CodeInvalidRequest` and `Field` `"/os"`.

Fixed:

- The comment on `SessionCreateParams.SolveBudget` gave 22s as the default; it is 35s. The comment on `IdleAfter` describes the idle timer as the API runs it.

- `Sessions.Create` no longer leaves a session running when the API's answer cannot be decoded: it ends the session and returns a `*CreateDecodeError` with the session's id and whether the end succeeded.
