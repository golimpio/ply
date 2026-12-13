<script lang="ts">
  import { api, ApiError, type EpisodeCard, type EpisodeOrder, type Subtitle } from '../lib/api';
  import { messageOf } from '../lib/errors';
  import { useAmbient } from '../lib/ambient.svelte';
  import { episodeLabel, formatDuration, plural, seasonLabel } from '../lib/format';
  import { ensureEpisodes, episodes as episodeList, episodesOf, markWatched, showMeta, showsOf, type WatchTarget } from '../lib/library.svelte';
  import { backdropOf, CREDIT_LINES, crewWith, logoSrc, posterImg, titleCollections, yearSpan } from '../lib/meta';
  import { morph } from '../lib/nav';
  import { ensureRatingPrefs, ratingPrefs } from '../lib/ratingprefs.svelte';
  import { orderShown, titleRatings } from '../lib/ratings';
  import { href, redirect } from '../lib/router.svelte';
  import { resource } from '../lib/resource.svelte';
  import { app } from '../lib/state.svelte';
  import { artOf, progressOf } from '../lib/ui-types';
  import { countEpisodes, countsBadge, showCounts, WATCHED } from '../lib/watched';
  import Art from '../components/Art.svelte';
  import BackButton from '../components/BackButton.svelte';
  import Badges from '../components/Badges.svelte';
  import CollectionsSection from '../components/CollectionsSection.svelte';
  import ExtrasSection from '../components/ExtrasSection.svelte';
  import EditTitle from '../components/EditTitle.svelte';
  import FixMatch from '../components/FixMatch.svelte';
  import Hero from '../components/Hero.svelte';
  import HeroTitle from '../components/HeroTitle.svelte';
  import Icon from '../components/Icon.svelte';
  import Menu from '../components/Menu.svelte';
  import CreditRails from '../components/CreditRails.svelte';
  import SubtitleManager from '../components/SubtitleManager.svelte';
  import Rating from '../components/Rating.svelte';
  import Ratings from '../components/Ratings.svelte';
  import SeasonRow, { type SeasonCard } from '../components/SeasonRow.svelte';
  import SourceBadge from '../components/SourceBadge.svelte';
  import TrailerButton from '../components/TrailerButton.svelte';
  import WatchBadge from '../components/WatchBadge.svelte';

  let { show, season }: { show: string; season?: number } = $props();

  $effect(() => {
    void app.libraryVersion;
    void ensureEpisodes();
  });

  // The show's metadata and season details; the episodes come from the cached
  // library, so the page paints before this arrives (and without it).
  const detail = resource(() => {
    void app.libraryVersion;
    return api.show(show);
  });

  const entry = $derived(showsOf(episodesOf(show))[0]);
  // Regular seasons first, specials last: the row's order, and the one "next up" looks in.
  const seasonOrder = (s: number | undefined) => s || Infinity;
  const episodes = $derived(
    [...episodesOf(show)].sort((a, b) => seasonOrder(a.season) - seasonOrder(b.season) || (a.episode ?? 0) - (b.episode ?? 0)),
  );
  const seasons = $derived([...new Set(episodes.map((e) => e.season ?? 0))]);
  // Next up: the first started-but-unfinished episode, else the first unwatched one.
  const next = $derived(
    episodes.find((e) => progressOf(e) > 0) ?? episodes.find((e) => !e.watched) ?? episodes[0],
  );
  const current = $derived(season !== undefined && seasons.includes(season) ? season : (next?.season ?? seasons[0]));
  const list = $derived(episodes.filter((e) => (e.season ?? 0) === current));

  // The episode list's view: thumbnails or a compact text list. The user's choice is remembered; with
  // none, a long season (over 13) or a narrow screen reads as a list.
  const EPISODE_VIEW = 'ply.episode-view';
  let view = $state<'thumbnails' | 'list' | null>(readEpisodeView());
  let narrow = $state(false);
  function readEpisodeView(): 'thumbnails' | 'list' | null {
    try {
      const v = localStorage.getItem(EPISODE_VIEW);
      return v === 'thumbnails' || v === 'list' ? v : null;
    } catch {
      return null;
    }
  }
  function setEpisodeView(v: 'thumbnails' | 'list') {
    view = v;
    try {
      localStorage.setItem(EPISODE_VIEW, v);
    } catch {
      // storage unavailable: kept for this visit only
    }
  }
  const listMode = $derived(view === 'list' || (view === null && (list.length > 13 || narrow)));
  $effect(() => {
    const mq = window.matchMedia('(max-width: 600px)');
    narrow = mq.matches;
    const on = (e: MediaQueryListEvent) => (narrow = e.matches);
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  });

  const meta = $derived(detail.data?.meta);
  const summary = $derived(detail.data ?? showMeta(show));
  const seasonInfo = $derived(detail.data?.seasons.find((s) => s.season === current));
  const seasonName = (n: number) => detail.data?.seasons.find((s) => s.season === n)?.name || seasonLabel(n);

  // The seasons' posters; one with none of its own has the show's, with its name over it. The
  // counts are the cached episodes' (lib/watched), so a mark shows on the cards at once.
  const showPoster = $derived(posterImg(summary) ?? posterImg(meta));
  const seasonCards = $derived<SeasonCard[]>(
    seasons.map((n) => {
      const own = posterImg(detail.data?.seasons.find((s) => s.season === n));
      const counts = countEpisodes(episodes.filter((e) => (e.season ?? 0) === n));
      return { season: n, name: seasonName(n), poster: own ?? showPoster, fallback: !own, episodes: counts.episodeCount, badge: countsBadge(counts) };
    }),
  );
  const currentCounts = $derived(countEpisodes(list));
  const seasonDone = $derived(currentCounts.episodeCount > 0 && currentCounts.watchedEpisodes === currentCounts.episodeCount);
  const totals = $derived(showCounts(episodes));
  const showDone = $derived(totals.episodeCount > 0 && totals.watchedEpisodes === totals.episodeCount);
  const showBadge = $derived(countsBadge(totals));
  // Another season: in place of this one in the history, the page left where it is scrolled to.
  const selectSeason = (n: number) => redirect(href.show(show, n));
  const logo = $derived(logoSrc(meta));
  const years = $derived(yearSpan(meta, summary?.year));
  const collections = $derived(titleCollections(meta));
  const ratings = $derived(titleRatings(meta, summary));
  // An episode's own rating (IMDb), when the settings show that source.
  const epRating = (e: EpisodeCard) => orderShown(e.ratings ?? [], ratingPrefs.shown)[0];
  $effect(() => {
    void app.libraryVersion;
    if (list.some((e) => e.ratings?.length)) void ensureRatingPrefs();
  });
  const credits = $derived(CREDIT_LINES.map((l) => ({ ...l, people: crewWith(meta, l.jobs) })).filter((l) => l.people.length));
  const needsReview = $derived(!!(meta?.needsReview ?? summary?.needsReview));

  let fixing = $state(false);
  let editing = $state(false);
  let managingSubs = $state(false);
  let nextSubs = $state<Subtitle[]>([]);
  let notice = $state('');

  $effect(() => {
    if (managingSubs && next) {
      void api.item(next.id).then((d) => {
        nextSubs = d.subtitles ?? [];
      });
    }
  });

  // Marking: one at a time; the cards and counts change at once and go back on an error, which is
  // said next to what was pressed (the hero's button, or the season's).
  let marking = $state(false);
  let markError = $state<{ at: 'show' | 'season'; text: string }>();
  // The buttons stay enabled (aria-disabled) while a mark is on its way, so that the focus stays on
  // the one pressed; a press meanwhile does nothing.
  async function mark(t: WatchTarget, watched: boolean, at: 'show' | 'season') {
    if (marking) return;
    // The season shown follows the next episode until one is chosen: keep it where it is.
    if (season === undefined && current !== undefined) redirect(href.show(show, current));
    marking = true;
    markError = undefined;
    try {
      await markWatched(t, watched);
    } catch (e) {
      const why = messageOf(e);
      markError = { at, text: `Couldn’t mark ${watched ? 'it as watched' : 'it as unwatched'}: ${why}` };
    } finally {
      marking = false;
    }
  }
  const seasonWord = (n: number) => (n === 0 ? 'specials' : 'season');

  async function refresh() {
    notice = '';
    try {
      await api.refreshShow(show);
      notice = 'Fetching the latest details. They appear here in a moment.';
      setTimeout(() => app.libraryVersion++, 4000);
    } catch (e) {
      notice = messageOf(e);
    }
  }

  // A show from TVDB can be numbered in another of TVDB's orders: every season is mapped again.
  const ORDERS: [EpisodeOrder, string][] = [
    ['aired', 'Aired'],
    ['dvd', 'DVD'],
    ['absolute', 'Absolute'],
  ];
  // Once changed here, the order is what the last PATCH answered: a fetch of the page that started
  // before it (or is still on its way) can't snap the picker back, or swallow a change back. It is
  // about the show's match at the time only: a new match (another TVDB show, or TMDB and back, which
  // keep the title's id) starts at the server's order again, which the match resets to aired. The
  // match of a show is fixed from this page (any other page remounts it), so opening the Fix dialog
  // drops it.
  let changed = $state<EpisodeOrder>();
  const order = $derived(meta?.source === 'tvdb' ? (changed ?? meta.episodeOrder ?? 'aired') : undefined);
  $effect(() => {
    if (fixing) changed = undefined;
  });
  let ordering = $state(false);
  let orderNote = $state('');
  let orderError = $state('');

  async function changeOrder(e: Event & { currentTarget: HTMLSelectElement }) {
    const select = e.currentTarget;
    const next = select.value as EpisodeOrder;
    if (!meta || next === order) return;
    const was = order ?? 'aired';
    ordering = true;
    orderNote = '';
    orderError = '';
    try {
      const t = await api.patchTitle(meta.id, { episodeOrder: next });
      changed = t.episodeOrder ?? next;
      const n = t.unmapped ?? 0;
      if (n > 0) orderNote = n === 1 ? '1 episode doesn’t fit this order.' : `${n} episodes don’t fit this order.`;
      app.libraryVersion++; // the episodes are numbered anew: the seasons, the list and the library
    } catch (err) {
      select.value = was;
      if (err instanceof ApiError && err.status === 502) orderError = 'TVDB can’t be reached right now.';
      else orderError = messageOf(err);
    } finally {
      ordering = false;
    }
  }

  const menu = $derived([
    {
      label: 'Fix the match',
      run: (): void => {
        fixing = true;
      },
    },
    {
      label: 'Edit details',
      run: (): void => {
        editing = true;
      },
      hidden: !meta,
    },
    {
      label: 'Manage subtitles',
      run: (): void => {
        managingSubs = true;
      },
      hidden: !next,
    },
    { label: 'Refresh details', run: refresh },
  ]);

  useAmbient(() => artOf(entry?.cover)?.color);

  const resumeAt = (e: EpisodeCard) => (progressOf(e) > 0 ? (e.progress?.positionSec ?? 0) : 0);
  const status: Record<string, string> = {
    'Returning Series': 'Still running',
    Ended: 'Ended',
    Canceled: 'Cancelled',
    'In Production': 'In production',
  };
</script>

{#if episodeList.error && !episodeList.loaded}
  <div class="page"><BackButton /><p class="error">{episodeList.error}</p></div>
{:else if !episodeList.loaded}
  <div class="skeleton hero-sk" aria-busy="true"></div>
{:else if !entry}
  <div class="page center">
    <h1>No episodes of “{show}”</h1>
    <p><a href={href.shows}>Back to all series</a></p>
  </div>
{:else}
  <Hero item={entry.cover} img={backdropOf(summary) ?? undefined} label={show} landing>
    <BackButton />
    <HeroTitle title={meta?.title || show} {logo} />
    {#if meta?.tagline}<p class="tagline">{meta.tagline}</p>{/if}
    <div class="meta">
      {#if years}<span>{years}</span>{/if}
      {#if meta?.certification}<span class="cert">{meta.certification}</span>{/if}
      <span>{plural(seasons.filter((s) => s !== 0).length || seasons.length, 'season')}</span>
      <span>{plural(totals.episodeCount, 'episode')}</span>
      {#if showBadge}<WatchBadge badge={showBadge} />{/if}
      {#if meta?.status && status[meta.status]}<span>{status[meta.status]}</span>{/if}
      {#if meta}<SourceBadge source={meta.source} />{/if}
    </div>
    <Ratings {ratings} />
    <div class="hero-actions">
      {#if next}
        <a class="btn primary" href={href.play(next.id, resumeAt(next))}>
          <Icon name="play" />
          {resumeAt(next) ? 'Resume' : 'Play'}
          {episodeLabel(next.season, next.episode)}
        </a>
        <button class="btn" onclick={() => (managingSubs = true)}>
          <Icon name="cc" />Subtitles
        </button>
      {/if}
      {#if meta}{#key meta.id}<TrailerButton titleId={meta.id} />{/key}{/if}
      <span class="pair">
        <button class="btn" aria-disabled={marking} onclick={() => mark({ show }, !showDone, 'show')}>
          <Icon name="check" />{showDone ? 'Mark series as unwatched' : 'Mark series as watched'}
        </button>
        <Menu items={menu} />
      </span>
    </div>
  </Hero>

  <!-- Busy until the details are in: a scroll restored on Back waits for them (lib/router). -->
  <div class="body detail-body" aria-busy={!detail.data && !detail.error}>
    {#if needsReview}
      <div class="review-note" role="note">
        <Icon name="alert" />
        <p>This might not be the right series.</p>
        <button class="btn" onclick={() => (fixing = true)}>Check the match</button>
      </div>
    {/if}
    {#if notice}<p class="muted notice" role="status">{notice}</p>{/if}
    {#if markError?.at === 'show'}<p class="error notice" role="alert">{markError.text}</p>{/if}

    {#if meta?.overview || summary?.overview || meta?.genres.length || credits.length}
      <section class="about">
        <div class="about-main">
          {#if meta?.overview || summary?.overview}<p class="title-overview">{meta?.overview || summary?.overview}</p>{/if}
          {#if meta?.genres.length}
            <ul class="genres" aria-label="Genres">
              {#each meta.genres as g (g.id)}<li><a class="chip" href={href.genre(g.id)}>{g.name}</a></li>{/each}
            </ul>
          {/if}
        </div>
        {#if credits.length}
          <div class="about-side">
            <dl class="credits">
              {#each credits as line (line.label)}
                <dt>{line.people.length > 1 ? line.plural : line.label}</dt>
                <dd>
                  {#each line.people as p, i (p.personId)}{#if i}{', '}{/if}<a class="link" href={href.person(p.personId)}>{p.name}</a>{/each}
                </dd>
              {/each}
            </dl>
          </div>
        {/if}
      </section>
    {/if}

    <section class="season">
      <div class="season-top" class:solo={seasons.length === 1}>
        <SeasonRow
          seasons={seasonCards}
          selected={current}
          onselect={selectSeason}
          panel="season-panel"
          label={show}
          ready={!!detail.data || !!detail.error}
        />
        <div class="season-head">
          <h2>{seasonName(current)}</h2>
          {#if seasons.length === 1}<span class="muted">{plural(currentCounts.episodeCount, 'episode')}</span>{/if}
          <button
            class="btn"
            aria-disabled={marking || !list.length}
            onclick={() => list.length && mark({ show, season: current }, !seasonDone, 'season')}
          >
            <Icon name="check" />{`Mark ${seasonWord(current)} as ${seasonDone ? 'unwatched' : 'watched'}`}
          </button>
          <div class="view-toggle" role="radiogroup" aria-label="Episode view">
            <button class="chip" role="radio" aria-checked={!listMode} onclick={() => setEpisodeView('thumbnails')}>Thumbnails</button>
            <button class="chip" role="radio" aria-checked={listMode} onclick={() => setEpisodeView('list')}>List</button>
          </div>
          {#if order}
            <!-- The order the season is read in: with the season shown, not a card of its own above the
                 row. It maps every season again, so it is described in words for a screen reader. -->
            <div class="order">
              <label for="episode-order">Episode order</label>
              <select id="episode-order" class="settings-input" value={order} disabled={ordering} aria-describedby="episode-order-hint" onchange={changeOrder}>
                {#each ORDERS as [value, label] (value)}<option {value}>{label}</option>{/each}
              </select>
              <span id="episode-order-hint" class="sr-only" role="status">
                {ordering ? 'Numbering the episodes again…' : 'How your files are numbered: as aired, as on DVD, or straight through.'}
              </span>
            </div>
          {/if}
        </div>
      </div>
      {#if orderError}<p class="error order-msg" role="alert">{orderError}</p>{/if}
      {#if orderNote}<p class="muted order-msg" role="status">{orderNote}</p>{/if}
      {#if markError?.at === 'season'}<p class="error mark-error" role="alert">{markError.text}</p>{/if}
      {#if seasonInfo?.overview}<p class="muted season-overview">{seasonInfo.overview}</p>{/if}

      <ol
        class="episodes"
        class:list={listMode}
        id="season-panel"
        role={seasons.length > 1 ? 'tabpanel' : undefined}
        aria-labelledby={seasons.length > 1 ? `season-tab-${current}` : undefined}
      >
        {#each list as ep (ep.id)}
          {@const p = progressOf(ep)}
          {@const r = epRating(ep)}
          {@const what = `Mark ${ep.episode ? episodeLabel(ep.season, ep.episode) : ep.episodeTitle || ep.title} as ${ep.watched ? 'unwatched' : 'watched'}`}
          <li>
            <a class="ep" class:list={listMode} href={href.item(ep.id)} onclick={morph}>
              {#if !listMode}
                <div class="thumb">
                  <Art item={ep} label={show} sizes="(max-width: 600px) 7.5rem, 13rem" />
                  {#if p > 0}<div class="bar"><span style:width="{p * 100}%"></span></div>{/if}
                  {#if ep.watched}<span class="watched"><WatchBadge badge={WATCHED} /></span>{/if}
                </div>
              {/if}
              <div class="text">
                <div class="line">
                  <span class="num tabular">{ep.episode ?? ''}</span>
                  <span class="title truncate">{ep.episodeTitle || `Episode ${ep.episode ?? ''}`.trim()}</span>
                </div>
                <div class="meta small">
                  {#if ep.durationSec}<span>{formatDuration(ep.durationSec)}</span>{/if}
                  {#if r}<Rating entry={r} compact />{/if}
                  <span class="badges"><Badges item={ep} notable /></span>
                </div>
                {#if ep.overview && !listMode}<p class="ep-overview">{ep.overview}</p>{/if}
              </div>
            </a>
            <button class="btn icon mark" class:on={ep.watched} aria-disabled={marking} aria-label={what} title={what} onclick={() => mark({ item: ep }, !ep.watched, 'season')}>
              <Icon name="check" />
            </button>
            <a class="btn icon play" href={href.play(ep.id, resumeAt(ep))} aria-label="Play {episodeLabel(ep.season, ep.episode)}">
              <Icon name="play" />
            </a>
          </li>
        {/each}
      </ol>
    </section>

    <CollectionsSection {collections} />

    {#if meta}
      {#key meta.id}<ExtrasSection titleId={meta.id} />{/key}
    {/if}
  </div>

  {#if meta?.cast.length || meta?.crew.length}
    <div class="cast">
      <CreditRails {meta} />
    </div>
  {/if}

  <FixMatch bind:open={fixing} kind="series" {show} query={show} matched={!!meta && meta.matchState !== 'unmatched'} />
  {#if meta}<EditTitle bind:open={editing} {meta} />{/if}
  {#if next}
    <SubtitleManager
      bind:open={managingSubs}
      itemId={next.id}
      title={meta?.title || show}
      isEpisode={true}
      show={show}
      season={next.season ?? undefined}
      episode={next.episode ?? undefined}
      subtitles={nextSubs}
      onchange={(newSubs) => {
        nextSubs = newSubs;
      }}
    />
  {/if}
{/if}

<style>
  .cast {
    padding-bottom: var(--space-4000);
  }
  .body:last-child {
    padding-bottom: var(--space-4000);
  }
  .notice {
    margin: 0;
  }
  .order {
    display: flex;
    align-items: center;
    gap: var(--space-0750);
    margin-inline-start: auto;
  }
  .order label {
    font-family: var(--font-mono);
    font-size: var(--fs-xs);
    letter-spacing: var(--tracking-wider);
    text-transform: uppercase;
    color: var(--text-faint);
  }
  .order select:disabled {
    opacity: 0.6;
  }
  .order-msg {
    margin: var(--space-0750) 0 0;
  }
  .season {
    padding-bottom: var(--shelf-pad-y);
  }
  .season-top {
    display: grid;
    row-gap: var(--space-2500);
    column-gap: var(--space-1250);
    min-width: 0;
  }
  /* One season: its card beside its name and button, not a row with one card in it. */
  .season-top.solo {
    grid-template-columns: auto minmax(0, 1fr);
    align-items: center;
  }
  .solo .season-head {
    flex-direction: column;
    align-items: flex-start;
    gap: var(--space-0400);
  }
  .solo .season-head button {
    margin-top: var(--space-0600);
  }
  /* Beside a lone card the head is a column: the order goes under its button, not across the page. */
  .solo .order {
    margin-inline-start: 0;
    margin-top: var(--space-0400);
  }
  .season-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-0500) var(--space-1000);
  }
  .season-head h2 {
    margin: 0;
  }
  .view-toggle {
    display: flex;
    gap: var(--space-0500);
  }
  .mark-error {
    margin: var(--space-0750) 0 0;
  }
  .season-overview {
    margin: var(--space-0900) 0 0;
    max-width: 65ch;
  }
  .episodes {
    list-style: none;
    margin: var(--space-1250) 0 0;
    padding: 0;
    display: grid;
    border-top: 1px solid var(--line);
  }
  .episodes li {
    display: flex;
    align-items: center;
    gap: var(--space-1000);
    padding: var(--space-0900) var(--space-0500);
    margin: 0 calc(-1 * var(--space-0500));
    border-bottom: 1px solid var(--line);
    border-radius: var(--radius-item);
    transition: background var(--motion-hover);
  }
  .episodes li:last-child {
    border-bottom: none;
  }
  .episodes li:hover,
  .episodes li:focus-within {
    background: var(--fill-faint);
  }
  .ep {
    flex: 1;
    min-width: 0;
    display: grid;
    grid-template-columns: clamp(8rem, 22vw, 13rem) 1fr;
    align-items: center;
    gap: var(--space-1250);
  }
  .ep:focus-visible {
    outline: none;
  }
  .ep:focus-visible .thumb {
    outline: 3px solid var(--text);
    outline-offset: 2px;
  }
  .thumb {
    position: relative;
    border-radius: var(--radius);
    overflow: hidden;
  }
  .thumb :global(.tile) {
    font-size: var(--fs-xl);
  }
  .bar {
    position: absolute;
    inset: auto 0 0;
    height: 3px;
    background: var(--progress-track);
  }
  .bar span {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .watched {
    position: absolute;
    top: 6px;
    right: 6px;
  }
  .mark {
    flex: none;
    color: var(--text-muted);
  }
  .mark.on {
    color: var(--ok);
  }
  .text {
    min-width: 0;
  }
  .line {
    display: flex;
    gap: var(--space-0750);
    align-items: baseline;
  }
  .num {
    font-family: var(--font-mono);
    font-size: var(--fs-xs);
    color: var(--text-muted);
    min-width: 1.75rem;
  }
  .title {
    font-family: var(--font-text);
    font-size: var(--fs-base);
    font-weight: var(--fw-semibold);
    line-height: var(--lh-tight);
  }
  .small {
    margin-top: var(--space-0200);
    padding-left: var(--space-2250);
    font-size: var(--fs-sm);
  }
  .ep-overview {
    margin: var(--space-0350) 0 0;
    padding-left: var(--space-2250);
    max-width: 70ch;
    color: var(--text-muted);
    font-size: var(--fs-sm);
    line-height: var(--lh-body-2);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .play {
    flex: none;
  }
  .ep.list {
    grid-template-columns: 1fr;
  }
  @media (max-width: 600px) {
    .about {
      order: 1;
    }
    .ep {
      grid-template-columns: 7.5rem 1fr;
      gap: var(--space-0800);
      align-items: start;
    }
    .small,
    .ep-overview {
      padding-left: 0;
    }
    .ep-overview {
      display: none;
    }
  }
</style>
