# UI redesign plan: evolving Lumière from shipped baseline

Status: Lumière v2 baseline and work plan, 13 December 2026. Built on [UI-BRIEF.md](UI-BRIEF.md), [DESIGN.md](DESIGN.md), and [M10-RATINGS.md](M10-RATINGS.md).

## 1. The brief

Improve the quality and identity of Ply without making a personal collection harder to browse. The ambition is a calm, distinctive media product with excellent artwork composition, typography, spacing, controls, and transitions.

“Award winning” expresses an aspiration, not an acceptance test. Make the craft visible in the work; do not claim that a trend, framework, or effect guarantees it.

### Confirmed owner preferences

- A consistent experience across desktop, tablet, and phone, adapted to their input and available space.
- Minimal visual clutter and pragmatic language. Editorial headings must describe the actual selection beneath them.
- Keep a useful home/journal; it already exists.
- Selecting a film opens useful film information before playback.
- TV details must make seasons and episodes immediately practical to navigate.
- Ratings deserve intentional space, including multiple sources where available.
- Browse hundreds of films and series with continuous scrolling and alphabetical jump navigation. Numbered pages are a regression.
- Plex provides a useful baseline. Change familiar behavior when the replacement improves the experience.
- The earlier Cinema and Cinematheque explorations had appealing atmosphere. Their catalogue navigation was inadequate.
- Restrained translucent controls are worth exploring, as in the Infuse reference.

### Questions to answer visually

- How much artwork can the home show while remaining quiet and useful?
- Does a slightly larger first row improve hierarchy without pushing everything else away?
- What typography and composition give Ply its own identity?
- Do small glass controls improve the selected composition compared with solid controls?
- How can a detail page feel cinematic while keeping ratings and episodes readable?

Do not translate these questions directly into a large implementation task.

## 2. How to use the references

| Reference | Explore | Do not copy automatically |
| --- | --- | --- |
| [TV detail reference](https://cdn.dribbble.com/userupload/19869774/file/original-e7a4b396d4a1a938f9c70f7e7da12f27.png?resize=752x&vertical=center) | Clear poster, title, facts, ratings, season selection, and immediately accessible episode artwork | Tilted presentation geometry or controls that only work in a static mockup |
| [Home reference](https://cdn.dribbble.com/userupload/31980885/file/original-5bc8d07bf9e1bc55797c61acbfc2cc51.png?resize=752x&vertical=center) | Relative scale and emphasis in the top row | Widget density, promotional clutter, social links, or coverflow as a default requirement |
| Owner-attached Wednesday concept | Artwork-led atmosphere, clear title/action hierarchy, restrained foreground | Netflix branding, marketing content, or a mandatory enormous hero |
| Owner-attached Infuse/Mad Men screenshot | Dedicated facts and ratings area, restrained translucent controls, visible episode strip | Marketing copy surrounding the product screenshot or an unlabelled wall of icons |

These are references for particular qualities, not instructions to clone another product. The attached images were supplied in this conversation; do not commit their temporary local paths or private library snapshots.

## 3. A proposed direction to test

Artwork first, minimal chrome, useful facts, precise typography.

Keep the functional structure stable enough to learn once. Establish identity through composition, type, artwork crops, material, and the relationship between browsing and details. A new navigation invention is not a prerequisite for a distinctive design.

Cinema and Cinematheque can describe two visual studies of the same product:

- **Cinema:** atmospheric image composition, generous space around the selected title, quiet supporting chrome.
- **Cinematheque:** more typographic structure and collection context, while retaining artwork and practical browsing density.

These are working labels, not approved themes. Use identical content and tasks so differences in taste are easy to compare. Avoid turning Cinematheque into a newspaper, technical dashboard, or catalogue modal.

### Home

- Give continuation priority when there is actual progress. Provide an honest fallback when there is none.
- Test one modestly larger first row against the current hierarchy. Approximately 1.2–1.35 times the secondary card size is a starting experiment, not a specification.
- Choose a restrained opening composition. An oversized hero, enlarged first row, and several competing widgets should not all demand attention.
- Keep “Continue watching” and “Recently added” descriptive. Group show updates so one imported season does not overwhelm the page.
- Keep full collection access obvious.
- Do not introduce automatic layout changes based on guessed mood or time of day. Any later adaptive behavior must remain predictable and controllable.
- No decorative slogans, autoplaying previews, or invented editorial selections.

### Collection browser

- Preserve continuous browsing and fast alphabetical jumps when sorted by title.
- A letter jumps to a position in the current collection; it must not silently become a starts-with filter.
- Other sort orders need navigation appropriate to that order; do not show a misleading alphabetical index.
- Keep sort, filters, and density accessible without a permanent wall of controls.
- Returning from details restores the same item, scroll position, keyboard focus, sort, filters, and density.
- Compare browsing density with the current UI using the same viewport and collection. Do not reduce usefulness to make a screenshot look cleaner.
- Cover missing artwork, long titles, non-Latin titles, and large collections.
- No numbered pages or required “Load more” clicks.

### Film details

- Compose title/logo, year, runtime, essential facts, ratings, short synopsis, and primary action as one clear hierarchy.
- Use Play or Resume according to real state; make starting over accessible where relevant.
- Provide a stable place for ratings rather than squeezing them into leftover space.
- Put cast, related navigation, versions, and technical information in a clear secondary hierarchy.
- Keep stream and file details available to people who need them without making them the dominant visual language.
- Use a route-backed detail view that works on small screens and supports Back. A small catalogue popup is not the primary browsing experience.

### Series and episode details

- Keep show identity, selected season, and selected episode identity distinct.
- Make season navigation visible and place episode thumbnails or a readable episode list near the main information.
- Clearly label episode number, title, runtime, watched/progress state, and available episode rating.
- Retain the selected season on return. Changing season does not start playback.
- Use the next relevant episode for the primary action only when the state supports that choice.
- Avoid confusing a show rating with the selected episode's rating.
- Provide a compact alternative to a large thumbnail strip for long seasons and narrow screens.

### Ratings

Reuse the current Rating.svelte, Ratings.svelte, rating preferences, and RatingEntry contract. This is a presentation task; do not rebuild the M10 provider system.

- Use one named primary rating where a collection card needs a compact signal.
- Details can show the user's ordered available sources, with native scales.
- Distinguish Rotten Tomatoes critics and audience scores.
- Wrap gracefully on mobile; reserve a flexible region rather than a fixed number of provider slots.
- Missing ratings must not appear as zero, fabricated values, or a row of permanently empty badges.
- Preserve attribution and source links where available. Ratings must not block the first useful rendering.
- In the current M10 contract, TVDB supplies metadata/popularity rather than an exposed user-rating source. Do not fabricate a TVDB rating. If provider support changes later, revisit the contract explicitly.

### Material and motion

Compare the retained glass surfaces and opaque artwork badges in both themes.

- Limit translucency to small functional surfaces where it helps separation.
- Test over bright, dark, and busy artwork, with an opaque fallback.
- Avoid full-page blur, constant pointer effects, and ornamental distortion.
- Use motion to preserve orientation between a selected card and its detail view, if that improves the experience.
- Respect reduced motion, visible focus, contrast, and touch targets.
- Keep labels and interaction models consistent across devices. Mobile should reorganize the hierarchy rather than shrink a desktop screenshot.
- Remote playback should state the active target clearly. Do not change Home into a controller without an explicit, understandable transition.

## 4. Execution in stages
### Stage 0 — Lumière as shipped (baseline at `e7db0ed`)

Lumière landed on 11 November 2026 (`86288f5`) and evolved through ~30 follow-up commits. Before changing behaviour or pixels, we record what shipped, what stays, what changes, and what is removed:

- **What `86288f5` and follow-ups introduced:**
  - `86288f5`: self-hosted typography (`Instrument Serif`, `Plus Jakarta Sans`, `JetBrains Mono` in `web/public/fonts/`) and dual theme (`Cinema Dark` default + `Warm Paper` light via `data-theme="light"` and `localStorage` `'ply.theme'`).
  - `1e89c25`, `c19f691`: full-bleed ambient film wash and projection-light `--tint` room glow.
  - `c7fe951`: interactive Home evening mood "lens" bar and Shuffle button.
  - `af9362b`: monochromatic rating icons and a hard-coded Rotten-Tomatoes-first priority list on Home.
  - `d257e02`: `:focus-visible` ring turned off by default (`--focus-ring: none`) behind a Settings › Details "Focus borders" switch.
  - `4972b12`: day/night theme icon toggle in the header bar.
  - `49c8c99`, `47b4c12`: 50/50 Double Bill spread (Feature I + Feature II companion) with Continue watching moved to a rail below.
  - `1e87ae1`, `e4ce567`: `.editorial-title` / `.editorial-brief` classes and strict DRY token enforcement (`web/scripts/check-tokens.mjs`).
  - `59be881`: season-row arrow focus-ring clearance.

- **Retain** Cinema Dark and Warm Paper, the self-hosted fonts, projection-light `--tint`, editorial typography and poster grids.
- **Target** desktop (Mac), tablet (iPad) and phone. Cover TV playback through the browser's cast controller. TV-browser D-pad input and scroll benchmarks, native apps, Go/API changes without explicit approval, and framework or UI kit migrations are outside this pass.
- **Baseline evidence:** mocked before screenshots and a contact sheet were captured at 390, 1280 and 1920 px in both themes. Use 390 and 1280 px for the Home comparison, and 768 px for new tablet coverage. Keep the captures outside the public repository.
- **Baseline test issues:** `npm run e2e` runs the live player test and requires a running Ply server. Use `make e2e-web` for the mocked suite. The baseline `e2e:visual` hover check matches both Double Bill Details links. Recheck it after WP3 removes the second feature.

### WP0 — Sync the spec (Gate 0)

Bring this plan and [UI-BRIEF.md](UI-BRIEF.md) into line with the handoff. Review and commit the two docs together before editing web code.

### WP1 — Focus outlines (paused)

Keep the existing Settings › Details **Focus borders** switch off by default.

### WP2 — Tablet and phone tap targets

Add `--target-min: 2.75rem` (44 px) and use it for shared buttons and chips, narrow player controls, Back, rail arrows, episode mark/play buttons, and the alphabetical jump rail. Expand the jump rail's hit areas while keeping its letters compact.

### WP3 — Home (Gate 3)

- Open the Programme with **Continue watching** on the left and **Fresh picks** beside it on desktop. Stack them in that order on narrow screens. With no queue, give Fresh picks the full width. With one entry, show a bounded landscape card on desktop and a compact row on narrow screens. Show up to four compact rows for a longer queue and expand the rest with **Show all**.
- Keep detail links and playback actions separate. Resume a paused episode at its saved position. If a queue entry has no resume position, offer the next unwatched episode when the cached data supports it.
- Default **What fits tonight?** to **Any length**. The 90-minute and 2-hour choices prioritise queue entries by their remaining time. Longer entries and entries with unknown runtimes stay available. Fresh picks are recently added, unstarted films, with versions grouped and queue titles excluded. Filter them by the full runtime and show their primary rating where available.
- Remove the full-width feature, mood lens, Shuffle, Double Bill, numbered rail prefixes, invented curation copy and the hidden geography preference. Compute live `Ends HH:MM` through the shared format helper.
- Keep **Highest rated** (primary source named, descending order, unrated titles excluded), **Under 100 minutes** (positive durations up to 6,000 seconds and live end times), **New releases** (recent release years first), **Recently added** (grouped by series), **Coming up**, and genre rails.
- Update `e2e/watched-ui.mjs`, add `e2e/home-ui.mjs`, and capture mocked before/after shots in both themes at 390 and 1280 px.

### WP4 — Opaque badges and limited glass (Gate 4)

- Allow `backdrop-filter` on the header, phone tab bar, dialogs, search palette and season-row arrows.
- Make poster and classification badges, rating chips, panel and callout cards, and the Home setup panel opaque. Use `--surface-badge` with at least 4.5:1 text contrast and shared position tokens for poster badges. Capture both bright and dark artwork in the comparison.

### WP5 — Film and series filters

- Keep sort chips visible. Put filter toggles and Minimum rating in one **Filters** menu using the shared Menu component. Show the active count visually and in the accessible label, offer **Clear filters**, and keep the state in the URL hash so Back restores it.
- Films filters are 4K, HDR, Unwatched, Under 100 min and Minimum rating. Series filters are Unwatched, In progress and Minimum rating.

### WP6 — Episode lists and mobile details

- Default to a compact list when a season exceeds 13 episodes or the viewport is narrower than 600 px. Remember an explicit Thumbnails / List preference under `ply.episode-view`.
- Keep episode numbers visible on phones, use Plus Jakarta Sans for titles, put seasons and episodes ahead of About on narrow screens, and target the active or next episode from the hero's Subtitles action.
- Keep previous/next episode links easy to reach and make **File and playback** details collapsible.

### WP7 — Cast controller (Gate 7)

- With AirPlay active, retain a controller across routes. Correct the wide-layout bottom inset and expose the device name, play/pause, 10-second back and forward, progress, audio and subtitles, and Disconnect.
- Keep skip and Stop visible in the phone player while casting. Change text subtitles without reloading the video element, persist the subtitle selection, and align bitmap subtitle handling with item details.
- At Gate 7, confirm whether this pass also adds a Google Cast sender for the existing Chromecast profile or ships AirPlay first.

### WP8 — Artwork loading, shared detail UI and type scale (Gate 8)

- Keep a fallback tile visible while an image loads and number season fallbacks. Route Play through the shared detail cache and prefetch card and next-episode details on hover/touch.
- Share detail loading, hero framing, About and title dialogs between film and series details. Consolidate duplicate Versions and Subtitles controls on the item page.
- Merge the interim font-size tokens into one ordered 11-step scale. Check the mapping with `web-check` and compare the visual captures before committing.

### WP9 — Copy, docs and validation (final gate)

- Use **Films** and **Series** in user-facing copy, use Australian English, and give empty states an action where one is available.
- Sync [DESIGN.md](DESIGN.md), [UI-BRIEF.md](UI-BRIEF.md), and this plan with the shipped behaviour.
- Run `web-check`, `web-build`, `web-test`, the mocked `make e2e-web` suite, and `e2e:visual` in both themes. Cover the desktop, tablet and phone layouts, 200% zoom, an axe audit and the cast controller. Confirm before adding an audit dependency if its licence or policy requires approval.
- Rebuild `bin/ply` using `ply-build`.

### Status (2026-12-14)

- **WP7** shipped in `3faca01` (AirPlay controller, and a Chromecast sender on Chromium). Open follow-ups: one Cast
  session per receiver while several tabs cast, the position saved while casting, and the receiver's clock offset.
- **WP8** shipped in `da4c16f`: a tile under every image until it has faded in, S01 codes on fallback season cards,
  prefetch on card hover/touch and for the next episode, Play from the detail cache (never torn down by a library
  refresh), and the 11-step type scale (before/after shots: sub-pixel changes only). Not done: the shared
  TitleAbout/TitleDialogs extraction and one Versions/Subtitles control; the item page keeps its own.
- **WP9** shipped: Films/Series copy, the axe and 200 % zoom suite (`e2e/a11y-ui.mjs`, axe-core as a dev dependency,
  MPL-2.0, approved by the owner) and the contrast fixes it found, Warm Paper shots in `e2e/visual.mjs`, and the settings tab row centred
  again once the web fonts are in. Open: the server's own sentences still say "show" (Settings → Details reads
  "Shows: TVDB" from `internal/metadata`; task titles "…movie and show details" and the schedule warning in
  `cmd/ply`), a Go change with its tests and `M8-TVDB.md`. The library grid's resize re-anchor, a row off since `0249fd5`, is
  fixed in `bcc5fcb`.

## 5. Review and verification

Keep each package in a small reviewed commit on local `main`. Request peer review through plumb and address the findings before moving to the next package. Use mocked fixtures for screenshots. Prove each behaviour fix with a regression test that fails against the mutant, with a positive control for any absence assertion. Review the Home and poster badge captures at Gates 3 and 4, the cast scope at Gate 7, the type scale at Gate 8, and validation at the final gate.
