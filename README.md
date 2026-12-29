# Atlas

Library browser and maintenance for the [Beacon](https://beaconstack.io)
media stack.

Atlas finds Pilot and Prism through Pulse, asks each one which libraries it
manages, and builds an inventory of every file in them: container, video,
audio and subtitle tracks, size, and whether another app tracks it. From
that it will find duplicates, files that need attention, and where the disk
space goes.

**Status: early.** Atlas lists your libraries, scans every file in them,
reads each video's tracks (resolution, codec, HDR, every audio and
subtitle track), says which files Pilot and Prism track and which they do
not, lists the titles and files you have more than once, and lets you
browse and filter it all. It does not change any file.

Atlas does not change files. The library is mounted read-only.

## Run it

```sh
docker compose -f docker/docker-compose.yml up -d
```

Edit the two host paths in `docker/docker-compose.yml` first. The web UI is
at `http://<this-host>:8888`.

The media folder must be mounted at the same path Pilot and Prism use
(usually `/data`), because they report library folders by that path.
A library folder may be a symlink. Library folders must not sit inside
one another.

## Settings

Every setting is a key in `config.yaml` (see `config.example.yaml`) or an
environment variable.

| Variable | Default | Meaning |
|---|---|---|
| `ATLAS_SERVER_PORT` | `8888` | HTTP port |
| `ATLAS_MEDIA_ROOTS` | `/data` | Atlas never looks outside these folders |
| `ATLAS_MEDIA_EXCLUDE` | none | Folders inside the roots to leave alone, such as the download folder |
| `ATLAS_SCAN_INTERVAL` | `24h` | How often every library is scanned |
| `ATLAS_SCAN_STALL_TIMEOUT` | `2m` | Give up on a folder that stays silent this long |
| `ATLAS_SCAN_PROBE_WORKERS` | `2` | Files read with ffprobe at the same time |
| `ATLAS_MEDIA_FFPROBE_PATH` | found on `$PATH` | ffprobe binary |
| `ATLAS_PULSE_URL` | none (`http://pulse:9696` in the image) | Pulse address |
| `ATLAS_PULSE_API_KEY` | none | Pulse's API key |
| `ATLAS_DATABASE_PATH` | `/config/atlas.db` | SQLite file |
| `ATLAS_AUTH_REQUIRED` | `disabled_for_local` | `enabled` makes everyone log in |
| `ADVERTISE_HOST` | hostname | The name Pulse reaches Atlas by |

API documentation is served at `/api/docs`, and metrics for Prometheus at
`/metrics` (a scraper outside the local network sends `X-Api-Key`).

## Development

```sh
make web     # build the UI into web/static
make build   # bin/atlas
make check   # lint, Go tests, type-check, frontend tests
cd web/ui && npm run dev   # Vite dev server, proxies /api to :8888
```

Needs Go 1.25+, Node 22+, and `sqlc` for `make generate`.
