# M14: Extras

Status: **built, 2026-12-13.** Plan: `docs/superpowers/plans/2026-12-13-m14-extras.md`.

M13 made trailers files of the library, played by ply's own player. Every other extra (featurettes, deleted scenes,
behind the scenes, interviews...) was a non-goal: in a films folder it is skipped and never indexed
(`isPlexExtra`), and in a series folder it becomes an "episode 0", kept off the review list only when it sits in an
extras folder (`reExtrasDir`). An extra named inline in the scene style, such as
`Sherlock/Season 3/Sherlock.S03.Extra.Unlocking.Sherlock.1080p.WEB-DL.AAC2.0.H.264-BS.mkv`, matches neither rule and is
listed under Settings → Library → Needs attention as an episode with no number. Plex shows all of these as Extras on
the title's page; ply should too.

## Goals
1. **Extras are recognised** in Plex's two layouts (a folder, or a suffix on the file name) and in the common scene
   style (a marker word in the file name), for films and series.
2. **An extra is a library item of a new kind, `extra`**, owned by its film or series as a trailer is. It is never
   listed as a film or an episode, never matched, never on the review list.
3. **A title's page lists its extras** (web, iOS, tvOS), grouped by type, and each one **plays in ply's player**.
4. **Existing rows are reclassified** once after the upgrade: today's episode-0 extras and scene-style extras that were
   taken for versions of a film become extras.

## Non-goals
- Downloading extras (TMDB lists featurettes, but M13's downloader stays trailers only).
- Progress, resume, watched marks, Continue Watching for extras (as for trailers).
- Extras of one episode. An extra in a Season folder is labelled with that season, but listed on the series page.
- Artwork for extras (no thumbnails are made; the list is text rows).
- Plex's online extras (from Plex's servers): they are not files.

## Anti-goals (a failure even if it works)
- An extra shows up anywhere a film or an episode does: Films, Series, a series' episodes, episode counts, Continue
  Watching, Recently added, search, the matching queue, the needs-review list, a film's version picker, watch counts.
- A real film or episode becomes an extra. "Extras (2005)" stays a film; "The Office S02E05 Extra Credit" stays an
  episode; "Trailer Park Boys S01E01" stays an episode.
- A Specials (season 0) episode becomes an extra. `Specials/` is a Season folder, not an extras folder.

## Decisions taken
1. **A new item kind `extra`**, not a reuse of `trailer` and not a separate table: the player, direct play,
   transcoding, HLS and the iOS player work unchanged (M13's reasoning).
2. **The `Trailer` button stays as it is.** Trailers are not repeated in the Extras list.
3. **Extras play from the start every time**, with no progress, like trailers.
4. **Series: one Extras list on the series page**, with a "Season 3" label on extras that belong to a season.
5. **Web, iOS and tvOS in this milestone.** The Apple TV app shares the iOS detail views.
6. **plex-migrate needs nothing.** Local extras are files that ply reads again; Plex keeps no watch state ply would
   keep for them.

## Types
`extra_type` is one of Plex's names. The label is what clients show; the order is the order of the groups on a page.

| Type | Label | Plex folder | Plex suffix | Scene marker (any case; words split by `.`, `_`, `-` or space) |
|---|---|---|---|---|
| `featurette` | Featurettes | `Featurettes` | `-featurette` | `Featurette(s)` |
| `behindthescenes` | Behind the scenes | `Behind The Scenes` | `-behindthescenes` | `Behind the Scenes`, `Making of` |
| `deleted` | Deleted scenes | `Deleted Scenes` | `-deleted` | `Deleted Scene(s)` |
| `interview` | Interviews | `Interviews` | `-interview` | `Interview(s)` |
| `scene` | Scenes | `Scenes` | `-scene` | (none: "scene" is too common a word) |
| `short` | Shorts | `Shorts` | `-short` | (none) |
| `other` | Other extras | `Other`, `Extras`, `Extra`, `Bonus` | `-other` | `Extra(s)`, `Bonus`, `Blooper(s)`, `Gag Reel` |

Folder names match case-insensitively and with `.`/`_` read as spaces (`Behind.The.Scenes`), as `clean` does.

## Reading rules (`internal/library`)
`ParseNameIn` asks `trailerOf` first (unchanged), then `extraOf`, and only then parses a film or an episode.

- **Folder layout.** The file's direct parent folder is an extras folder of the table.
  - Films: the owner folder is the extras folder's parent; Title and Year are that folder's name (`parseMovie`), as
    for a trailer in `Trailers/`. An extras folder straight in a films root is nobody's: an extra with OwnerDir `""`,
    never listed (as a `Trailers/` folder there).
  - Series: anywhere below the series' folder (`ShowDir`), at the series level or in a Season folder.
  - A root is never its own extras folder, for films and for shows (IR2): a shows root `/tv/Extras` (the show's own
    folder) keeps `/tv/Extras/Extras.S01E01.mkv` as episode 1 of "Extras", and `/tv/Extras/Featurettes/z.mkv` is still
    a featurette of it. A show's folder named like an extras folder also keeps its numbered episodes when it is the
    only folder below the root (`/tv` + `/tv/Extras/Extras.S01E01.mkv`).
  - At a **films root**, the direct parent names `Scenes`, `Shorts`, `Other`, `Extras`, `Extra` and `Bonus` are film
    folders, not extras folders (IR1): `/m/Shorts/My Short (2020).mkv` is the film "My Short" (2020) and
    `/m/Extras/x.mkv` the film "x" — reading them as extras would make every film in them invisible. The unambiguous
    dumps `Featurettes`, `Behind The Scenes`, `Deleted Scenes` and `Interviews` stay extras folders there, so
    `/m/Featurettes/x.mkv` is nobody's extra (Review Focus 5). Inside a title's own folder
    (`/m/Heat (1995)/Shorts/…`) all seven are extras folders.
- **Plex suffix.** The stem ends in one of the suffixes (`-featurette`, ...): `reExtraName` today, normally with no
  space before the dash but lenient about it — whatever comes before the suffix is the name's text, so
  `Heat (1995) - Featurette.mkv` matches too (and the space is cleaned away). Owner as an inline trailer's: the file's
  folder, Title/Year from the text before the suffix. In a film's own folder the owner is found whatever they say (as
  for trailers); in a shared folder only a name that is the film's attaches (Plex wants extras in a film's own folder
  anyway). For a series, a numbered episode wins (IR3): `Show.S01E05-The-Interview.mkv` is episode 5, never a suffix
  extra, as a marker word does not make one an extra either.
- **Scene style.** A marker of the table appears as whole words in the stem, and:
  - Films: the stem has a year (`parseMovie` finds one) and the marker comes **after** the year:
    `Heat.1995.Featurette.Making.Heat.1080p.mkv` is an extra of Heat (1995); `Extras (2005).mkv` is a film.
    Title and Year are the stem's, owner folder the file's folder.
  - Series: the stem has **no episode number** (`matchEpisode` finds none) and the marker is there:
    `Sherlock.S03.Extra.Unlocking.Sherlock...` is an extra; `The.Office.S02E05.Extra.Credit` stays an episode.
- **Name** (`extra_name`, what clients show): for a suffix, the text before it; for a folder, the cleaned stem; for the
  scene style, the text after the marker. `cutJunk` and `clean` apply (`1080p`, `WEB-DL`, codecs and release groups
  go). Empty → the type's label in the singular ("Featurette", "Extra").
- **Season** (series only): the number of an enclosing Season folder, else a season-only marker `S03` / `Season 3`
  in the stem before the type marker, else `-1` (the series'). Season 0 (`Specials`) is a season like any other.
- Every extra of a series has Show = `ShowName` and Title = Show; OwnerDir = `ShowDir`.
- `reExtrasDir` and `isPlexExtra` go: every file they matched is an extra now. An episode with no number outside
  every rule above is still flagged for review.

## Data
- Migration `022_extras.sql` (the next free number when built): `items.kind` gains `extra` (the table is rebuilt as
  `019_trailers.sql` did, every index kept) and two columns: `extra_type TEXT NOT NULL DEFAULT ''` and
  `extra_name TEXT NOT NULL DEFAULT ''`.
- An extra row is like a trailer row: `title_id` NULL, `needs_review` 0, no progress. A new aside row is inserted
  `pending` and is never matched (`Listed` and every queue are the listed kinds'). A row read again into an extra
  from an episode or a film is reclassified `disabled` by `SetParsed`. Its owner is found on read, by the same rules
  as a trailer's (`TitleTrailers`): the two share one query.
- One predicate says which kinds are listed (`movie`, `episode`). Every place that excludes trailers today
  (`kind <> 'trailer'`, `== KindTrailer`) uses it, so extras are excluded in the same places with no second list.
- **Reclassifying.** Films' extras were never indexed: the next scan finds them as new files. Rows of files that are
  extras by the rules above but were indexed as episodes (episode 0) or versions of a film (scene style) become extras
  when the typed folders are read again once (`m14.extras` is live, as `m13.trailers`).

## API
`GET /api/titles/{id}/extras`:
```json
{
  "extras": [
    {"itemId": 901, "name": "Unlocking Sherlock", "type": "featurette", "season": 3, "durationSec": 3540.2}
  ]
}
```
- Sorted by type in the table's order, then season (series' own first, then ascending), then name.
- `season` is present for a series' extra that belongs to a season, absent otherwise. `extras` is never null.
- Listed with online lookups on or off (they are files). Unknown title → 404; a store error → 500, as trailers: the
  store is mandatory (`Options.Store`), every title route dereferences it, so there is no 503.
- The item JSON (`ItemSummary`, `GET /api/items/{id}`) gains `extraName` and `extraType` for an extra, so the player
  can title it.

## Clients
- **Web.** An "Extras" section on a film's page (`Item.svelte`, not an episode's) and a series' page (`Show.svelte`),
  after the collections, with the existing detail-section classes. One group per type, its label as a small heading
  (omitted when there is only one type); each extra is a row: play icon, name, the season label when present
  ("Season 3", "Specials" for 0), duration (`formatDuration`). A row is a link to the player (`href.play(itemId)`).
  No extras → no section.
- **Player.** Title the extra's name; subtitle "<type label in the singular> · <owner title>"
  ("Featurette · Sherlock"). A suffix-layout extra's title is its own name, so there the type label stands alone
  ("Featurette") rather than repeating the owner. No progress is saved (the store already refuses it).
- **iOS and tvOS.** An `ExtrasSection` view in `ItemDetailView` (films) and `ShowView`, after the credits, same
  grouping and rows; a tap plays through `model.play(PlayRequest(itemId:startSec: 0), in: playbackScene)`. Now
  Playing shows the type label as the artist, as "Trailer" does.
- The section reloads when the library changes (web `app.libraryVersion`, iOS `connection.library.generation`).

## Tests
- `internal/library`: `TestExtraOf` table over every row of the Types table, for films and series; the Sherlock file;
  the anti-goal names (film "Extras (2005)", episode "The.Office.S02E05.Extra.Credit", "Trailer Park Boys S01E01",
  a `Specials/` episode); names and seasons; trailers still trailers. Scanner: a films root with a featurette folder
  indexes it as an extra (it was skipped). Reread: an episode-0 row and a scene-style film row become extras.
- `internal/store`: the migration on a copy of a database with items; `TitleExtras` for a film's own folder, a shared
  folder, a series; every list surface with an extra present (with a positive control); `SetParsed` to `extra`.
- API: the shape, the order, 404.
- Web: unit test of the grouping; e2e scenario: the section lists two types, a row opens the player, no section for a
  title with none.
- iOS/tvOS: `ModelsTests`/`APIClientTests` for the shape and grouping; `ios-check`.

## Docs to update
`docs/M13-TRAILERS.md` (non-goal and "Other Plex extras" point here), `docs/M7-FOLDERS.md` ("Review": the extras
rule), `docs/DESIGN.md` (API table row), `docs/M11-CLIENTS.md` (the title page), `docs/PLEX-MIGRATION.md` (non-goal
line points here).

## Left to the builder
- Layout details of the web and iOS sections within the design tokens and existing classes.
- The exact SQL of the listed-kind predicate and the migration's mechanics.
