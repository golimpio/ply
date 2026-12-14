<script lang="ts">
  import { MediaQuery } from 'svelte/reactivity';
  import {
    api,
    type EpisodeCard,
    type ItemSummary,
    type MovieCard,
    type TitleCard,
    type UpcomingShow,
  } from '../lib/api';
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
    groupByTitle,
    onePerTitle,
    posterImg,
    prefersPosters,
    showWideImg,
    titleHref,
  } from '../lib/meta';
  import { SOURCE_NAMES, ratingScore } from '../lib/ratings';
  import { resource } from '../lib/resource.svelte';
  import { href } from '../lib/router.svelte';
  import { app, rescan, scan } from '../lib/state.svelte';
  import Icon from '../components/Icon.svelte';
  import MediaCard from '../components/MediaCard.svelte';
  import Rail from '../components/Rail.svelte';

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

  const isEpisode = (i: Pick<ItemSummary, 'kind'>) => i.kind === 'episode';
  const cardTitle = (i: Pick<ItemSummary, 'kind' | 'title' | 'show'>) => (isEpisode(i) ? i.show || i.title : i.title);
  const cardSub = (i: Pick<ItemSummary, 'kind' | 'season' | 'episode' | 'episodeTitle' | 'year' | 'durationSec'>) =>
    isEpisode(i) ? [episodeLabel(i.season, i.episode), i.episodeTitle] : [i.year, formatDuration(i.durationSec)];
  type ResumeItem = ItemSummary | EpisodeCard;
  const resumeAt = (i: ResumeItem) => i.progress?.watched ? 0 : (i.progress?.positionSec ?? 0);
  const remaining = (i: ResumeItem) => Math.max(i.durationSec - resumeAt(i), 0);
  const continueNote = (i: ResumeItem) =>
    isEpisode(i) && !resumeAt(i) ? 'Next up' : remaining(i) ? `${formatDuration(remaining(i))} remaining` : 'In progress';

  // Keep a paused episode in the queue. An entry without a resume point can advance to the next episode.
  const continuing = $derived.by(() => {
    const items = onePerTitle(continueItems.filter((i) => !((findItem(i.id) ?? i).progress?.watched ?? false)));
    const next = items.map((i) => nextUnwatched(i) ?? i);
    const seen = new Set<number>();
    return next.filter((i) => !seen.has(i.id) && !!seen.add(i.id));
  });
  function nextUnwatched(i: ItemSummary): EpisodeCard | undefined {
    if (i.kind !== 'episode' || !i.show || resumeAt(i) > 0) return undefined;
    const eps = episodesOf(i.show).sort((a, b) => (a.season ?? 0) - (b.season ?? 0) || (a.episode ?? 0) - (b.episode ?? 0));
    const idx = eps.findIndex((e) => e.id === i.id || (e.season === i.season && e.episode === i.episode));
    if (idx < 0) return undefined;
    return eps.slice(idx + 1).find((e) => !e.watched);
  }
  const desktop = new MediaQuery('min-width: 800px');
  const timeOptions = [
    { minutes: 0, label: 'Any length' },
    { minutes: 90, label: '90 min' },
    { minutes: 120, label: '2 hours' },
  ];
  let timeLimit = $state(0);
  const resumePreviewCount = 4;
  let showAll = $state(false);
  const visibleCount = $derived(showAll ? continuing.length : resumePreviewCount);
  const fitsTime = (seconds: number) => timeLimit === 0 || (seconds > 0 && seconds <= timeLimit * 60);
  const fitsQueue = $derived(continuing.filter((i) => fitsTime(remaining(i))));
  const restOfQueue = $derived(continuing.filter((i) => !fitsTime(remaining(i))));
  const freshPicks = $derived.by(() => {
    const queuedIds = new Set(continueItems.map((i) => i.id));
    const queuedTitles = new Set(continueItems.flatMap((i) => i.kind === 'movie' && i.titleId ? [i.titleId] : []));
    return films.map((g) => g.item)
      .filter((m) => !m.watched && !m.progress?.positionSec && !queuedIds.has(m.id) && !(m.titleId && queuedTitles.has(m.titleId)) && fitsTime(m.durationSec))
      .sort(byAdded)
      .slice(0, continuing.length ? 4 : 6);
  });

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

{#snippet resumeList(items: ResumeItem[], label: string)}
  <ul class="resume-list" aria-label={label}>
    {#each items as item (item.id)}
      {@const position = resumeAt(item)}
      {@const action = position ? 'Resume' : 'Play'}
      {@const title = cardTitle(item)}
      {@const playLabel = isEpisode(item) ? `${title} ${episodeLabel(item.season, item.episode)}` : title}
      {@const single = continuing.length === 1 && desktop.current}
      <li class="resume-item" class:single>
        <MediaCard
          {item}
          compact={!single}
          href={href.item(item.id)}
          {title}
          sub={single || isEpisode(item) ? [continueNote(item), ...cardSub(item)] : continueNote(item)}
        />
        <a class="btn resume-play" class:icon={!single} class:primary={single} href={href.play(item.id, position)} aria-label={`${action} ${playLabel}`}>
          <Icon name="play" />
          {#if single}{action}{/if}
        </a>
      </li>
    {/each}
  </ul>
{/snippet}

{#if bothLists.error && !bothLists.loaded}
  <div class="page center">
    <p class="error">{bothLists.error}</p>
    <button class="btn" onclick={() => ensureLibrary()}>Try again</button>
  </div>
{:else if !bothLists.loaded}
  <div class="home-stage" aria-busy="true" aria-label="Loading the library">
    <div class="programme">
      <ul class="picks-list" aria-hidden="true">
        {#each Array(4) as _, i (i)}<li class="skeleton card-sk"></li>{/each}
      </ul>
    </div>
  </div>
{:else if rows.length === 0}
  <div class="page center empty">
    <h1>Nothing to watch yet</h1>
    <p class="muted">
      Start ply with <code>-media /path/to/films</code>, then rescan. Episodes named like
      <code>Show S01E02</code> are grouped into series.
    </p>
    <button class="btn primary" onclick={rescan} disabled={scan.running}>
      {scan.running ? 'Scanning…' : 'Rescan the library'}
    </button>
  </div>
{:else}
  <div class="home-stage">
    <section class="programme" aria-labelledby="programme-heading">
      <header class="programme-header">
        <h1 id="programme-heading">What fits tonight?</h1>
        <div class="chips" role="group" aria-label="Time available">
          {#each timeOptions as option (option.minutes)}
            <button class="chip" type="button" aria-pressed={timeLimit === option.minutes} onclick={() => (timeLimit = option.minutes)}>
              {option.label}
            </button>
          {/each}
        </div>
      </header>
      <div class="programme-columns" class:has-resume={continuing.length > 0}>
        {#if continuing.length}
          <section class="resume" aria-labelledby="resume-heading">
            <header class="resume-header">
              <h2 id="resume-heading">Continue watching</h2>
              {#if continuing.length > resumePreviewCount}
                <button class="chip" type="button" aria-expanded={showAll} aria-controls="continue-watching-list" onclick={() => (showAll = !showAll)}>
                  {showAll ? 'Show fewer' : `Show all ${continuing.length}`}
                </button>
              {/if}
            </header>
            <div id="continue-watching-list">
              {#if fitsQueue.length}
                {@render resumeList(fitsQueue.slice(0, visibleCount), 'Continue watching')}
              {/if}
              {#if restOfQueue.length && fitsQueue.length < visibleCount}
                <h3 class="resume-other">Other titles in progress</h3>
                {@render resumeList(restOfQueue.slice(0, visibleCount - fitsQueue.length), 'Other titles in progress')}
              {/if}
            </div>
          </section>
        {/if}

        <section class="picks" aria-labelledby="picks-heading">
          <h2 id="picks-heading">Fresh picks</h2>
          {#if freshPicks.length}
            <ul class="picks-list">
              {#each freshPicks as item (item.id)}
                <li>
                  <MediaCard
                    {item}
                    shape="poster"
                    href={href.item(item.id)}
                    title={item.title}
                    rating={item.rating}
                    sub={cardSub(item)}
                    sizes={continuing.length
                      ? '(max-width: 799px) 50vw, (max-width: 1023px) 28vw, 16vw'
                      : '(max-width: 1023px) 50vw, 16vw'}
                  />
                </li>
              {/each}
            </ul>
          {:else}
            <p class="muted" role="status">{timeLimit ? 'No unstarted films fit this time limit.' : 'No unstarted films in your library.'}</p>
          {/if}
        </section>
      </div>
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

  .programme {
    padding: var(--shelf-pad-y) var(--gutter);
  }

  .programme-header,
  .resume-header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-0750);
  }

  .programme-header {
    margin-bottom: var(--space-1500);
  }

  .programme-columns {
    display: grid;
    align-items: start;
    gap: var(--space-1500) var(--space-2000);
  }

  .resume-header,
  .picks h2 {
    margin-bottom: var(--space-0750);
  }

  .resume-list,
  .picks-list {
    list-style: none;
    padding: 0;
    margin: 0;
  }

  .resume-item {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    gap: var(--space-0750);
    padding-block: var(--space-0550);
  }

  .resume-item + .resume-item {
    border-top: 1px solid var(--line);
  }

  .resume-item.single {
    grid-template-columns: minmax(0, 1fr);
    max-width: 24rem;
    padding-block: 0;
  }

  .resume-play {
    justify-self: start;
  }

  .resume-other {
    margin-top: var(--space-0750);
    padding-top: var(--space-0750);
    border-top: 1px solid var(--line);
    color: var(--text-muted);
    font-family: var(--font-text);
    font-size: var(--fs-sm);
    font-weight: var(--fw-regular);
  }

  .picks-list {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: var(--space-1000);
  }

  .card-sk {
    aspect-ratio: 2 / 3;
  }

  @media (min-width: 800px) {
    .programme-columns.has-resume {
      grid-template-columns: minmax(18rem, 2fr) minmax(0, 5fr);
    }

    .has-resume .picks {
      border-left: 1px solid var(--line);
      padding-left: var(--space-2000);
    }
  }

  @media (min-width: 1024px) {
    .picks-list {
      grid-template-columns: repeat(6, minmax(0, 1fr));
    }

    .has-resume .picks-list {
      grid-template-columns: repeat(4, minmax(0, 1fr));
    }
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
      var(--surface-raised);
    border: 1px solid var(--line);
    border-radius: var(--radius-lg);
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
  @media (max-width: 600px) {
    .rails {
      padding-bottom: var(--space-6000);
    }
  }
</style>
