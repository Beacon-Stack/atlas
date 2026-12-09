# Atlas — TODO

Work left open on 2026-12-09. The first section spans Atlas, Prism and
Pilot.

## Mark for removal (Atlas asks, the owning app removes)

Atlas side is on `fix/exclude-symlink-unreadable-folders`, Prism side on
`feat/removal-requests` in the Prism repo. Both are pushed; neither has
a pull request yet.

- [ ] **Open the pull requests** — Prism first: Atlas's button does nothing useful until Prism has `POST /api/v1/removal-requests`.
- [ ] **Click through both UIs in a browser** — the path was run end to end through the APIs only (Atlas marks, a real Prism lists and removes, Atlas shows "removed"). The button in Atlas and the Review page in Prism are covered by tests, not by hand.
- [ ] **Pilot: the same feature** — table, `internal/core/removal`, the five endpoints and the Review page, copied from Prism. Branch from `origin/main`: the local Pilot checkout was on `fix/auth-hardening`, far behind. Pilot deletes through `DELETE /api/v1/episodefiles/{id}` and has a recycle bin (`recycle_bin.go`); decide whether a removed file goes there. Until this ships, Atlas answers "this version of pilot cannot take removal requests".
- [ ] **Optional: tell the person through Pulse** — nothing is sent today. Atlas calls the app directly and Prism's Review page re-reads its list every minute. The Pulse SDK's `NotifyHub` (`POST /api/v1/notifications/send`) could announce a new request.
- [ ] **Confirm the open design choices** — taken as recommended, never answered one by one: Atlas calls the app directly rather than through Pulse; an app may remove an untracked file inside its own library folders; the page is named "Review".
- [ ] **Hard links** — a duplicate member with several names (`linked_paths`) is sent as one path. The app removes that one name, which frees no space while the others remain.
- [ ] **Prism frontend tests under Node 26** — every test fails on `localStorage.clear()` because Node's own `localStorage` hides happy-dom's. They pass with `NODE_OPTIONS=--no-webstorage`. Fix in Prism's test setup or pin Node.

## From the code review, not fixed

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

- [ ] The plan `plans/atlas.md`: it was not on the machine the review ran on.
- [ ] Auth middleware in depth, the frontend beyond the pages touched, ffprobe parsing details, Docker and CI.
