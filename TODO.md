# Atlas — TODO

Work left open on 2026-12-13. The first two sections span Atlas, Prism
and Pilot.

## Mark for removal (Atlas asks, the owning app removes)

Atlas side is on `feat/mark-for-removal` (atlas #9, a draft), Prism side
on `feat/removal-requests` (prism #65, a draft). Decided 2026-12-13: the
file goes to the owning app's recycle bin, the title keeps its status,
the app keeps a record to restore or grab again from, an untracked file
is not removed this way, Atlas calls the apps directly, and the page is
named "Review".

- [ ] **Merge order** — prism #65 first, then atlas #9.
- [ ] **Prism can still fetch a movie again after its only file is removed** — keeping the status does not stop it: the RSS sync takes any monitored movie with no file, by its availability setting. Not changed in prism #65.

- [ ] **Click through both UIs in a browser** — the path was run end to end through the APIs only (Atlas marks, a real Prism lists and removes, Atlas shows "removed"). The button in Atlas and the Review page in Prism are covered by tests, not by hand.
- [ ] **Pilot: the same feature** — table, `internal/core/removal`, the five endpoints and the Review page, copied from Prism. Branch from `origin/main`: the local Pilot checkout was on `fix/auth-hardening`, far behind. Pilot deletes through `DELETE /api/v1/episodefiles/{id}` and has a recycle bin (`recycle_bin.go`); a removed file goes there (decided 2026-12-13). After Prism's is merged. Until this ships, Atlas answers "this version of pilot cannot take removal requests".
- [ ] **Hard links (not decided)** — a duplicate member with several names (`linked_paths`) is sent as one path. The app removes that one name, which frees no space while the others remain.

## From the review of 2026-12-10, not fixed

Atlas:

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
