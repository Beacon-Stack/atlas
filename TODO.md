# Atlas — TODO

Work left open on 2026-12-10. The first two sections span Atlas, Prism
and Pilot.

## Mark for removal (Atlas asks, the owning app removes)

Atlas side is on `feat/mark-for-removal` (a draft pull request, on top
of `fix/scan-ownership-pulse`), Prism side on `feat/removal-requests` in
the Prism repo, which has no pull request yet.

- [ ] **Fix the Prism side, then open its pull request** — see "From the review of 2026-12-10" below. Atlas's button does nothing useful until Prism has `POST /api/v1/removal-requests`.
- [ ] **Click through both UIs in a browser** — the path was run end to end through the APIs only (Atlas marks, a real Prism lists and removes, Atlas shows "removed"). The button in Atlas and the Review page in Prism are covered by tests, not by hand.
- [ ] **Pilot: the same feature** — table, `internal/core/removal`, the five endpoints and the Review page, copied from Prism. Branch from `origin/main`: the local Pilot checkout was on `fix/auth-hardening`, far behind. Pilot deletes through `DELETE /api/v1/episodefiles/{id}` and has a recycle bin (`recycle_bin.go`); decide whether a removed file goes there. Until this ships, Atlas answers "this version of pilot cannot take removal requests".
- [ ] **Optional: tell the person through Pulse** — nothing is sent today. Atlas calls the app directly and Prism's Review page re-reads its list every minute. The Pulse SDK's `NotifyHub` (`POST /api/v1/notifications/send`) could announce a new request.
- [ ] **Confirm the open design choices** — taken as recommended, never answered one by one: Atlas calls the app directly rather than through Pulse; an app may remove an untracked file inside its own library folders; the page is named "Review".
- [ ] **Hard links** — a duplicate member with several names (`linked_paths`) is sent as one path. The app removes that one name, which frees no space while the others remain.
- [ ] **Prism frontend tests under Node 26** — every test fails on `localStorage.clear()` because Node's own `localStorage` hides happy-dom's. They pass with `NODE_OPTIONS=--no-webstorage`. Fix in Prism's test setup or pin Node.

## From the review of 2026-12-10, not fixed

Prism, `feat/removal-requests`:

- [ ] **It departs from `plans/atlas.md`** — the plan puts removing a tracked movie file in phase 5c, after a week of previews only, with the file going to a recycle bin and an option to keep the movie's status. The branch calls `os.Remove`, and `DeleteFile` sets a movie back to "wanted" when its last file goes, so Prism may fetch it again. Decide: follow the plan, or change it.
- [ ] **The only copy can be removed** — when the copy to keep is the same file reached through a symlinked folder, `sameContent` finds one file, calls that safe, and the file is removed. Refuse when the two real paths are equal. Atlas's pages send no such pair, but the API takes one.
- [ ] **Removing a large identical copy looks like a failure** — the full comparison outlasts the server's 60-second write timeout. The file is removed and the Review page shows a dropped connection.
- [ ] **Marking a file again keeps the old request** — a file first marked "other" and then as an identical duplicate stays "other", so the two are not compared before removal.

Atlas:

- [ ] **`removal.refresh` holds its lock while it asks the apps** — with an app that hangs, each waiting request costs up to 15 seconds and every reader of the list waits behind it.
- [ ] **A failed fetch does not clear `records_held`** — after a list was held back and the app then did not answer, the next short list is accepted at once, however much later it comes.
- [ ] **`Checker.ExcludeResolved` runs outside the stall guard** — it follows the symlinks of every exclude entry on each scan; an entry on a dead network mount blocks the scanner.

## From the earlier code review, not fixed

- [ ] **A real mass deletion stays held back** — when more than a fifth of a library is really gone, every scan refuses to mark it and the library goes on saying so. Left on purpose for now; needs a way for a person to say "yes, they are gone".
- [ ] **Overlapping libraries** — one library folder inside another, or an app registered again with Pulse under a new id, fails every scan with a UNIQUE error on `files.path`. Nothing checks for it.
- [ ] **`ATLAS_SCAN_INTERVAL=0`** — not validated before `time.NewTicker`, which panics on zero. Not exercised.
- [ ] **The walk does not watch its context** — shutdown can wait for the stall timeout.
- [ ] **`/system/status` stats the media roots without a timeout** — hangs on a dead network share.
- [ ] **`collapseLinks` ignores the device number** — two files on different disks with the same inode would be taken for one.
- [ ] **Unknown `kind` on `/duplicates` answers 500** — should be 400 or 422.
- [ ] **Stale Morse comment** at `internal/db/db.go:42`.
- [ ] **Title key and the app's title** — a tracked "Doctor Who (2005)" (the app's title carries the year) and an untracked copy named "Doctor Who" with year 2005 are not grouped as duplicates. Ignore a trailing year in the app's title when building the key.

## Not reviewed

- [ ] Auth middleware in depth, the frontend beyond the pages touched, ffprobe parsing details, Docker and CI.
