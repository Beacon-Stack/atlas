# Atlas: notes for Claude Code

Atlas is the Beacon stack's library browser and maintenance app. It finds
Pilot (TV) and Prism (movies) through Pulse, asks each for its libraries,
and inventories every file in them.

The design and build order are in the workspace plan `plans/atlas.md`
(one folder up). Done so far: the skeleton, Pulse registration, the list
of libraries read from Pilot and Prism, the file scan, track details
read with ffprobe, matching of files to Pilot/Prism records, the
Browse and file detail pages, and a duplicates report (same title,
identical files), a space report (the Reports page) and a preview of
the files Pilot and Prism would rename (the Names page). Atlas removes
nothing; it shows the command to run by hand, and can ask the owning app
to review a file for removal, to rename a title's files, or to move the
clutter beside a movie to its recycle bin. The Findings page lists what
needs a look from what the scan recorded. No re-packaged-copy detection,
audit policy (languages, codecs, quality) or actions yet.

## Layout

Standard Beacon Go app layout, copied from Morse:

- `cmd/atlas/main.go`: entry point
- `internal/api/`: Chi + Huma v2 router, `middleware/` (auth), `v1/` handlers, `ws/` hub
- `internal/appmetrics/`: Atlas's own figures on `/metrics`, and the counting of requests to Pilot and Prism
- `internal/config/`: Viper config (`ATLAS_*` env vars)
- `internal/db/`: SQLite open, goose migrations (`migrations/`), sqlc queries (`queries/sqlite/`)
- `internal/pulse/`: Pulse registration (background `Manager`)
- `internal/events/`: in-process event bus
- `internal/core/sources/`: finds Pilot and Prism through Pulse, reads their libraries, checks each folder
- `internal/core/pathguard/`: is a path inside a set of folders
- `internal/core/scan/`: walks each library and keeps the `files` table in step with the disk
- `internal/core/mediaprobe/`: runs ffprobe and turns its JSON into tracks and a summary
- `internal/core/ownership/`: reads the file lists of Pilot and Prism and labels each video tracked or untracked
- `internal/core/nameparse/`: title, year, episode, cut and part from a file name; the key that groups files of one title
- `internal/core/fingerprint/`: the sampled hash of a file (size plus three 1 MiB samples)
- `internal/core/duplicates/`: title keys, duplicate groups, the suggested keeper
- `internal/core/reports/`: where the disk space goes: files and bytes by library, class, resolution, codec and so on
- `internal/core/naming/`: asks Pilot and Prism, by a dry run of their own rename, which files they would rename, and on request asks one to rename a title; renames nothing itself
- `internal/core/removal/`: asks the owning app to review a file for removal; removes nothing
- `internal/core/cleanup/`: lists the clutter beside a title (release notes, samples, archives, images) and asks the owning app to move it to its recycle bin; removes nothing
- `internal/core/findings/`: what needs a look (unreadable, empty and missing videos, records without a file, folders with clutter), worked out per request
- `internal/core/classify/`: file class from its name (video, sample, subtitle, ...) and folders a scan skips
- `internal/core/browse/`: the one hand-built SQL query, for the filtered and paged file list
- `web/ui/`: React 19 + Vite + Tailwind v4 source; `web/static/` is the build output (not committed)

The app name is the constant in `internal/version/version.go`. Port: 8888.

## Working here

- Work on a branch and merge through a pull request. Never commit to `main`.
- `gh` commands target `Beacon-Stack/atlas`.
- `make check` before pushing: lint, Go tests, type-check and frontend tests.
- The parent folder may hold a `go.work` that does not list this module:
  run Go with `GOWORK=off` there.
- SQL lives in `internal/db/migrations/` and `internal/db/queries/sqlite/`;
  run `make generate` after changing either and commit
  `internal/db/generated/` with it. Never edit the generated code.
- IDs are UUID strings; timestamps are RFC3339 UTC strings.
- Comments say what the code does and why, not how it got that way;
  history belongs in the commit message.
- `web/ui/src/shared/` is a copy of the `web-shared` repo. Change it
  there, not here.
- huma ignores embedded structs, in inputs and in answers: repeat the fields.

## Regression guard: API authentication

The auth middleware is ported from Pilot, where `Sec-Fetch-Site:
same-origin` was once treated as a credential and leaked the API key.
**Run `make test` before touching:**

- `internal/api/middleware/auth.go`, `trust.go`, `localaddr.go`
- `internal/api/router.go`: `/metrics` and every `/api` route goes on `protected` (or the
  huma API mounted on it), never on `r`. The only unauthenticated routes are
  `/health`, `/api/v1/auth/{status,login,logout}` and the static SPA.
- `internal/api/ws/hub.go`: has no auth of its own; relies on the router.
- `web/ui/src/lib/auth.ts`

Suite: `internal/api/router_auth_test.go` (drives the real router) and the
tests in `internal/api/middleware/`. When you add a protected surface
(endpoint, hook, stream), add it to `protectedEndpoints` in
`router_auth_test.go`. `TestProtectedEndpoints_ListsEveryRoute` fails
when a route in the API description is not in that list; a route outside
the description (a WebSocket, a plain chi route) is still yours to add.

What the endpoints answer (status codes, bodies, which handler a path
reaches) is in `internal/api/handlers_test.go`, driven through the same
router. Add a case there with a new endpoint. If a test fails, fix the code, not the test.

## Regression guard: config from environment

Viper's `AutomaticEnv` silently ignores an env var whose key has neither a
`SetDefault` nor a `BindEnv` in `internal/config/load.go`. When you add a
setting, add it to `Load` **and** to `TestLoadFromEnv_Critical`.

## Regression guard: Atlas does not change files

Until file actions ship (plan phase 5), nothing in Atlas writes to,
renames or removes anything under the media folders, and the library is
mounted read-only. Do not add a write, even a temp file to test
writability.

Atlas removes nothing itself, by decision: where a person may want a
file gone (the file page, a group of duplicates) it shows the command to
copy and run by hand (`web/ui/src/lib/removal.ts`). A file an app tracks
gets no command, only the advice to remove it in that app; identical
files are compared in full (`cmp`) before the `rm`; paths are quoted for
the shell (`removal.test.ts`).

A person can also mark a file for removal (`internal/core/removal`, the
button on the file page and on each extra copy of a duplicate). Atlas
then makes one request to the app that owns the library
(`POST /api/v1/removal-requests`), and that app shows the file on its
Review page, checks it again and moves it to its recycle bin only when a
person confirms there (`checking` while it moves, then `removed`). Atlas
still touches no file. A file the app does not track gets no button and
is refused without asking: the app removes only files it has a record
of. Other names of the same file (hard links) inside that app's
libraries are sent with it as `also_paths`, and the button says when a
name outside the libraries will keep the space in use
(`TestMark_SendsTheFilesOtherNames`). The lock in `removal.refresh` is never held while an app is asked
(`TestList_AppThatHangsDoesNotBlockOtherReaders`). It records a file as marked only
when the app said it took it, and an app that does not answer leaves a
waiting request as it was (`TestMark_AppThatDoesNotTakeItRecordsNothing`,
`TestList_FollowsWhatTheAppDecided`). Prism has the endpoint; Pilot does
not yet, and is told so plainly.

## Regression guard: names are listed by dry run, renamed only on request

`internal/core/naming` finds files with old-style names by calling the
apps' own rename endpoints (`POST /api/v1/movies/{id}/rename`,
`POST /api/v1/series/{id}/rename`). **Those rename every file of the
title for real unless `dry_run=true` is in the address.**

The list:

- The address is built in one place (`renameURL`). Everything but
  `Client.Rename` sends `dry_run=true` (`TestClient_EveryRequestIsADryRun`).
- An answer that does not say `"dry_run": true` fails the round at once
  and no further title is asked
  (`TestClient_AnswerThatIsNotADryRunStopsTheRound`).
- The list is all or nothing per source, and a source that could not be
  asked keeps its previous list with the reason
  (`TestRefresh_AppThatCannotBeAskedKeepsThePreviousList`). A source
  whose file list was never read is not asked: asking about no titles
  would read as "every name is right".
- Only tracked files can be in the list. An untracked video has no name
  in any app, and Atlas does not make one up.
- A new name that a file already has, or that two files would get, is
  shown as taken: the apps do not overwrite
  (`TestList_SaysWhenTheNewNameIsTaken`). When the file holding the name
  is another file of the same title in the same app, the listed file is
  a second copy (`duplicate_of`): the row says Duplicate and offers no
  rename, only the way to the two files. Subtitle files beside a video
  that the app did not say it would move are counted (`left_behind`).

Renaming (`Service.Rename`, `POST /api/v1/files/{id}/rename`, the button
on the Names page) is the one request in Atlas that leads to a changed
file, and the app makes the change, as with removal. Atlas still writes
nothing under the media folders.

- The file page has the same button (`RenameInApp`), for a file that
  is in the list. It says "already has the name" only when the app was
  asked without error and the whole list was read.
- It runs only when a person asks, for one title. `Service.Rename` is
  the only caller of `Client.Rename`. Do not call it from a scan, a
  schedule or a loop over titles.
- The apps rename by title, not by file: every file of the title in the
  list goes with the one asked for, and the page says so before asking.
- The app is asked again for a dry run first. When its answer is not
  exactly what the list shows, the list is corrected and nothing is
  renamed (`TestRename_NothingIsRenamedWhenTheListIsNoLongerTrue`).
- A file that is not in the list, that the last scan did not find, or
  whose app cannot be reached is refused without a rename request
  (`TestRename_RefusedWithoutAskingForARename`).
- Both apps answer a rename that stopped part-way with an error and no
  list of what they did. Atlas then records no new name, asks what is
  left, says some files may have been renamed, and starts a scan
  (`TestRename_AppThatStopsPartWay`).
- After a complete rename each file's row takes the new path (same id,
  nothing read again), so the next scan does not see a large series as
  a mass disappearance. Only a move inside one library, to a path with
  no row, is recorded (`TestRename_RecordsOnlyMovesItCanPlace`).
- Prism can rename the file's name, the movie's folder, or both
  (`scope`). The list asks it for both; an app counts as having scopes
  only when its answer names the scope (`Proposal.Scoped`), so a Prism
  from before scopes, and Pilot, get no choice. The three choices on a
  row are worked out from the one listed path (`choices`, `scoped`).
- A choice is checked against a fresh dry run for that same scope, and
  the answer must name the scope: an app that ignores it would rename
  something else than was chosen (`TestRename_ScopeRefusals`).
- A folder the app renamed as a whole takes every row below it along,
  subtitles and artwork included (`moveFolderRowsSQL`,
  `TestRename_ByScope`). After a rename of only the file or only the
  folder, the app is asked what is left and the title stays listed.

## Regression guard: clutter is removed by the app, and only what is listed

The rename dialog also lists the clutter in the title's folder, each
file with a checkbox (`RenameDialog`, `useRenameFlow`), and the file
page offers the same as "Clean up folder" when there is nothing to
rename. Atlas names the files; the app moves them to its recycle bin
(`POST /api/v1/movies/{id}/cleanup` in Prism). Atlas still touches no
file.

- What counts as clutter is `classify.JunkKind` alone: text and
  leftovers, sample clips, archive parts, images. A subtitle, an extra,
  a video, a file an app tracks, a file the last scan did not find and
  a file of a kind not listed are never offered (`TestJunkKind`,
  `TestCandidates_ListsOnlyClutterInTheTitlesFolder`). Widen the list
  with care: everything in it is ticked by default.
- Only a movie its app tracks, lying directly in a folder directly in
  the library, with no other title's file below it, has a list;
  otherwise `why_not` says so
  (`TestCandidates_SaysWhyThereIsNothingToCleanUp`).
- `Service.Remove` sends only files that are in the list at that
  moment. One that is not refuses the request without asking the app
  (`TestRemove_RefusedWithoutAskingTheApp`).
- Prism checks every file again and refuses the whole request when one
  fails. Do not rely on that alone, and do not drop Atlas's own checks
  because of it.
- Rows are dropped only for paths that were asked for and that the app
  says it removed (`TestRemove_DropsOnlyWhatTheAppRemoved`). An answer
  that got lost drops none and starts a scan.
- The page removes first, then renames: the files are named by the
  paths they have now. A removal that fails stops before the rename.
- It runs only when a person agrees to the list. Do not call
  `Service.Remove` from a scan, a schedule or a loop over titles.
- Pilot has no clean-up request, so a series has no list.

When actions do ship, a file Pilot or Prism tracks is changed only by
asking that app; Atlas acts directly only on files no app tracks, and
never on anything under `media.exclude`.

## Regression guard: what Atlas knows is not dropped on a bad answer

A sync in `internal/core/sources` never deletes a library. An unmounted
share and a briefly stopped app both look like "everything is gone", and a
library can lose its owner for reasons unrelated to its files.

- A source that does not answer keeps its libraries, unmarked.
- A library no app claims (its owner stopped listing it, or left Pulse) is
  marked `owner_missing_since` and shown as needing attention. Only a
  person removes it (`Remove`) or keeps it (`Keep`), and neither is allowed
  while the library still has an owner.
- An empty library folder is "maybe not mounted", never ready.

**Run `make test` before touching `internal/core/sources/`**:
`TestSync_SourceThatDoesNotAnswerKeepsItsLibraries`,
`TestSync_LibraryWithoutAnOwnerIsMarkedNotRemoved`, `TestChecker`.

## Regression guard: a scan that could not see the disk records nothing as gone

A share that is not mounted, or stops answering half-way, looks exactly
like a library whose files were all deleted. In `internal/core/scan`:

- A library is walked only if its folder checks out as ok at that moment.
- A walk that finds no files, or stalls, records nothing
  (`TestScan_WalkThatStallsRecordsNothing`; `walkDir` in `walk.go` is
  there so that test can make the disk hang).
- When more than a fifth of a library's known files (and at least 10) are
  not found, none is marked missing and the library shows why
  (`TestScan_MassDisappearanceBoundaries` pins where that begins).
- A file not found is first marked `missing_since`; its row is removed
  only when the next scan does not find it either.
- Symlinks are not followed or recorded, and nothing under
  `media.exclude` is read. A library folder is often itself a symlink (a
  short name for a network share) and is walked at its real path, so a
  folder is left out when either its real path or its path as the apps
  name it is excluded
  (`TestScan_ExcludeHoldsWhenTheLibraryFolderIsASymlink`).
- A folder that cannot be listed, or holds a file that cannot be
  examined, is left out and recorded in `unreadable_folders`, which the
  Libraries page shows in a section of its own. Rows for files beneath it
  are not touched: not marked missing, not removed
  (`TestScan_UnreadableFolderIsReportedAndItsFilesAreKept`).
- A mass disappearance that is real (a person deleted a large part of a
  library) is held back on every scan, and the library goes on saying so.
  Nothing clears it yet; that is known and left for later.
- Whole-disc copies are left out: `BDMV`, `CERTIFICATE`, `VIDEO_TS` and
  `AUDIO_TS` folders, and `.iso`/`.img` files (`classify.SkipDir`,
  `SkipFile`). When the leave-out rules grow, rows they now cover are
  dropped at once and do not count as a disappearance
  (`TestScan_DiscCopiesAreLeftOutAndOldRowsDropped`).

- The track-details stage (`probe.go`) records a file as unreadable only
  while the library folder still checks out and the file still exists. A
  share that goes offline makes every file unreadable; none may be marked
  (`TestProbe_ShareGoingOfflineRecordsNoFailures`).

**Run `make test` before touching `internal/core/scan/`**:
`TestScan_MissingIsTwoSteps`, `TestScan_MassDisappearanceMarksNothing`,
`TestScan_UnreachableOrEmptyLibraryMarksNothing`,
`TestScan_FolderInsideTheExcludeListIsNeverRead`.

## Regression guard: "the app did not answer" is not "the app tracks nothing"

`internal/core/ownership` labels a video `untracked` when its owning app
has no record with that exact path. Later phases let Atlas act directly
on untracked files, so a wrong `untracked` is dangerous.

- A file list is all or nothing: one failed request fails the fetch
  (`TestClient_AnyFailureFailsTheWholeList`).
- A source whose list was not read keeps its previous list and its files
  keep their state (`TestSync_FailedFetchKeepsThePreviousState`,
  `TestSync_PulseDownOrAppUnregisteredKeepsThePreviousState`).
- The list and the labels change in one transaction.
- A title list is refused when it changed while its pages were read (the
  total moved, or a title came twice or was missed):
  `TestClient_ListThatChangedWhileReadIsRefused`.
- Every series is asked for its files. Pilot's `episode_file_count` is
  not used to skip one.
- A list that would leave fewer than half of a source's tracked files
  tracked (when it had at least 10) is held back once, and accepted when
  the next fetch says the same (`sources.records_held`,
  `TestSync_SuddenDropIsHeldBackOnce`, `TestSync_SuddenDropBoundaries`).
  An app answering from a reset database looks like this.

Matching is by exact path, which works because every app mounts the media
at the same path. The fetch uses the apps' per-title endpoints (one
request per movie, several per series); a bulk endpoint in Pilot and Prism
is planned.

## Duplicates: what must not be reported

A false duplicate invites deleting something that is not a copy. In
`internal/core/duplicates` and `nameparse`:

- Several names of one file (hardlinks) are one member, never a group.
- The parts of a split film (CD1, CD2), different cuts, remakes with
  another year, samples, and files the last scan did not find are not
  grouped (`TestList_SameTitle`, `TestKey`).
- A movie without a year, or anything without a title, gets no key.
- An episode's key has no year (many names lack it), so two series with
  one name share keys. `duplicates.splitRemakes` divides such a group by
  year, and a file of unknown year is left out of it
  (`TestList_RemakesOfASeriesAreNotGrouped`).
- "Identical" means same size and same sampled hash. It is not proof;
  the whole files must be compared before one is ever deleted.
- The keeper is the tracked copy when there is one, whatever its quality:
  removing it would make its app fetch the title again.

Add a real file name to `nameparse_test.go` when one is parsed wrongly.

`classify` calls a video an extra or a sample only on narrow evidence,
because titles carry those words ("Extras", "Trailer Park Boys", "The
Sample"). When its rules change, the next scan corrects the class of
existing rows without reading the files again.

ffprobe's output differs between versions. `mediaprobe` is tested against
output recorded from real files (`testdata/`, ffprobe 6.1); add a
recording when a new kind of file is parsed wrongly. HDR10+ is reported as
HDR10: its marker is in the frames, which are not read.

`internal/core/browse` builds SQL by hand. Column names and sort
directions come only from its fixed lists; values are always parameters
(`TestList_RejectsBadInput`).

## Only video files are shown

Atlas scans every file but shows only video files (class `video`,
`sample`, `extra`): the file list never returns another class
(`browse.List`, `TestList_FiltersAndTotals`), the space report does not
count one (`ListFilesForSpaceReport`), and the Libraries page says only
videos. Subtitle, image, metadata and other rows stay in `files`
because renames and removals need them (`left_behind`, `also_paths`).
Do not stop scanning them to hide them.

## Findings: what must not be reported

`internal/core/findings` reads the database and stores nothing. A wrong
finding sends a person to fix something that is fine.

- A file no app tracks is not a finding (decided 2026-12-09).
- Only video files are findings by their own row: a missing subtitle or
  an empty text file is not (`TestList_FindsWhatTheRowsSay`). A video
  not read yet is not "unreadable".
- "Tracked, but not on disk" is said only for a library scanned without
  an error whose app's file list was read without one. Otherwise the
  app is named in `unsure`: a share that is away would list every title
  as lost (`TestList_RecordWithoutFileOnlyWhenSure`).
- Leftovers are counted by `classify.JunkKind`, the same rule as the
  clean-up, per folder directly in a library. The file to open is a
  tracked video lying directly in that folder, because that is where a
  clean-up can be asked (`TestList_LeftoversPerFolder`).

## The space report counts a file once

`internal/core/reports` reads every file row and adds them up in Go (one
query that did it all in SQL took seconds on 200,000 files). Files the
last scan did not find are left out. Several names of one file (hard
links) hold its bytes once, so only the name that sorts first is
counted, and the page says how many names were left out
(`TestSpaceReport_HardLinksAreCountedOnce`). A video that was not read
is listed as not known, never guessed. `files.atmos` means some track
has Atmos, so the report calls the main track Atmos only when its codec
can carry it (TrueHD, E-AC-3).

The bars on the Reports page link to Browse, which starts from the
filters in its address (`library_id`, `class`, `resolution`,
`video_codec`, `hdr`, `owner`).

## Libraries are assumed not to overlap

`files.path` is unique across all libraries, so one library folder must
not sit inside another, and two libraries must not share a folder. When
they do, the second one fails every scan with a UNIQUE error on
`files.path`. The same happens if Pulse gives an app a new service id
(the app was removed from Pulse and registered again): its libraries
arrive as new ones beside the old, until a person removes the old ones.
Nothing checks for this yet.

## Metrics

`GET /metrics` serves Prometheus text, behind the same auth as the API
(`TestMetrics_NeedsTheSameAccessAsTheAPI`). `beacon_*`, `go_*` and
`process_*` come from `pulse/pkg/metrics` and are the same in every app;
the `atlas_*` figures are Atlas's own.

- Figures read when asked for are in `internal/appmetrics/appmetrics.go`,
  from the database and the services' memory. Never look at the media
  folders there.
- Figures counted as things happen live where they happen, behind an
  `Instrument(reg)` that does nothing until it is called: `scan/metrics.go`,
  `naming`, `removal`, `cleanup`.
- `appmetrics.Calls` counts the requests to Pilot and Prism. It is also
  the `Discoverer` the services get, because that is how it knows which
  address is which app. A new client needs `SetTransport` in `main`.
- Figures that read every file row (files, space, findings, duplicates)
  are worked out at most every five minutes, with the code of the pages
  that show them. The database has one connection.
- A label is one of a small fixed set, or the name or id of a library or
  app. Never a file name, path, title, address or key. Library and app
  names can repeat, so a figure read per library or app carries the id
  too. `app` is taken: the shared package puts it on every figure.
- A file no app tracks is a count (`tracked_by="none"`), not a problem:
  no name or help text may call it one.

Add a line to `TestMetrics_AtlasFigures` with a new figure.

## Database access

SQLite runs on one connection (`internal/db/db.go`). Inside a transaction,
use only the transaction's queries (`q.WithTx`); a call on the plain handle
waits forever for the connection the transaction holds. Do disk and HTTP
work before the transaction begins.

## Contracts with other services

- **Pulse being down at startup** is not final. `pulse.Manager` goes on
  trying to register until it succeeds or is closed, and `main` then
  syncs the libraries and wakes the scanner at once
  (`TestManager_KeepsTryingUntilPulseAnswers`). Atlas has no libraries
  without Pulse, so "run standalone" (Morse's behaviour) is not enough.

- **Pulse registration** (`internal/pulse/integration.go`): service type
  `library-manager`, capability `library_inventory`, and no `content:*`
  capability. Pulse assigns indexers to any service that declares one, and
  Hail takes such a service for Pilot or Prism.
  `TestNew_RegistersAsLibraryManager` pins the payload.

- **Finding Pilot and Prism** (`pulse.Manager.MediaManagers`): services of
  type `media-manager`; `content:tv` is Pilot's kind, `content:movies`
  Prism's, and one without an address or a key is left out
  (`TestManager_MediaManagers`).
