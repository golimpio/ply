<script lang="ts">
  import {
    api,
    type EpisodeCard,
    type ItemDetail,
    type ItemSummary,
    type MovieCard,
    type TitleCard,
    type UpcomingShow,
  } from '../lib/api';
  import { useAmbient } from '../lib/ambient.svelte';
  import { detail } from '../lib/details.svelte';
  import { endsAtLabel, episodeLabel, formatDuration } from '../lib/format';
  import { byName } from '../lib/az';
  import {
    bothLists,
    byAdded,
    ensureLibrary,
    episodesOf,
    findItem,
    libraryRows,
    movies,
    titleBadge,
    type LibraryRow,
  } from '../lib/library.svelte';
  import {
    airLabel,
    crewWith,
    groupByTitle,
    onePerTitle,
    posterImg,
    prefersPosters,
    showWideImg,
    titleHref,
  } from '../lib/meta';
  import { SOURCE_NAMES, ratingScore, titleRatings } from '../lib/ratings';
  import { morph } from '../lib/nav';
  import { resource } from '../lib/resource.svelte';
  import { href } from '../lib/router.svelte';
  import { app, rescan, scan } from '../lib/state.svelte';
  import { artOf, progressOf } from '../lib/ui-types';
  import Art, { type ArtItem } from '../components/Art.svelte';
  import Icon from '../components/Icon.svelte';
  import MediaCard from '../components/MediaCard.svelte';
  import Rail from '../components/Rail.svelte';
  import Ratings from '../components/Ratings.svelte';

  $effect(() => {
    void app.libraryVersion;
    void ensureLibrary();
  });

  const continueResource = resource(() => {
    void app.libraryVersion;
    return api.continueWatching().catch(() => []);
  });
  const upcomingResource = resource(() => {
    void app.libraryVersion;
    return api.upcoming().catch(() => []);
  });

  // Curated genre showcases mixing both films and series.
  const genreResource = resource(async () => {
    void app.libraryVersion;
    try {
      const genres = await api.genres();
      const top = genres.filter((g) => g.count >= 4).sort((a, b) => b.count - a.count).slice(0, 3);
      const rails = await Promise.all(
        top.map(async (genre) => ({ genre, titles: uniqueTitles(await api.titles({ genre: genre.id })) })),
      );
      return rails.filter((r) => r.titles.length);
    } catch {
      return [];
    }
  });
  const continueItems = $derived(continueResource.data ?? []);
  const upcoming = $derived(upcomingResource.data ?? []);
  const genreRails = $derived(genreResource.data ?? []);

  // One card per title: a repeated key would stop the whole page rendering.
  function uniqueTitles(list: TitleCard[]): TitleCard[] {
    const seen = new Set<string>();
    return list.filter((t) => !seen.has(`${t.kind}:${t.id}`) && !!seen.add(`${t.kind}:${t.id}`));
  }

  // The "set up metadata" card, until someone sets a key or waves it away.
  const DISMISSED = 'ply.setup-dismissed';
  let dismissed = $state(readDismissed());
  function readDismissed(): boolean {
    try {
      return localStorage.getItem(DISMISSED) === '1';
    } catch {
      return false;
    }
  }
  function dismiss() {
    dismissed = true;
    try {
      localStorage.setItem(DISMISSED, '1');
    } catch {
      // storage unavailable: hidden for this visit only
    }
  }
  const settingsResource = resource(() => {
    void app.libraryVersion;
    return dismissed ? Promise.resolve(undefined) : api.settings().catch(() => undefined);
  });
  const settings = $derived(settingsResource.data);
  const showSetup = $derived(
    !dismissed && !!settings && !settings.tmdbKeySet && settings.metadataEnabled && !settings.metadataForcedOff,
  );

  const rows = $derived(libraryRows());
  const films = $derived(groupByTitle([...movies.rows]).sort((a, b) => byName(a.item, b.item)));
  const moviePosters = $derived(prefersPosters(films.map((g) => g.item)));

  // One deterministic feature: the newest unwatched film with a backdrop, else the newest film with
  // a backdrop, else the newest film. The page paints it at once and enriches it as its detail lands.
  const lead = $derived.by((): LibraryRow | undefined => {
    const allMovies: LibraryRow[] = movies.rows.length ? [...movies.rows] : rows.filter((i) => i.kind === 'movie');
    const newest = [...allMovies].sort(byAdded);
    return (
      newest.find((i) => !i.watched && 'backdrop' in i && i.backdrop) ??
      newest.find((i) => 'backdrop' in i && i.backdrop) ??
      newest[0]
    );
  });

  /** What the hero reads: a full row, or a film's card when its detail could not be had. */
  type HeroItem = ArtItem &
    Pick<
      ItemSummary,
      | 'id'
      | 'kind'
      | 'title'
      | 'show'
      | 'year'
      | 'season'
      | 'episode'
      | 'episodeTitle'
      | 'certification'
      | 'logo'
      | 'genres'
      | 'durationSec'
      | 'width'
      | 'height'
      | 'hdr'
      | 'progress'
      | 'watched'
    >;

  const leadId = $derived(lead?.id);
  let full = $state<{ id: number; item: ItemDetail | null }>();
  $effect(() => {
    const id = leadId;
    if (id === undefined) return;
    const ctl = new AbortController();
    const d = detail(id, ctl.signal);
    if (d.cached) full = { id, item: d.cached };
    d.fresh.then(
      (item) => {
        if (!ctl.signal.aborted) full = { id, item };
      },
      () => {
        if (!ctl.signal.aborted && full?.id !== id) full = { id, item: null };
      },
    );
    return () => ctl.abort();
  });
  // The hero paints from the library row immediately; the detail enriches it once it lands.
  const feature = $derived.by((): HeroItem | undefined => {
    if (!lead) return undefined;
    return full?.id === lead.id && full.item ? { ...full.item, watched: lead.watched, progress: lead.progress } : lead;
  });
  const featureDetail = $derived(full?.id === lead?.id ? full?.item : null);
  const featureDirector = $derived.by(() => {
    if (feature?.kind === 'episode') return '';
    const dirs = crewWith(featureDetail?.meta, ['Director']);
    return dirs.length ? dirs[0].name : '';
  });
  const featureBrief = $derived.by(() => {
    return (
      featureDetail?.meta?.overview ||
      featureDetail?.episodeInfo?.overview ||
      ('overview' in (feature ?? {}) ? (feature as { overview?: string }).overview : '') ||
      featureDetail?.meta?.tagline ||
      (feature?.genres?.length ? feature.genres.slice(0, 3).join(' · ') : '')
    );
  });
  // The hero's ratings, in the user's configured order (M10), not a hard-coded priority.
  const featureRatings = $derived.by(() => {
    const fallback = lead && 'rating' in lead ? lead : null;
    const metaObj = featureDetail?.meta ?? (lead ? { id: lead.id, kind: lead.kind, title: lead.title } : null);
    return titleRatings(metaObj, fallback);
  });

  useAmbient(() => artOf(lead)?.color);

  const isEpisode = (i: Pick<ItemSummary, 'kind'>) => i.kind === 'episode';
  const cardTitle = (i: Pick<ItemSummary, 'kind' | 'title' | 'show'>) => (isEpisode(i) ? i.show || i.title : i.title);
  const cardSub = (i: Pick<ItemSummary, 'kind' | 'season' | 'episode' | 'episodeTitle' | 'year' | 'durationSec'>) =>
    isEpisode(i) ? [episodeLabel(i.season, i.episode), i.episodeTitle] : [i.year, formatDuration(i.durationSec)];
  const resumeAt = (i: Pick<ItemSummary, 'progress' | 'durationSec'>) => (progressOf(i) > 0 ? (i.progress?.positionSec ?? 0) : 0);

  function leftLabel(i: Pick<ItemSummary, 'durationSec' | 'progress'>): string {
    const rem = Math.max((i.durationSec || 0) - (i.progress?.positionSec ?? 0), 0);
    return rem > 0 ? `${formatDuration(rem)} remaining` : 'In progress';
  }

  // Continue watching: one card per title; an in-progress episode hands off to its series' next
  // unwatched episode (the cached list) when there is one.
  const continuing = $derived.by(() => {
    const items = onePerTitle(continueItems.filter((i) => !((findItem(i.id) ?? i).progress?.watched ?? false)));
    return items.map((i) => nextUnwatched(i) ?? i);
  });
  function nextUnwatched(i: ItemSummary): ItemSummary | undefined {
    if (i.kind !== 'episode' || !i.show) return undefined;
    const eps = episodesOf(i.show).sort((a, b) => (a.season ?? 0) - (b.season ?? 0) || (a.episode ?? 0) - (b.episode ?? 0));
    const idx = eps.findIndex((e) => e.id === i.id || (e.season === i.season && e.episode === i.episode));
    if (idx < 0) return undefined;
    // The cached card lacks a few full-row fields the continue list has; the rails read none of them.
    return (eps.slice(idx + 1).find((e) => !e.watched) as ItemSummary | undefined);
  }
  const continueNote = (i: ItemSummary) => (i.kind === 'episode' && !progressOf(i) ? 'Next up' : leftLabel(i));

  const featureRemainingSec = $derived.by(() => {
    if (!feature?.durationSec) return 0;
    const pos = resumeAt(feature);
    return Math.max(feature.durationSec - pos, 60);
  });
  const featureEndsAt = $derived(endsAtLabel(featureRemainingSec));

  // The rails, honestly labelled.
  const highestRated = $derived.by(() => {
    const rated = films.map((g) => g.item).filter((m) => ratingScore(m) >= 0);
    return [...rated].sort((a, b) => ratingScore(b) - ratingScore(a) || byName(a, b)).slice(0, 30);
  });
  const highestRatedSub = $derived.by(() => {
    const first = highestRated.find((m) => m.rating);
    const src = first?.rating?.source;
    return src ? `By ${SOURCE_NAMES[src]}` : '';
  });
  const under100 = $derived.by(() => films.map((g) => g.item).filter((m) => m.durationSec > 0 && m.durationSec <= 6000));
  const newReleases = $derived.by(() => {
    const dated = films.map((g) => g.item).filter((m) => m.year);
    return [...dated].sort((a, b) => (b.year ?? 0) - (a.year ?? 0) || byName(a, b)).slice(0, 30);
  });
  // Recently added: one card per film, and one per series (a season import doesn't flood the rail).
  const recent = $derived.by(() => {
    const seenMovie = new Set<number>();
    const seenShow = new Set<string>();
    const out: LibraryRow[] = [];
    for (const r of [...rows].sort(byAdded)) {
      if (r.kind === 'episode') {
        const show = (r as EpisodeCard).show ?? '';
        if (seenShow.has(show)) continue;
        seenShow.add(show);
      } else {
        const key = (r as MovieCard).titleId ?? r.id;
        if (seenMovie.has(key)) continue;
        seenMovie.add(key);
      }
      out.push(r);
    }
    return out.slice(0, 24);
  });
</script>

{#if bothLists.error && !bothLists.loaded}
  <div class="page center">
    <p class="error">{bothLists.error}</p>
    <button class="btn" onclick={() => ensureLibrary()}>Try again</button>
  </div>
{:else if !bothLists.loaded}
  <div class="loading" aria-busy="true" aria-label="Loading the library">
    <div class="skeleton hero-sk"></div>
    <div class="row-sk">
      {#each Array(5) as _, i (i)}<div class="skeleton card-sk"></div>{/each}
    </div>
  </div>
{:else if rows.length === 0}
  <div class="page center empty">
    <h1>Nothing to watch yet</h1>
    <p class="muted">
      Start ply with <code>-media /path/to/movies</code>, then rescan. Episodes named like
      <code>Show S01E02</code> are grouped into shows.
    </p>
    <button class="btn primary" onclick={rescan} disabled={scan.running}>
      {scan.running ? 'Scanning…' : 'Rescan the library'}
    </button>
  </div>
{:else}
  <div class="home-stage">
    <!-- One deterministic editorial feature, painted from the library entry and enriched as it lands. -->
    <section class="hero">
      {#if feature}
        <a class="feature-art" href={href.item(feature.id)} onclick={morph}>
          <Art item={feature} kind="backdrop" ratio="16 / 9" label={cardTitle(feature)} sizes="100vw" eager />
        </a>

        <div class="feature-copy">
          <div class="hero-meta tabular">
            {#if isEpisode(feature)}
              {#if feature.year}<span>{feature.year}</span>{/if}
              {#if feature.year && feature.durationSec}<span>·</span>{/if}
              <span>{episodeLabel(feature.season, feature.episode)}{#if 'episodeTitle' in feature && feature.episodeTitle} — {feature.episodeTitle}{/if}</span>
              {#if feature.durationSec}<span>·</span><span>{formatDuration(feature.durationSec)}</span>{/if}
            {:else}
              {#if feature.year}<span>{feature.year}</span>{/if}
              {#if feature.year && (featureDirector || feature.durationSec)}<span>·</span>{/if}
              {#if featureDirector}<span>{featureDirector}</span>{/if}
              {#if featureDirector && feature.durationSec}<span>·</span>{/if}
              {#if feature.durationSec}<span>{formatDuration(feature.durationSec)}</span>{/if}
            {/if}
          </div>

          <a class="editorial-title-wrap" href={href.item(feature.id)} onclick={morph}>
            <h1 class="editorial-title">{cardTitle(feature)}</h1>
          </a>

          {#if featureBrief}
            <p class="editorial-brief">{featureBrief}</p>
          {/if}

          <Ratings ratings={featureRatings} />

          <div class="hero-actions">
            <a class="btn primary pill" href={href.play(feature.id, resumeAt(feature))}>
              <Icon name="play" /><span>{resumeAt(feature) ? 'Resume' : 'Play'}{#if featureEndsAt} · {featureEndsAt}{/if}</span>
            </a>
            <a class="btn pill subtle" href={href.item(feature.id)} onclick={morph}>
              <Icon name="info" /><span>Details</span>
            </a>
          </div>
        </div>
      {/if}
    </section>

    <div class="rails">
      {#if showSetup}
        <aside class="setup" aria-labelledby="setup-h">
          <div>
            <h2 id="setup-h">Posters, plots and cast for everything</h2>
            <p class="muted">Add a free TMDB key and ply fills in the details by itself, and keeps them up to date.</p>
          </div>
          <div class="setup-actions">
            <a class="btn primary" href={href.settingsTab('keys')}>Set it up</a>
            <button class="btn" onclick={dismiss}>Not now</button>
          </div>
        </aside>
      {/if}

      {#if continuing.length}
        <Rail title="Continue watching" items={continuing} key={(i) => i.id} size="wide">
          {#snippet card(i: ItemSummary)}
            <MediaCard
              item={i}
              shape="wide"
              href={href.item(i.id)}
              title={cardTitle(i)}
              note={continueNote(i)}
              sub={cardSub(i)}
            />
          {/snippet}
        </Rail>
      {/if}

      {#if highestRated.length >= 2}
        <Rail
          title="Highest rated"
          subtitle={highestRatedSub}
          items={highestRated}
          key={(m) => m.id}
          size={moviePosters ? 'poster' : 'wide'}
          more={{ href: href.movies, label: `All ${films.length}` }}
        >
          {#snippet card(m: MovieCard)}
            <MediaCard
              item={m}
              shape={moviePosters ? 'poster' : 'wide'}
              href={href.item(m.id)}
              title={m.title}
              rating={m.rating}
              sub={cardSub(m)}
            />
          {/snippet}
        </Rail>
      {/if}

      {#if under100.length >= 2}
        <Rail title="Under 100 minutes" items={under100} key={(m) => m.id} size="wide">
          {#snippet card(m: MovieCard)}
            <MediaCard
              item={m}
              shape="wide"
              href={href.item(m.id)}
              title={m.title}
              rating={m.rating}
              note={endsAtLabel(m.durationSec)}
              sub={cardSub(m)}
            />
          {/snippet}
        </Rail>
      {/if}

      {#if newReleases.length >= 2}
        <Rail title="New releases" items={newReleases} key={(m) => m.id} size="wide">
          {#snippet card(m: MovieCard)}
            <MediaCard item={m} shape="wide" href={href.item(m.id)} title={m.title} rating={m.rating} sub={cardSub(m)} />
          {/snippet}
        </Rail>
      {/if}

      <Rail title="Recently added" items={recent} key={(i) => i.id}>
        {#snippet card(i: LibraryRow)}
          <MediaCard item={i} href={href.item(i.id)} title={cardTitle(i)} rating={'rating' in i ? i.rating : null} sub={cardSub(i)} />
        {/snippet}
      </Rail>

      <Rail title="Coming up" items={upcoming} key={(u) => u.titleId}>
        {#snippet card(u: UpcomingShow)}
          <MediaCard
            img={showWideImg(u, episodesOf(u.show)[0])}
            href={href.show(u.show)}
            title={u.show}
            label={u.show}
            note={airLabel(u.nextAirDate)}
            sub={u.nextEpisode
              ? [episodeLabel(u.nextEpisode.season, u.nextEpisode.episode), u.nextEpisode.name]
              : ['New episode']}
          />
        {/snippet}
      </Rail>

      {#each genreRails as r (r.genre.id)}
        <Rail
          title={r.genre.name}
          items={r.titles.slice(0, 30)}
          key={(t) => `${t.kind}:${t.id}`}
          size="poster"
          more={{ href: href.genre(r.genre.id), label: `All ${r.genre.count}` }}
        >
          {#snippet card(t: TitleCard)}
            <MediaCard shape="poster" img={posterImg(t)} href={titleHref(t)} title={t.title} rating={t.rating} sub={[t.year || '']} watch={titleBadge(t)} />
          {/snippet}
        </Rail>
      {/each}
    </div>
  </div>
{/if}

<style>
  .home-stage {
    padding-top: calc(var(--bar-h) + env(safe-area-inset-top));
  }

  /* One editorial feature over the rails. */
  .hero {
    padding: clamp(var(--space-1750), 3.5vw, var(--space-2750)) var(--gutter) var(--shelf-pad-y);
  }
  .feature-art {
    position: relative;
    display: block;
    height: clamp(220px, 20vw, 260px);
    width: 100%;
    overflow: hidden;
    border-radius: var(--radius);
    background: var(--surface-control);
    box-shadow: var(--ring-hairline);
    margin-bottom: var(--space-1150);
  }
  .feature-art :global(.picture) {
    height: 100% !important;
    width: 100% !important;
    aspect-ratio: unset !important;
  }
  .feature-art :global(img) {
    height: 100% !important;
    width: 100% !important;
    object-fit: cover !important;
    transition: transform var(--motion-progress) var(--ease);
  }
  .feature-art:hover :global(img) {
    transform: scale(1.03);
  }
  .feature-copy {
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .hero-meta {
    display: flex;
    flex-wrap: wrap;
    align-items: baseline;
    gap: var(--space-0450);
    font-family: var(--font-mono);
    font-size: var(--fs-2xs-2);
    letter-spacing: 0.04em;
    color: var(--text-muted);
    text-transform: uppercase;
    margin-bottom: var(--space-0450);
  }
  .hero :global(.ratings) {
    margin: 0 0 var(--space-1250) 0;
  }
  .hero-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-0750);
  }
  .hero-actions :global(.icon) {
    width: 0.95rem;
    height: 0.95rem;
  }

  .rails {
    padding-bottom: var(--space-4000);
    position: relative;
  }
  .setup {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-1000) var(--space-2000);
    margin: var(--space-1500) var(--gutter) var(--space-2250);
    padding: var(--space-1100) var(--space-1250);
    background:
      radial-gradient(120% 140% at 0% 0%, color-mix(in oklab, var(--accent) 16%, transparent), transparent 60%),
      var(--surface-panel);
    border: 1px solid var(--line);
    border-radius: var(--radius-lg);
    backdrop-filter: var(--glass-blur);
  }
  .setup h2 {
    margin-bottom: var(--space-0200);
  }
  .setup p {
    margin: 0;
    max-width: 52ch;
  }
  .setup-actions {
    display: flex;
    gap: var(--space-0600);
  }
  .empty {
    max-width: 34rem;
    margin: 0 auto;
  }
  .loading {
    padding: 0 0 var(--space-4000);
  }
  .hero-sk {
    height: min(62vh, 48vw);
  }
  .row-sk {
    display: flex;
    gap: var(--space-1100);
    padding: var(--space-2250) var(--gutter) 0;
    overflow: hidden;
  }
  .card-sk {
    flex: 0 0 clamp(220px, 22vw, 320px);
    aspect-ratio: 16 / 9;
  }
  @media (max-width: 600px) {
    .rails {
      padding-bottom: var(--space-6000);
    }
    .hero-sk {
      height: 56vh;
    }
  }
</style>
