# plex-migrate

Move a Plex library into ply: the **posters you chose in Plex**, your **watch state and resume
points**, and correct **title matches** — without re-fixing anything by hand. The media folders stay
exactly as Plex organised them; only metadata/artwork/watch-state move.

It is a standalone, cross-platform Go tool (darwin/linux/windows × amd64/arm64, `CGO_ENABLED=0`).
Build it with `make build-tools` (→ `bin/plex-migrate`), `make build-all` (web UI + server + tools),
or `go build ./tools/plex-migrate`. Intel Mac builds: `make build-tools-intel` / `make build-all-intel`
(→ `bin/plex-migrate-intel`).

## Quick start (self-contained)

Run it **on the machine that holds the Plex and ply data** (e.g. SSH into your server). With just the
two data directories it does the whole migration — no running ply server needed:

```sh
./plex-migrate-intel \
  -plex-data "$HOME/Library/Application Support/Plex Media Server" \
  -ply-data  "$HOME/Library/Application Support/ply"
```

It adds Plex's library folders to ply, scans the media, then migrates. Add `-dry-run` first to preview
the plan (and the folders it would add) without writing anything.

## How it works

1. **Configure + scan (local mode).** It opens (or creates) `ply.db`, adds Plex's library folders
   (from `section_locations`, mapped via `-path-map`) with the right `movies`/`shows` type, and scans
   the media with ply's own scanner + `ffprobe`, so the items exist.
2. **Join by exact file path.** Plex stores each file's absolute path; the scan indexes the same files.
   The tool matches Plex files to ply items by path — no fuzzy guessing. If ply sees the files at a
   different mount prefix, map it with `-path-map`.
3. **Artwork becomes sidecars.** Plex's *selected* poster/backdrop is written next to the media
   (`<base>-poster.jpg`, `poster.jpg`, `season01-poster.jpg`, `<base>-thumb.jpg`, …) and recorded in
   ply so it serves immediately. ply serves local art over TMDB and **pins it first-wins**, so a later
   metadata refresh never replaces your migrated poster. See `docs/M6-METADATA.md`.
4. **Watch state** (resume position + watched flag) goes into ply's progress table.
5. **Titles match by id.** Plex's IMDb/TMDB ids drive a manual (pinned) match via ply's metadata worker,
   which fetches fresh TMDB text. Plot/cast/genres are *not* copied — TMDB provides current ones.
   Matching needs a TMDB key (ply settings or `PLY_TMDB_KEY`); without it, artwork and watch state still
   migrate and titles are left for ply to match.

**Plex is only ever read.** DB mode opens a scratch *copy* of the database (copied locally, so a WAL
database on a network mount reads fine); API mode is read-only.

## Two ways to read Plex

| Mode | Flag | Needs | Artwork |
|---|---|---|---|
| **DB** | `-plex-data "/path/to/Plex Media Server"` | the Plex data folder (DB + `Metadata` bundles) | uploaded poster preferred, else a bundle candidate (approximate when several downloaded candidates exist) |
| **API** | `-plex-url http://host:32400 -plex-token …` | a running Plex server + token | exact selected image |

Get a token: Plex Web → any item → ⋯ → Get Info → View XML → the URL has `X-Plex-Token=…`. Pass it via
`PLEX_TOKEN` env (preferred) or `-plex-token`. It is never logged or committed.

## Two ways to write ply

| Mode | Flag | Needs |
|---|---|---|
| **Local** (default) | just `-ply-data` | the ply data dir + `ffprobe`; the tool configures, scans and writes `ply.db` in process |
| **API** | `-ply-url http://host:8420 -ply-token …` | a running ply that has already scanned the media; writes go through its API |

## Usage

```sh
# Local, self-contained (default): add folders, scan, migrate.
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data ~/.local/share/ply

# Preview first (no writes): lists the folders it would add and the migration plan.
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data ~/.local/share/ply -dry-run

# Different mount prefixes (Plex /volume1/Movies → ply /mnt/Movies):
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data /var/lib/ply \
  -path-map /volume1/Movies=/mnt/Movies -path-map /volume1/TV=/mnt/TV

# API mode against a running ply (already scanned), exact Plex artwork:
PLEX_TOKEN=… PLY_TOKEN=… ./plex-migrate -plex-url http://nas:32400 \
  -ply-data /var/lib/ply -ply-url http://nas:8420
```

### Flags

| Flag | Meaning |
|---|---|
| `-plex-data DIR` | Plex data directory (DB mode). Mutually exclusive with `-plex-url`. |
| `-plex-url URL` | Plex server root (API mode). |
| `-plex-token T` | Plex `X-Plex-Token` (or env `PLEX_TOKEN`). |
| `-account N` | Plex account id whose watch state to read (DB mode; default 1 = admin). |
| `-ply-data DIR` | **Required.** ply data directory; configured, scanned and migrated. |
| `-ply-url URL` | Drive a running ply over its API instead of the local database. |
| `-ply-token T` | ply API token (or env `PLY_TOKEN`), with `-ply-url`. |
| `-ffprobe BIN` | ffprobe binary for the local scan (default `ffprobe` on PATH). |
| `-path-map old=new` | Rewrite Plex paths to ply paths (repeatable; longest prefix wins). |
| `-dry-run` | Preview the plan without writing. **Without it, the tool performs the migration.** |
| `-force` | Overwrite existing sidecars (default: leave them). |

## Prerequisites

- **Local mode:** `ffprobe` on PATH (or `-ffprobe`); write access to the media folders (sidecars) and
  the ply data dir. The tool adds the folders and scans itself — ply need not be running.
- A **TMDB key** (ply Settings, or `PLY_TMDB_KEY`) for title matching/text. A TVDB key helps shows.
  Without a key, artwork and watch state still migrate.
- **API mode:** ply running and already scanned; reachable at `-ply-url`.

## What migrates / what doesn't

- **Migrates:** Plex library folders, selected posters & backdrops (films, shows, seasons), episode
  stills, resume points, watched flags, title matches by IMDb/TMDB id.
- **Not yet:** play counts > 1 and historical `last_viewed_at`, user ratings (ply has no user-rating
  table), custom collections, playlists, music/photos. See `docs/PLEX-MIGRATION.md` §8 and §13.
- A Plex library that already used **Local Media Assets** (sidecars next to the files) needs no art
  import — ply reads the same files; the tool skips existing sidecars.

## Folder/naming compatibility

ply indexes standard Plex naming as-is: `Movie (Year)/Movie (Year).ext`,
`Show/Season 01/Show - S01E01 - Title.ext`, `1x02`, `E02`, `Episode 2`, `Specials`/`Season 00`.
Three advanced forms are known ply parser gaps (the path join still works regardless): multi-episode
`S01E01-E02`, date-based `Show - 2020-01-01`, and anime absolute `Show - 01`. If your library uses
those, close the gap in `internal/library/nameparse.go` (see `docs/M6-METADATA.md` "Later").

## Safety

- Read-only on Plex; DB mode copies the database locally first.
- Performs the migration by default; `-dry-run` previews; `-force` overwrites sidecars.
- Sidecars written via temp file + rename (never a half-written poster).
- Idempotent: re-running skips existing sidecars and re-asserts matches/watch state.
- Secrets via env, never logged or committed.

## Layout

- `plex/` — read Plex (API + DB sources), models, guid parsing, local DB snapshot. Table-tested.
- `migrate/` — path join, plan/dry-run, sidecar naming (reuses `internal/metadata/localart.go`),
  `PlyTarget` (API `PlyClient` / in-process `LocalTarget`), local folder setup + scan. Tested against a
  fake Plex source, a fake ply API, and a real store.
- `main.go` — flags, wiring, report.

Design and the full mapping reference: [`docs/PLEX-MIGRATION.md`](../../docs/PLEX-MIGRATION.md).