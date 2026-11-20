# plex-migrate

Move a Plex library into ply: the **posters you chose in Plex**, your **watch state and resume
points**, and correct **title matches** — without re-fixing anything by hand. The media folders stay
exactly as Plex organised them, and **nothing is written into them**: artwork goes to ply's data folder.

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

It adds Plex's library folders to ply and scans the media, saying which folders it adds and how far the
scan is (folders read, then files probed). Then it shows the plan and asks `Apply this migration? [y/N]`
before it migrates anything, with a progress line while it applies; `-yes` applies without asking. Add
`-dry-run` to preview the plan (and the folders it would add) without writing anything, not even the folders.

## How it works

1. **Configure + scan (local mode).** It opens (or creates) `ply.db`, adds Plex's library folders
   (from `section_locations`, mapped via `-path-map`) with the right `movies`/`shows` type, and scans
   the media with ply's own scanner + `ffprobe`, so the items exist.
2. **Join by exact file path.** Plex stores each file's absolute path; the scan indexes the same files.
   The tool matches Plex files to ply items by path — no fuzzy guessing. If ply sees the files at a
   different mount prefix, map it with `-path-map`.
3. **Titles match by id.** Plex's TVDB/TMDB/IMDb ids drive a manual (pinned) match via ply's metadata
   worker, which fetches fresh text (a show tries its TVDB id first: ply's shows come from TVDB). Plot/
   cast/genres are *not* copied. Matching needs a key (ply settings, `PLY_TMDB_KEY`, `PLY_TVDB_KEY`).
4. **Artwork moves into ply's data folder.** Plex's *selected* poster and backdrop (films, shows), season
   posters and episode stills are copied to `<ply data>/images/plex/` (named by their content) and pinned
   in the matched title, over TMDB's/TVDB's: a later refresh never replaces them, and ply serves them
   from its data folder with long caching (sidecars on the media disks would be read at every view). A
   title ply has not matched has nowhere to pin its art yet: it is skipped and reported, and a later run
   picks it up. See `docs/M6-METADATA.md`, Images.
5. **Watch state** (resume position + watched flag) goes into ply's progress table.

**Plex is only ever read.** DB mode opens a scratch *copy* of the database (copied locally, so a WAL
database on a network mount reads fine); API mode is read-only.

## Two ways to read Plex

| Mode | Flag | Needs | Artwork |
|---|---|---|---|
| **DB** | `-plex-data "/path/to/Plex Media Server"` | the Plex data folder (DB + `Metadata`/`Media` bundles) | exact selected image (the file its `user_thumb_url` names) |
| **API** | `-plex-url http://host:32400 -plex-token …` | a running Plex server + token | exact selected image |

Get a token: Plex Web → any item → ⋯ → Get Info → View XML → the URL has `X-Plex-Token=…`. Pass it via
`PLEX_TOKEN` env (preferred) or `-plex-token`. It is never logged or committed.

## Two ways to write ply

| Mode | Flag | Needs |
|---|---|---|
| **Local** (default) | just `-ply-data` | the ply data dir + `ffprobe`; the tool configures, scans and writes `ply.db` in process |
| **API** | `-ply-url http://host:8420 -ply-token …` | a running ply that has already scanned the media; matches and watch state go through its API (no artwork: that needs the local mode) |

## Usage

```sh
# Local, self-contained (default): add folders, scan, show the plan, ask, migrate.
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data ~/.local/share/ply

# Preview first (no writes): lists the folders it would add and the migration plan.
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data ~/.local/share/ply -dry-run

# Different mount prefixes (Plex /volume1/Movies → ply /mnt/Movies):
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data /var/lib/ply \
  -path-map /volume1/Movies=/mnt/Movies -path-map /volume1/TV=/mnt/TV

# API mode against a running ply (already scanned): matches + watch state, Plex API source:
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
| `-dry-run` | Preview the plan without writing. Without it, the tool adds and scans the folders, then asks before it migrates. |
| `-yes` | Apply the plan without asking (for scripts). Without it, an answer other than `y`/`yes`, or no answer, migrates nothing. |
| `-no-match` | Do not match the titles: no TMDB/TVDB key is needed, and the rest (watch state, the art of titles ply has matched) migrates. |
| `-audit` | Read-only: list what of Plex's ply does not have yet (see below). |

### Audit

```sh
./plex-migrate -plex-data "/path/to/Plex Media Server" -ply-data ~/.local/share/ply -audit > audit.txt
```

It builds the same plan as a migration, then checks each step against a copy of ply's database (nothing
is written; ply may be running): each title matched to the one Plex's ids name, Plex's chosen pictures
pinned in their slots, the watched flags and resume points (within 5 s). It prints how many of each were
checked, are missing and are kept, then every gap grouped by reason (`not matched in ply`, `matched to
another title in ply: …`, `ply shows another picture, not Plex's`, `watched in Plex, not in ply`, …),
and the Plex files ply has no item for. A title ply could not match (one it named from the file or its NFO,
with no TMDB or TVDB id) counts as not matched; the art of a title listed there is counted, not listed
again: it comes over with its match. **Missing** is what a run without `-audit` brings over. **Kept** is what a
run leaves as ply has it: a title matched or unmatched by hand in ply, a resume point from a play in ply
since Plex's last view, a picture Plex cannot give (its bundle file is gone), a season or episode the
matched title does not have.

## Prerequisites

- **Local mode:** `ffprobe` on PATH (or `-ffprobe`); write access to the ply data dir (the media folders
  are only read). The tool adds the folders and scans itself — ply need not be running (stop it first).
  It runs `ffprobe -version` first and stops, changing nothing, if ffprobe is missing or cannot start.
- A **TMDB key** (ply Settings, or `PLY_TMDB_KEY`) for title matching/text; a TVDB key for shows. The tool
  finds them where ply does: `PLY_TMDB_KEY`, `PLY_TVDB_KEY`, `PLY_TVDB_PIN`, then ply's Settings, then the
  keys built into the binary. **The keys are tested first**, the way the Test button of ply's Settings
  does, before any folder is added: TMDB's for the films; for a show, the provider of its first id (TVDB,
  TMDB, IMDb) that has a key, so a show whose only id is TVDB's (Plex's old TheTVDB agent) needs TVDB's.
  A key that is missing or refused, a provider out of reach, or lookups switched off stops the tool there,
  saying which, for how many titles, and how to fix it. `-no-match` goes on without matching: watch state
  and the art of titles ply has matched still migrate; the rest waits for a run once they are matched. A
  key refused later, mid-run, stops it at that match too.
- **API mode:** ply running and already scanned; reachable at `-ply-url`.

## What migrates / what doesn't

- **Migrates:** Plex library folders, selected posters & backdrops (films, shows), season posters,
  episode stills, resume points, watched flags, title matches by TVDB/TMDB/IMDb id.
- **Not yet:** play counts > 1 and historical `last_viewed_at`, user ratings (ply has no user-rating
  table), custom collections, playlists, music/photos. See `docs/PLEX-MIGRATION.md` §8 and §13.
- A Plex library that already used **Local Media Assets** (sidecars next to the files) needs no art
  import — ply reads the same files and shows them over any other picture; the tool skips those slots.

## Folder/naming compatibility

ply indexes standard Plex naming as-is: `Movie (Year)/Movie (Year).ext`,
`Show/Season 01/Show - S01E01 - Title.ext`, `1x02`, `E02`, `Episode 2`, `Specials`/`Season 00`.
Three advanced forms are known ply parser gaps (the path join still works regardless): multi-episode
`S01E01-E02`, date-based `Show - 2020-01-01`, and anime absolute `Show - 01`. If your library uses
those, close the gap in `internal/library/nameparse.go` (see `docs/M6-METADATA.md` "Later").

## Safety

- Read-only on Plex; DB mode copies the database locally first.
- Asks before it migrates (`-yes` skips the question); `-dry-run` previews and writes nothing. Saying no
  leaves the folders added and scanned in ply, and nothing else changed.
- Never writes into the media folders. Images go to ply's data folder via temp file + rename (never a
  half-written poster), named by their content.
- A run again does only what is missing: before the prompt it checks each step against ply, as `-audit`
  does, and skips what ply already has ("already in ply") and what it keeps (a match made by hand in ply,
  a resume point played in ply since). So it brings over the art of titles matched since, and never undoes
  what was done in ply. An image already there is not written again.
- The watched flag goes in before the resume point (marking a file watched resets ply's position), so a
  file Plex has watched and part-way through again keeps both. A resume point under 30 s of a file not
  watched is skipped: ply keeps none that early.
- Secrets via env, never logged or committed.

## Layout

- `plex/` — read Plex (API + DB sources), models, guid parsing, local DB snapshot. Table-tested.
- `migrate/` — path join, plan/dry-run (finds existing sidecars with `internal/metadata/localart.go`),
  `PlyTarget` (API `PlyClient` / in-process `LocalTarget`, which imports art with
  `metadata.ImportPlexImage` and pins it), local folder setup + scan. Tested against a fake Plex source,
  a fake ply API, and a real store.
- `main.go` — flags, wiring, report.

Design and the full mapping reference: [`docs/PLEX-MIGRATION.md`](../../docs/PLEX-MIGRATION.md).