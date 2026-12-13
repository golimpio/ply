# Plex → ply migration — implementation spec

**Audience:** the agent working on this. It is implemented as the standalone tool
`tools/plex-migrate/` (see its README); this doc remains the design and mapping reference. Read it
fully before changing anything; it assumes the pinned-artwork contract landed in commit `0d9a8dc`
(`docs/M6-METADATA.md`, "## Images"). Where a Plex detail is version-dependent, this doc says
*verify* — introspect the live server/DB rather than hardcoding an assumption.

**Goal:** move a person's Plex library into ply so that, after the cutover, ply shows the same
films and series with the **posters they chose in Plex**, their **watch state and resume points**,
and correct metadata — without them re-fixing anything by hand.

**Non-goals (first cut):** music, photos, live TV/DVR, Plex playlists,
Plex labels/collections beyond what TMDB gives (see "What does not map"). These are later phases.
Plex "Extras" (`docs/M14-EXTRAS.md`) and trailers (`docs/M13-TRAILERS.md`) need no migration: ply reads those
files from disk.

---

## 1. The three ideas that make this safe

1. **Join files by path, not by fuzzy title match.** Plex stores the absolute path of every media
   file (`media_parts.file`, or `Media[].Part[].file` in the API). ply indexes the same files
   (`items.path`, UNIQUE). The file→item link is exact; no guessing. Title matching is only needed
   to attach *metadata* (TMDB id), and Plex already carries the external ids.
2. **Artwork moves into ply's data folder, pinned.** Copy Plex's *selected* poster/backdrop, season
   poster and episode still into `<data>/images/plex/<sha256>.<ext>` (as Plex keeps its own in its data
   folder) and pin the `plex:/` ref in the matched title's slot, over the provider's. ply **pins artwork
   first-wins**, so a later refresh never replaces the migrated picture, and serves the data folder with
   long caching. Nothing is written next to the media: those folders are on slow disks, and a sidecar is
   read from them at every view (`docs/M6-METADATA.md`, Images).
3. **Let ply fetch the text fresh.** Do not copy Plex's plot/cast/genres verbatim. Match the title by
   its IMDb/TMDB/TVDB id (Plex `Guid`), let ply's metadata worker fetch current TMDB text, and only
   import what TMDB cannot give: the chosen artwork, watch state, resume points, play counts.

Consequence: a Plex library that already used **Local Media Assets** (sidecar `poster.jpg` etc.)
needs *no artwork import at all* — ply reads the same files, and shows a sidecar over any other
picture. The tool skips the slots that have one.

---

## 2. Prerequisites

- ply has scanned the **same media folders** Plex uses (add them as roots, `POST /api/scan`, wait for
  `GET /api/scan` `running:false`). The migration joins on `items.path`, so the files must be indexed.
- A TMDB key is set in ply (`PATCH /api/settings {tmdbKey}` or `-tmdb-key`/`PLY_TMDB_KEY`), online
  lookups on, so matched titles get text; a TVDB key too for the shows whose only id is TVDB's. The tool
  tests the keys before it does anything (`migrate.CheckKeys`); without them it migrates only with
  `-no-match` (watch state, and the art of titles ply has matched).
- One of (these only describe how the tool reads **Plex**; ply's web UI and apps use ply's API either way):
  - **DB mode** (`-plex-data`, the default): a **copy** of Plex's SQLite DB + the `Metadata` bundle tree,
    read from Plex's data folder (offline; Plex need not be running). The tool usually runs on the same
    machine as Plex. Faster for huge libraries; more version-sensitive. **Never open the live DB
    read-write; copy it first.**
  - **API mode** (`-plex-url`/`-plex-token`): a running Plex Media Server + an `X-Plex-Token` (see §4),
    for when Plex runs on another machine. Version-stable; returns the *selected* art and external ids
    directly.
- Artwork needs the title **matched** (its slot is the title's): a key for the provider, and the local
  mode (it writes ply's data folder). A title ply cannot match yet keeps the provider's art; a run once it
  is matched imports Plex's.

---

## 3. Plex data model (DB mode reference)

Data directory (verify on the actual host):

| Platform | Plex data dir |
|---|---|
| macOS | `~/Library/Application Support/Plex Media Server/` |
| Linux | `/var/lib/plexmediaserver/Library/Application Support/Plex Media Server/` |
| Windows | `%LOCALAPPDATA%\Plex Media Server\` |
| Docker | `/config` (mapped volume) |

- DB: `<data>/Plug-in Support/Databases/com.plexapp.plugins.library.db` (SQLite, WAL). **Copy it**
  (and `-wal`/`-shm` if present, or checkpoint) to a scratch path and open the copy read-only.
- Artwork bundles: `<data>/Metadata/Movies/…` and `<data>/Metadata/TV Shows/…`.
- Resized cache (ignore for migration): `<data>/Cache/PhotoTranscoder/`.

Key tables (confirm columns with `PRAGMA table_info(<table>)` on the copy — they drift between versions):

- `library_sections(id, name, agent, language, …)` — one row per library. Type/agent tells movie vs show.
- `section_locations(library_section_id, root_path)` — the folders a library scans. Map these to ply roots.
- `metadata_items(id, library_section_id, parent_id, "index", type, guid, hash, title, year,
  originally_available_at, summary, rating, audience_rating, thumb_url, art_url, user_thumb_url,
  user_art_url, user_fields, added_at, …)` — the core. `id` is the API `ratingKey`.
  - `type`: **1 = movie, 2 = show, 3 = season, 4 = episode** (8/9/10 = artist/album/track — out of scope).
    Collections/playlists have other type values that vary; **use the API for collections** (§4) rather
    than guessing a type number.
  - Hierarchy: show (2) ← season (3, `parent_id`=show, `index`=season number) ← episode (4,
    `parent_id`=season, `index`=episode number). Specials are season `index` 0.
  - `guid`: the agent id (see §5). `hash`: SHA-1 used for the bundle name — **read this column**, do not
    recompute from `guid` (the `?lang=` suffix and newline make recomputation error-prone).
  - `user_thumb_url` / `user_art_url`: the **selected** poster/backdrop (what the user picked). Empty →
    fall back to `thumb_url` / `art_url` (the agent's default).
  - `user_fields`: locked-field flags; a locked poster (custom pick) is recorded here. Useful to know an
    item has a deliberate custom poster, but `user_thumb_url` already gives the selection.
- `media_items(id, metadata_item_id, …)` → `media_parts(id, media_item_id, file, …)` — **`file` is the
  absolute media path**. Join `metadata_items.id → media_items.metadata_item_id → media_parts.file`.
  One metadata item can have several parts (multi-version); ply models versions as separate items of one
  title.
- `metadata_item_settings(account_id, guid, view_offset, view_count, last_viewed_at, rating, …)` —
  per-account watch state, **keyed by `metadata_items.guid`** (not by id). `view_offset` = resume position
  in **milliseconds**; `view_count` = times watched to completion; `last_viewed_at` = unix seconds;
  `rating` = the user's rating (usually 0–10). Pick the account being migrated (usually `account_id=1`,
  the admin). Rows whose guid no item has any more (deleted files) are left over; they match nothing.
- `metadata_item_views(account_id, guid, viewed_at, …)` is the **play history** (one row per play), with
  no resume position or count: not watch state.
- `tags(id, tag, tag_type, …)` + `taggings(metadata_item_id, tag_id, …)` — genres, collections, labels,
  countries, etc., by `tag_type`. **`tag_type = 314` holds the external ids of the new Plex agents**
  (`imdb://tt…`, `tmdb://603`, `tvdb://81189`; `mbid://` for music). There is no `guids` table. Legacy
  agents put the id in `metadata_items.guid` instead (§5).
- The exact schema of these tables, dumped from a live server, is
  `tools/plex-migrate/plex/testdata/plex-schema.sql`; the tests build on it.

Example joins (run on the copy):

```sql
-- movies with their file path and selected poster
SELECT mi.id, mi.title, mi.year, mi.guid, mi.user_thumb_url, mi.thumb_url, mp.file
FROM metadata_items mi
JOIN media_items m ON m.metadata_item_id = mi.id
JOIN media_parts mp ON mp.media_item_id = m.id
WHERE mi.metadata_type = 1;

-- episodes of a show, with season/episode numbers and file path
SELECT s.title AS show, se."index" AS season, e."index" AS episode, e.title, mp.file,
       e.user_thumb_url, e.thumb_url
FROM metadata_items s
JOIN metadata_items se ON se.parent_id = s.id AND se.metadata_type = 3
JOIN metadata_items e  ON e.parent_id = se.id AND e.metadata_type = 4
JOIN media_items m ON m.metadata_item_id = e.id
JOIN media_parts mp ON mp.media_item_id = m.id
WHERE s.metadata_type = 2 AND s.title = ?;

-- watch state for the admin account, by item
SELECT mi.id, st.view_offset, st.view_count, st.last_viewed_at, st.rating
FROM metadata_item_settings st JOIN metadata_items mi ON mi.guid = st.guid
WHERE st.account_id = 1;

-- external ids (new agents)
SELECT tg.metadata_item_id, t.tag FROM taggings tg JOIN tags t ON t.id = tg.tag_id
WHERE t.tag_type = 314 AND tg.metadata_item_id = ?;
```

### Bundle artwork layout (DB mode)

`metadata_items.hash` = e.g. `009788157bc680044f3e2b4242b71ebfc62391d`. The bundle is:

```
Metadata/Movies/0/09788157bc680044f3e2b4242b71ebfc62391d.bundle/
  Contents/_combined/posters/<agent>_<sha1>     ← downloaded candidates (no file extension)
  Contents/_combined/art/<agent>_<sha1>         ← backdrops
  Contents/_combined/clearLogos/…               ← logos
  Uploads/posters/<sha1>                        ← user-uploaded/selected custom posters
```

Files have **no extension**; sniff the bytes (JPEG/PNG/WebP). The *selected* image is named exactly by
`user_thumb_url` / `user_art_url` (verified on a live server, 2026-11):

| URL | File |
|---|---|
| `metadata://<rest>` (an agent's image) | `<bundle>/Contents/_combined/<rest>` |
| `upload://<rest>` (one the user uploaded) | `<bundle>/Uploads/<rest>` |
| `media://<rest>` (a frame Plex grabbed from the video) | `Media/localhost/<rest>` |
| `https://images.plex.tv/…` (a few seasons) | not read: ply keeps the provider's |

The bundle is the movie's or the show's (`Metadata/Movies|TV Shows/<h>/<rest of hash>.bundle`). A
**season or an episode has no bundle of its own**: its images are in its show's
(`metadata://posters/…`, `upload://posters/seasons/2/episodes/4/…`). So the selection maps to a file with
no guessing among candidates; the API mode (§4) is only needed when the Plex data folder is not at hand.

---

## 4. Plex HTTP API (API mode reference)

Base `http://<plex-host>:32400`. Every call carries `X-Plex-Token: <token>` (header or `?X-Plex-Token=`).
Responses are XML by default; send `Accept: application/json` for JSON. Verify shapes against the live
server (Plex versions differ).

**Getting a token:** sign in to Plex Web, open any item → ⋯ → Get Info → View XML; the URL contains
`X-Plex-Token=…`. Or read it from the server's `Preferences.xml` (`PlexOnlineToken`) in the data dir.
Treat it as a secret: never log it, never commit it (repo rule).

Endpoints:

- `GET /library/sections` → libraries: `Directory[]` with `key` (section id), `type` (`movie`/`show`),
  `title`, `agent`, `Location[].path`. Map `Location.path` → ply roots.
- `GET /library/sections/{id}/all?type=1` (movies) or `type=2` (shows) → `Metadata[]`. Each has
  `ratingKey`, `guid`, **`Guid[]`** (`{id:"imdb://tt0088763"}`, `{id:"tmdb://105"}`, `{id:"tvdb://299"}`),
  `title`, `year`, `thumb`, `art`, `rating`, `audienceRating`, `viewCount`, `viewOffset` (ms),
  `lastViewedAt`, `addedAt`, and `Media[].Part[].file` (the absolute path).
  - The `Guid[]` array is the reliable source of external ids for the new agents; legacy libraries may
    only have the agent `guid` string (§5).
- Shows → seasons → episodes:
  `GET /library/metadata/{showKey}?includeChildren=1` (children = seasons), then
  `GET /library/metadata/{seasonKey}/children` (episodes). Or `GET /library/sections/{id}/all?type=4`
  for all episodes flat (each carries `parentRatingKey`=season, `grandparentRatingKey`=show,
  `parentIndex`=season, `index`=episode).
- **Selected artwork bytes:** `GET /library/metadata/{ratingKey}/thumb?download=1` (poster) and
  `/art?download=1` (backdrop). These return the image the user currently sees — exactly what we want.
  For a season poster use the season's `ratingKey`; for an episode still use the episode's
  `ratingKey` `/thumb`. Add `&width=…` only if you must; default is the original selection.
- Collections: `GET /library/collections` (or `/library/sections/{id}/collections`) → `Metadata[]`
  type collection with `ratingKey`, `title`, `thumb`, and children via `/library/metadata/{key}/children`.
- Playlists: `GET /playlists` (later phase).

Rate-limit politely (a few requests/sec); a big library is thousands of items. Cache responses to a
scratch dir so a re-run is cheap and idempotent.

---

## 5. External ids: Plex guid → ply match hint

ply matches by IMDb/TMDB/TVDB id (`docs/M6-METADATA.md`, "Identity hints"; `PUT /api/items/{id}/match`
takes `{tmdbId}` or `{imdbId}`, shows take `{tmdbId}`, `{tvdbId}` or `{imdbId}`). The tool tries a film's
TMDB, then IMDb id, and a show's **TVDB**, then TMDB, then IMDb id: ply's shows come from TVDB with TMDB as
the fallback (`docs/M8-TVDB.md`), and a match by TMDB id would pin the show to TMDB. It moves to the next
id only when ply cannot use one (no key for that provider: 409; unknown title: 400). A show from the
legacy TheTVDB agent has only the TVDB id. Extract from Plex:

- **New agents** (`tv.plex.agents.movie`, `tv.plex.agents.series`, `plex://movie/<hex>`): the ids are in
  the `Guid[]` array (API: only with `includeGuids=1` on a listing) / the `tag_type = 314` tags (DB):
  `imdb://tt0088763`, `tmdb://105`, `tvdb://299`. Parse the `provider://id`.
- **Legacy agents:** `metadata_items.guid` is a URL:
  - `com.plexapp.agents.imdb://tt0107302?lang=en` → IMDb `tt0107302`
  - `com.plexapp.agents.themoviedb://603?lang=en` → TMDB `603`
  - `com.plexapp.agents.tvdb://81189?lang=en` (or `thetvdb`) → TVDB `81189`
  Strip the `?lang=…` query. The agent may be `com.plexapp.agents.none` (unmatched) → no id; fall back to
  title+year.
- Prefer **TMDB id** when present (ply's primary source); else IMDb (ply resolves via TMDB `/find`); else
  TVDB (shows, when ply has a TVDB key). Episodes inherit the show's id; match the **show**, not each
  episode (`PUT /api/shows/{name}/match`).

Reference: Plex `Guid` array format and legacy agent guid strings are documented in the Plex developer
forum ("Custom Metadata Providers" announcement) and community mappers (sources at the end).

---

## 6. ply target reference (what to write)

Data dir: macOS `~/Library/Application Support/ply`, Linux `$XDG_DATA_HOME/ply` or `~/.local/share/ply`,
`-data` overrides (`docs/DESIGN.md`). DB `<data>/ply.db`. A migration tool may use `internal/store`
directly (it is in-process) or the HTTP API (remote server). Prefer the API for a running remote server;
use the store for a local, stopped server or for fields the API does not expose.

Relevant tables (migrations in `internal/store/migrations/`):

- `items` (`001_init.sql`): `id, kind('movie'|'episode'), title, year, show, season, episode,
  path(UNIQUE, raw OS bytes — never normalised), root, size, mtime(ns), duration_sec, added_at(s)`.
  **Join Plex `media_parts.file` to `items.path`.** Beware macOS NFC/NFD unicode normalisation of paths;
  compare with the same normalisation ply's scanner used (it stores raw bytes). If a path does not join,
  fall back to size+`fingerprint` (ply keeps a move fingerprint) or report it unmatched — do not guess.
- `progress` (`011_watch_state.sql`): `item_id, position_sec, duration_sec, watched_at(unix s, 0=not),
  play_count, updated_at(ns)`, with `CHECK ((watched_at=0)=(play_count=0))`. A file with no row is
  unstarted/unwatched; marking unwatched deletes the row.
- `titles` / `seasons` / `episodes` (`003_metadata.sql`, `020_season_art.sql`): metadata. Artwork refs
  (`titles.poster/backdrop`, `seasons.poster`, `episodes.still`) are first-wins (pinned); the migration sets
  them to `plex:/` refs (`Store.PinTitleArt`, `PinSeasonPoster`, `PinEpisodeStill`).
- `title_ratings` (`010_ratings.sql`): external ratings only (`imdb,tmdb,rt_critics,rt_audience,metacritic,
  letterboxd,trakt`), `value` on the source's scale, `scale`, `votes`, `state`. **There is no user-rating
  table** — see §8.
- `collections` + `title_collections` (`003`, `018_title_collections.sql`): `collections(id,tmdb_id,name,
  overview,poster,backdrop)`, junction `title_collections(title_id,collection_id,ord)`.

Sidecar names ply reads (`internal/metadata/localart.go`; case-insensitive; `.jpg/.jpeg/.png/.webp`):

| Art | Names (first match wins) |
|---|---|
| Movie poster | `<base>-poster`, then `poster`/`folder`/`cover` **only if the folder holds one video** |
| Movie backdrop | `<base>-fanart`, then `fanart`/`backdrop`/`background` (one-video folder) |
| Show poster | `poster`, `folder` (in the show folder) |
| Show backdrop | `fanart`, `backdrop` |
| Season poster | `seasonNN-poster` (`season01-poster`; `season-specials-poster` for 0), else `Season NN/poster` |
| Episode still | `<base>-thumb`, `<base>` |

`<base>` = the media filename without its extension. **A sidecar beats any other picture** (`pickArt`);
folder-level names apply to a movie only when its folder has one video. The tool writes none: it only
looks for them, to skip a slot whose sidecar ply would show anyway.

API hooks (`docs/DESIGN.md` API table; auth `Authorization: Bearer <token>` or `?token=`):

- `POST /api/scan` / `GET /api/scan` — index the media first.
- `PUT /api/items/{id}/match {tmdbId|imdbId}` — movie manual match (pins; `match_state=manual`).
- `PUT /api/shows/{name}/match {tmdbId|imdbId}` — whole-show manual match.
- `PUT /api/items/{id}/progress {positionSec,durationSec}` — resume; marks watched at ≥90%.
- `PUT /api/items/{id}/watched {watched:true|false}` — watch flag (film: all versions).
- `PUT /api/titles/{id}/watched`, `PUT /api/shows/{name}/watched`, `PUT /api/shows/{name}/seasons/{n}/watched`.
- `POST /api/items/{id}/metadata/refresh`, `POST /api/metadata/refresh` — re-fetch text.
- `GET/PATCH /api/settings {tmdbKey,…}` — ensure a key.
- `GET /api/items`, `/api/shows`, `/api/titles`, `/api/collections` — read back for verification.

**Fidelity note:** the progress API sets position and a watched flag, but not an arbitrary `play_count`
or a historical `watched_at`. To import Plex `view_count` (>1) and `last_viewed_at` faithfully, write the
`progress` row through `internal/store` (a migration tool can), respecting the CHECK constraint
(`watched_at<>0` ⇔ `play_count<>0`). If using the API only, set position + watched and accept play_count=1.

---

## 7. Procedure (phased)

Implemented as the standalone `tools/plex-migrate` command (`make build-tools`). **Self-contained
local mode** (default): with just `-plex-data` and `-ply-data` it opens/creates `ply.db`, adds Plex's
library folders, scans the media in process (ply's scanner + ffprobe), then migrates — no running ply
server needed. `-ply-url`/`-ply-token` drive a running ply over its API instead. Other flags:
`-plex-url`/`-plex-token` (Plex API mode), `-path-map old=new`, `-account`, `-ffprobe`.
Before any folder is added it checks what it needs from outside: ffprobe (`-version`), and the TMDB/TVDB
keys the matches need, tested as the Settings page's Test button does (`migrate.CheckKeys`); a problem
stops it with which, why and the fix, or `-no-match` to migrate without matching. It shows the plan and
**asks before it migrates** (`-yes` skips the question); `-dry-run` previews and writes nothing. The long steps say how far they are: the folders read and files probed during the scan,
the ops done while applying (failures get a line each, skips are counted by reason). It never touches
Plex data read-write.
Artwork needs the local mode (it writes ply's data folder): over `-ply-url` it is skipped.
`-audit` (read-only, `migrate.Audit`) builds the same plan and checks each op against a copy of ply's
database (`OpenPlySnapshot`): the title matched to the one Plex's ids name, Plex's picture pinned in the
slot, the watched flag, the resume point within 5 s. It lists the gaps by reason, and the Plex files with
no ply item. A migration runs the same check first (`migrate.SkipDone`) and does only what is missing:
it skips what ply has, and keeps what ply holds as its own (a match made by hand in ply, a resume point
played in ply since Plex's last view), so a run again never undoes what was done in ply. The watched flag
is set before the resume point: marking a file watched resets ply's position.

**Phase 0 — prepare.** Verify ply scanned the roots (join coverage report: how many Plex files found a
ply item). Ensure TMDB key. Copy the Plex DB if DB mode. Build a path→ply-item index from `GET /api/items`
(or `store.ListItems`).

**Phase 1 — match titles.** For each Plex movie: extract external id (§5), `PUT /api/items/{id}/match`.
For each show: match once via `PUT /api/shows/{name}/match`. Record unmatched (no id / title+year failed)
for a review list; do not block the rest. Matching pins the title; the worker fetches TMDB text.

**Phase 2 — artwork** (after the matches: the slots are the matched titles'). For each film's and
show's poster and backdrop, season poster and episode still with a Plex selection:
1. Skip if a sidecar is next to the media (§6): ply shows it over any other picture (this covers a
   library that used Local Media Assets).
2. Skip, and report, when the title is not matched in ply yet, or the matched title has no such season
   or episode (its provider numbers them differently).
3. Read the selected bytes: API `GET /library/metadata/{ratingKey}/thumb?download=1` (poster),
   `/art?download=1` (backdrop); DB mode: the file the selection's URL names (§3).
4. Import them into `<data>/images/plex/<sha256>.<ext>` (`metadata.ImportPlexImage`: named by the
   content, so a re-run writes nothing new) and pin the `plex:/` ref in the slot, over the provider's.
   ply serves it at once from the data folder; being first-wins, it stays.
5. If Plex has no image (DMCA-removed, never matched, a web address), import nothing — ply keeps the
   provider's, then frame-grab. Report these.

**Phase 3 — watch state.** For each item with a `metadata_item_settings` row (or API `viewOffset`/`viewCount`):
- `position_sec = view_offset/1000`; `duration_sec` from ply's probe (or Plex `Media.duration`).
- watched = `view_count > 0` (or offset ≥ 90% duration). `watched_at = last_viewed_at` (unix s),
  `play_count = max(view_count, 1 if watched else 0)`.
- Write via store for full fidelity, or `PUT …/progress` + `PUT …/watched` via API (play_count=1).
- Respect the CHECK: an unwatched item has `watched_at=0, play_count=0` (or no row).

**Phase 4 — collections (not planned).** ply relies on TMDB's collections only (they come with the
match); custom Plex collections are not imported (§13).

**Phase 5 — verify & report.** Counts per phase (matched, art written, skipped, watch rows, unmatched),
a positive control (a known item shows the migrated poster and resume point), and a review list of
unmatched/missing-art items. `GET /api/metadata/review` for the unmatched.

---

## 8. What does not map (decide with the user)

- **User ratings.** Plex `metadata_item_settings.rating` is the person's own score; ply's `title_ratings`
  holds *external* sources only (M10). **Decided: dropped** (§13). The tool reads Plex's rating but does
  not import it. Do not fake an external source with the user's score.
- **Critic ratings.** Plex `rating`/`audience_rating` come from its agent (often IMDb/RT). Rather than
  guess the source/scale, let ply fetch fresh ratings (M10 IMDb dataset / MDBList). Optionally map only
  when the source is unambiguous.
- **Genres/labels.** ply genres come from TMDB. Plex custom **labels** have no ply equivalent — drop or
  report. Genres: let TMDB provide; do not copy Plex genre strings.
- **Playlists.** ply's playlist design is separate (EVENT-playlist); migrate in a later phase.
- **Cast/crew, plot, taglines.** Fetch fresh from TMDB after matching; do not copy Plex text (it may be
  stale or from a different source). Plex `summary` can seed an NFO only if TMDB has nothing.
- **Music/photos/DVR.** Out of scope; ply is video-first.

---

## 9. Edge cases

- **Multi-version films** (Plex several `media_parts`, ply several items of one title): match the title
  once; write per-file `<base>-poster` if versions should differ, else one `poster.jpg`. Watch state is
  per file in ply — import each part's offset to its own item.
- **Specials (season 0):** `season-specials-poster.jpg`; episodes `season=0`. ply supports season 0.
- **Anime / absolute order:** Plex may number episodes absolutely; ply's TVDB episode-order handling
  (`episode_order`) applies. Match by TVDB id and let ply's order logic place them; flag mismatches.
- **Unmatched Plex items** (`com.plexapp.agents.none`): no external id → title+year fallback; if still
  unmatched, migrate artwork+watch state anyway (they join by path) and leave metadata for review.
- **Moved/renamed files since Plex indexed them:** the path join fails; fall back to size+fingerprint,
  else report. Never delete or move media.
- **macOS path normalisation:** `items.path` is raw OS bytes; Plex `file` may differ in NFC/NFD. Normalise
  both sides identically for the join, but look for sidecars at the real on-disk path.
- **DMCA-removed posters:** Plex may have no poster for some films; skip art, report, let TMDB/frame-grab
  stand in.
- **Already-migrated / re-runs:** idempotent — an imported image is named by its content (the same file
  again is not rewritten), the pins and watch state are set again, matches are not duplicated. A second
  run is a no-op or a top-up: it imports the art of titles ply has matched since.

---

## 10. Safety rules (repo + migration)

- **Read-only on Plex.** Copy the DB before opening; never write Plex files, DB, or bundles. Never log
  the `X-Plex-Token`.
- **Never write next to the media.** Art goes to ply's data folder, via temp file + rename, readable by all.
- **Dry-run first** (`-dry-run`): print the plan (matches, art writes, watch rows) and change nothing.
- **No secrets in the repo** (token, keys). Fixtures must use fake tokens/ids.
- **Positive controls** for every absence assertion (e.g. before asserting "no poster written", assert
  the item exists and had a Plex selection).
- Leave no background processes; scratch in `t.TempDir()`/session scratchpad.

---

## 11. Testing plan (acceptance)

- **Fake Plex** (`httptest`) serving recorded API fixtures (sections, all?type=1/2/4, metadata children,
  thumb/art bytes, collections) and/or a fixture SQLite DB built by a test helper. No test touches a real
  Plex server or the network.
- **Mapping tables:** guid→id (legacy + new agents, `?lang=` stripped, `none`), Plex type→ply kind,
  view_offset→position, selection URL → file (`metadata://`, `upload://`, `media://`; a season's and an
  episode's in the show's bundle; a path that leaves the folder is not read).
- **Path join:** exact match; NFC/NFD; a moved file falls back to fingerprint; an unknown path is reported,
  not guessed.
- **Artwork:** the selected file, not a newer candidate; skip when a sidecar exists (Local Media Assets);
  unmatched title / unknown season → skipped + reported; DMCA-missing → no import + report; bytes sniffed
  (JPEG/PNG/WebP), temp+rename, 0644; nothing written next to the media.
- **Watch state:** offset→seconds, watched threshold, play_count/last_viewed_at fidelity, CHECK respected,
  unwatched deletes the row.
- **Pinning interaction (the crucial one):** after migration, a TMDB refresh (`UpsertTitle` with a
  different poster) must NOT replace the migrated `plex:/` ref. Reuse `internal/store/artwork_test.go`
  patterns (`TestPinArt`).
- **e2e** (`cmd/ply`, integration tag): fake Plex + fake TMDB → run migration → ply lists the film with
  the migrated poster, correct resume point and watched flag; a subsequent metadata refresh keeps the
  poster; re-running the migration is a no-op.
- **Mutant checks:** for each non-trivial rule (guid parsing, path join, selection URL → file, watched
  threshold, pinning, pruning), a planted bug must fail a test.

---

## 12. Implementation (as built)

The tool lives in `tools/plex-migrate/` (a standalone command, `make build-tools`), cross-platform
(`CGO_ENABLED=0`, pure-Go `modernc.org/sqlite`):

- `plex/` — read Plex behind one `Source` interface: `APISource` (HTTP + token, exact selected art) and
  `DBSource` (a read-only copy of the SQLite DB + `Metadata` bundles). Models, guid parsing (legacy +
  new agents), normalised `[]Item`. Table-tested with a fixture DB and a fake API server.
- `migrate/` — `ReadPlyItems` + `SnapshotDB` (a local read-only copy for the path join, so a WAL DB on
  a network mount reads fine), `PathMap` (mount-prefix rewriting + NFC normalisation), `BuildPlan`/
  `Render` (the plan; existing sidecars found with `internal/metadata/localart.go`), and `Apply` through a
  `PlyTarget`: `PlyClient` (a running ply, over the API: matches and watch state, no art) or `LocalTarget`
  (in process — `SetupLocalLibrary` adds the folders and scans with `internal/library` + `internal/probe`;
  matches via the metadata worker, TVDB id first for a show; art imported with `metadata.ImportPlexImage`
  and pinned via `internal/store`; watch state). Idempotent. Tested against a fake Plex source, a fake ply
  API and a real store.
- ply side: `plex:/` image refs (`internal/metadata/images_plex.go`), served by `GET /api/images/plex/{file}`
  and pruned with the cache; `Store.PinTitleArt`/`PinSeasonPoster`/`PinEpisodeStill`.
- `main.go` — flags, wiring, the report; asks before it migrates (`-yes`), `-dry-run` to preview;
  local mode (just the two data dirs) or API mode (`-ply-url`). `console.go` — the output: lines to keep
  and a status line redrawn in place on a terminal (every 10 s as a plain line otherwise), and the prompt.

Reuses ply's own packages (`internal/library`, `internal/probe`, `internal/store`, `internal/metadata`)
so the local scan and matching behave exactly like the server. Watch state imports position + watched
flag; full `play_count`/`last_viewed_at` fidelity is future work.

---

## 13. Decisions (2026-12-13)

1. **User ratings: dropped.** ply has no user-rating store, and ply is a local app: a ply-native score adds
   little. The tool reads Plex's rating but does not import it. A future option is integrating third-party
   rating services the person already uses (§8).
2. **Plex source: DB mode is the default** (`-plex-data`), documented first; API mode
   (`-plex-url`/`-plex-token`) is for when Plex runs on another machine (§2). This is only how the tool
   reads Plex; ply's clients use ply's API either way.
3. **Collections: TMDB's only.** Custom Plex collections are not imported (§7, Phase 4).
4. **Accounts: the owner's watch state only** (`-account`, default 1, in DB mode; the token's account in
   API mode). ply has no users today. A future profiles feature (Netflix-style: family and friends on the
   local server each curating their own subset) would revisit this.
5. **Scope:** the first cut (films, shows, matches, artwork, resume points, watched flags) is done. Next:
   full `play_count` and `last_viewed_at` fidelity through `internal/store` in local mode (§6, Fidelity
   note). Playlists wait until ply has playlists.
6. ~~Overwrite policy for sidecars~~ — resolved: the tool writes none (art goes to ply's data folder).

---

## Sources (Plex data model / API — verify against the live server)

- Plex data dir & bundle layout: Plex support "Where is the Plex Media Server data directory located?"
  (https://support.plex.tv/articles/202915258-where-is-the-plex-media-server-data-directory-located/);
  community bundle trees (https://forums.plex.tv/t/poster-location-in-linux/918764/2).
- `Guid` external-id array (`imdb://`, `tmdb://`, `tvdb://`) and legacy agent guid strings: Plex dev forum
  "Custom Metadata Providers" (https://forums.plex.tv/t/announcement-custom-metadata-providers/934384/84);
  community mapper (https://github.com/josh-gaby/python-plexmovieagentmapper).
- API metadata fields (`viewOffset` ms, `viewCount`, `lastViewedAt`, `Guid`, `Media.Part.file`): Plex
  library OpenAPI mirrors and client docs (e.g. https://pub.dev/documentation/dart_plex/0.2.2/dart_plex/PlexMetadata/PlexMetadata.html).
- Locked-poster `user_fields` flag: https://nocksoft.de/tutorials/poster-in-plex-entsperren/ (verify the
  bit value on the actual DB; prefer `user_thumb_url` for the selection).

ply side is authoritative in this repo: `docs/M6-METADATA.md`, `docs/DESIGN.md`, `docs/M10-RATINGS.md`,
`internal/store/migrations/`, `internal/metadata/localart.go`, `internal/api/`.