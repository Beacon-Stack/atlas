# Atlas: notes for Claude Code

Atlas is the Beacon stack's library browser and maintenance app. It finds
Pilot (TV) and Prism (movies) through Pulse, asks each for its libraries,
and inventories every file in them.

The design and build order are in the workspace plan `plans/atlas.md`
(one folder up). Done so far: the skeleton, Pulse registration, the list
of libraries read from Pilot and Prism, the file scan, track details
read with ffprobe, matching of files to Pilot/Prism records, and the
Browse and file detail pages, and a duplicates report (same title,
identical files). No re-packaged-copy detection, findings or actions yet.

## Layout

Standard Beacon Go app layout, copied from Morse:

- `cmd/atlas/main.go`: entry point
- `internal/api/`: Chi + Huma v2 router, `middleware/` (auth), `v1/` handlers, `ws/` hub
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
- `internal/api/router.go`: every `/api` route goes on `protected` (or the
  huma API mounted on it), never on `r`. The only unauthenticated routes are
  `/health`, `/api/v1/auth/{status,login,logout}` and the static SPA.
- `internal/api/ws/hub.go`: has no auth of its own; relies on the router.
- `web/ui/src/lib/auth.ts`

Suite: `internal/api/router_auth_test.go` (drives the real router) and the
tests in `internal/api/middleware/`. When you add a protected surface
(endpoint, hook, stream), add it to `protectedEndpoints` in
`router_auth_test.go`. If a test fails, fix the code, not the test.

## Regression guard: config from environment

Viper's `AutomaticEnv` silently ignores an env var whose key has neither a
`SetDefault` nor a `BindEnv` in `internal/config/load.go`. When you add a
setting, add it to `Load` **and** to `TestLoadFromEnv_Critical`.

## Regression guard: Atlas does not change files

Until file actions ship (plan phase 5), nothing in Atlas writes to,
renames or removes anything under the media folders, and the library is
mounted read-only. Do not add a write, even a temp file to test
writability.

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
- A walk that finds no files, or stalls, records nothing.
- When more than a fifth of a library's known files (and at least 10) are
  not found, none is marked missing and the library shows why.
- A file not found is first marked `missing_since`; its row is removed
  only when the next scan does not find it either.
- Symlinks are not followed or recorded, and nothing under
  `media.exclude` is read.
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
- "Identical" means same size and same sampled hash. It is not proof;
  the whole files must be compared before one is ever deleted.
- The keeper is the tracked copy when there is one, whatever its quality:
  removing it would make its app fetch the title again.

Add a real file name to `nameparse_test.go` when one is parsed wrongly.

ffprobe's output differs between versions. `mediaprobe` is tested against
output recorded from real files (`testdata/`, ffprobe 6.1); add a
recording when a new kind of file is parsed wrongly. HDR10+ is reported as
HDR10: its marker is in the frames, which are not read.

`internal/core/browse` builds SQL by hand. Column names and sort
directions come only from its fixed lists; values are always parameters
(`TestList_RejectsBadInput`).

## Database access

SQLite runs on one connection (`internal/db/db.go`). Inside a transaction,
use only the transaction's queries (`q.WithTx`); a call on the plain handle
waits forever for the connection the transaction holds. Do disk and HTTP
work before the transaction begins.

## Contracts with other services

- **Pulse registration** (`internal/pulse/integration.go`): service type
  `library-manager`, capability `library_inventory`, and no `content:*`
  capability. Pulse assigns indexers to any service that declares one, and
  Hail takes such a service for Pilot or Prism.
  `TestNew_RegistersAsLibraryManager` pins the payload.
