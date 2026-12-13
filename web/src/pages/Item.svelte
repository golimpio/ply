<script lang="ts">
  import { api, type CardRating, type EpisodeCard, type ItemDetail, type ItemSummary, type ItemWatch, type Stream, type Subtitle } from '../lib/api';
  import { messageOf } from '../lib/errors';
  import { useAmbient } from '../lib/ambient.svelte';
  import {
    channelLabel,
    codecLabel,
    episodeLabel,
    formatAudioTrack,
    formatBitrate,
    formatBytes,
    formatClock,
    formatDuration,
    formatVideoSpec,
    isExternalSubtitle,
    languageLabel,
    methodLabel,
    subtitleDetails,
    subtitleFormatLabel,
    trackFlags,
  } from '../lib/format';
  import { detail as loadDetail, prefetch as prefetchDetail } from '../lib/details.svelte';
  import { ensureLibrary, episodesOf, findItem, markWatched, versionsOf, type LibraryRow } from '../lib/library.svelte';
  import { CREDIT_LINES, crewWith, logoSrc, ratingLabel, runtimeLabel, titleCollections, versionLabel, yearOf } from '../lib/meta';
  import { titleRatings } from '../lib/ratings';
  import { href, redirect } from '../lib/router.svelte';
  import { app } from '../lib/state.svelte';
  import { artOf, progressOf } from '../lib/ui-types';
  import { WATCHED } from '../lib/watched';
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
  import Ratings from '../components/Ratings.svelte';
  import SourceBadge from '../components/SourceBadge.svelte';
  import TrailerButton from '../components/TrailerButton.svelte';
  import SubtitleManager from '../components/SubtitleManager.svelte';
  import WatchBadge from '../components/WatchBadge.svelte';

  let { id }: { id: number } = $props();

  $effect(() => {
    void app.libraryVersion;
    void ensureLibrary();
  });

  // The item request carries the playback decision for the built-in browser
  // profile. The server describes it without starting a session: no ffmpeg runs
  // until Play (the player then POSTs this browser's measured profile).
  // The copy of an earlier visit (lib/details) paints at once; the fresh one replaces it when it
  // lands. The decision is only ever the fresh one's: a copy's may be out of date. An error keeps
  // what was there, and an answer for a request this page has given up on is dropped.
  let shown = $state.raw<ItemDetail>(); // the fresh detail, else the earlier visit's copy
  let fresh = $state.raw<ItemDetail>();
  let error = $state('');
  $effect(() => {
    void app.libraryVersion;
    const ac = new AbortController();
    const d = loadDetail(id, ac.signal);
    if (d.cached) shown = d.cached;
    d.fresh.then(
      (got) => {
        if (ac.signal.aborted) return;
        shown = fresh = got;
        error = '';
      },
      (e: unknown) => {
        if (ac.signal.aborted) return;
        error = messageOf(e);
      },
    );
    return () => ac.abort();
  });
  const detail = {
    get data() {
      return shown;
    },
    get error() {
      return error;
    },
  };
  const decision = $derived({ data: fresh?.playback, error });

  // What the page reads of an item: a list row (a movie or an episode card) or the detail. A card
  // has fewer fields than the detail, so the ones this page reads of either are optional here (and
  // `rating` is the show's for an episode, which the card does not carry: undefined then).
  type PageItem = (LibraryRow | ItemDetail) &
    Partial<Pick<ItemSummary, 'show' | 'season' | 'episode' | 'episodeTitle' | 'overview' | 'titleId' | 'needsReview'>> & {
      ratings?: CardRating[];
      rating?: CardRating | null;
    };

  // The list row paints the hero at once (and lands the card morph), with only what it has; the
  // full detail fills in the metadata and the technical section. The watch state is the row's when
  // there is one: a mark (here, or on another page) changes it there. A movie card has no time or
  // count of watching: those are the last mark's made here, else the detail's. An item no list has
  // (they are still loading, or failed) keeps the state of the last mark made here.
  const row = $derived(findItem(id));
  let own = $state<ItemWatch>();
  const mark = $derived(own?.id === id ? own : undefined);
  const item = $derived.by((): PageItem | undefined => {
    const d = detail.data;
    if (!d) return row;
    const w = row ?? mark;
    if (!w) return d;
    return {
      ...d,
      watched: w.watched,
      progress: w.progress,
      watchedAt: 'watchedAt' in w ? w.watchedAt : (mark ?? d).watchedAt,
      playCount: 'playCount' in w ? w.playCount : (mark ?? d).playCount,
    };
  });
  const isEpisode = $derived(item?.kind === 'episode');
  const resumeAt = $derived(item && progressOf(item) > 0 ? (item.progress?.positionSec ?? 0) : 0);
  // The movie's title, or the episode's show.
  const meta = $derived(detail.data?.meta);
  const collections = $derived(titleCollections(meta));
  const ep = $derived(detail.data?.episodeInfo);

  // Other files of the same film (4K and 1080p, a director's cut).
  const versions = $derived.by(() => {
    if (!item || item.kind !== 'movie' || !item.titleId) return [];
    const all = versionsOf(item.titleId);
    return all.length > 1 ? [...all].sort((a, b) => (b.height || 0) - (a.height || 0) || a.id - b.id) : [];
  });

  // Previous / next episode of the same show.
  const siblings = $derived.by(() => {
    if (!item || item.kind !== 'episode' || !item.show) return { prev: undefined, next: undefined };
    const eps = [...episodesOf(item.show)].sort((a, b) => (a.season ?? 0) - (b.season ?? 0) || (a.episode ?? 0) - (b.episode ?? 0));
    const i = eps.findIndex((e) => e.id === item.id);
    return { prev: i > 0 ? eps[i - 1] : undefined, next: i >= 0 ? eps[i + 1] : undefined };
  });
  // The next episode is the likeliest next page: once this one's detail is in, warm its.
  $effect(() => {
    const next = siblings.next?.id;
    if (fresh?.id === id && next !== undefined) prefetchDetail(next);
  });

  const title = $derived(item ? (isEpisode ? ep?.name || item.episodeTitle || `Episode ${item.episode ?? ''}`.trim() : meta?.title || item.title) : '');
  const logo = $derived(isEpisode ? '' : logoSrc(meta));
  const year = $derived(isEpisode ? undefined : (yearOf(meta) ?? item?.year));
  const runtime = $derived(meta?.runtimeMin && !isEpisode ? runtimeLabel(meta.runtimeMin) : formatDuration(item?.durationSec ?? 0));
  const endsAt = $derived.by(() => {
    const dur = item?.durationSec || (meta?.runtimeMin ? meta.runtimeMin * 60 : 0);
    const rem = Math.max(dur - resumeAt, 0);
    if (!rem || rem <= 0) return '';
    const end = new Date(Date.now() + rem * 1000);
    return `Ends ${String(end.getHours()).padStart(2, '0')}:${String(end.getMinutes()).padStart(2, '0')}`;
  });
  // An episode's TMDB score (a number, as before M10) beside its own chips (IMDb); a film's chips
  // are every rating of its title, the card's one until the detail has come.
  const epScore = $derived(isEpisode ? ratingLabel(ep?.rating) : '');
  const ratings = $derived(isEpisode ? (ep?.ratings ?? item?.ratings ?? []) : titleRatings(meta, item));
  const overview = $derived(isEpisode ? ep?.overview || item?.overview : meta?.overview);
  const credits = $derived(
    CREDIT_LINES.map((l) => ({ ...l, people: crewWith(meta, l.jobs) })).filter((l) => l.people.length),
  );
  const needsReview = $derived(!!(meta?.needsReview ?? item?.needsReview));
  const matchKind = $derived<'movie' | 'series'>(isEpisode ? 'series' : 'movie');
  // An episode's parent is its show (at its season); a film's is Movies.
  const parent = $derived(
    isEpisode && item?.show ? { hash: href.show(item.show, item.season), label: meta?.title || item.show } : undefined,
  );

  let fixing = $state(false);
  let editing = $state(false);
  let managingSubs = $state(false);
  let notice = $state('');

  // Marking the film (all its versions) or the episode: the page changes at once and goes back on
  // an error, which is said under the hero.
  let marking = $state(false);
  let markError = $state('');
  // The button stays enabled (aria-disabled) while a mark is on its way, so that it keeps the focus.
  async function toggleWatched() {
    if (!item || marking) return;
    const watched = !item.watched;
    const was = own;
    if (!row) {
      own = { id, watched, watchedAt: null, playCount: watched ? 1 : 0, progress: watched ? { positionSec: 0, watched: true } : null };
    }
    marking = true;
    markError = '';
    try {
      const answer = (await markWatched({ item }, watched)).items.find((w) => w.id === id);
      if (answer) own = answer;
    } catch (e) {
      own = was;
      markError = `Couldn’t mark it as ${watched ? 'watched' : 'unwatched'}: ${messageOf(e)}`;
    } finally {
      marking = false;
    }
  }

  async function refresh() {
    if (!item) return;
    notice = '';
    try {
      if (isEpisode && item.show) await api.refreshShow(item.show);
      else await api.refreshItem(item.id);
      notice = 'Fetching the latest details. They appear here in a moment.';
      setTimeout(() => app.libraryVersion++, 4000);
    } catch (e) {
      notice = messageOf(e);
    }
  }

  const menu = $derived([
    {
      label: isEpisode ? 'Fix the series’ match' : 'Fix the match',
      run: (): void => {
        fixing = true;
      },
    },
    {
      label: 'Edit details',
      run: (): void => {
        editing = true;
      },
      hidden: !meta || isEpisode, // an episode's meta is its show's: edited on the show page
    },
    {
      label: 'Manage subtitles',
      run: (): void => {
        managingSubs = true;
      },
    },
    { label: 'Refresh details', run: refresh },
  ]);

  useAmbient(() => artOf(item)?.color);

  const transfer: Record<string, string> = { smpte2084: 'PQ (HDR10)', 'arib-std-b67': 'HLG' };

  function streamDetails(s: Stream): string {
    const parts: string[] = [];
    if (s.type === 'video') {
      if (s.width && s.height) parts.push(`${s.width}×${s.height}`);
      if (s.profile) parts.push(s.profile);
      if (s.pixFmt) parts.push(s.pixFmt);
      if (s.colorTransfer && transfer[s.colorTransfer]) parts.push(transfer[s.colorTransfer]);
    } else if (s.type === 'audio') {
      if (s.channels) parts.push(channelLabel(s.channels));
      if (s.profile) parts.push(s.profile);
    }
    return parts.join(', ');
  }

  const epTitle = (e: EpisodeCard) => e.episodeTitle || `Episode ${e.episode ?? ''}`.trim();
  const sources: Record<string, string> = {
    tvdb: 'TheTVDB',
    tmdb: 'TMDB',
    nfo: 'the .nfo file next to it',
    mixed: 'TMDB and the .nfo file',
  };

  const d = $derived(detail.data);

  const videoStream = $derived(d?.streams?.find((s) => s.type === 'video'));
  const audioStreams = $derived(d?.streams?.filter((s) => s.type === 'audio') ?? []);
  const defaultAudioStream = $derived(
    audioStreams.find((s) => s.default) ?? audioStreams[0],
  );

  const videoInfo = $derived.by(() => {
    if (!d) return '';
    return formatVideoSpec({
      width: d.width || videoStream?.width,
      height: d.height || videoStream?.height,
      hdr: d.hdr,
      videoCodec: d.videoCodec || videoStream?.codec,
    });
  });

  const audioInfo = $derived(defaultAudioStream ? formatAudioTrack(defaultAudioStream) : '');

  let selectedAudioIndex = $state<number>(0);

  $effect(() => {
    if (!item?.id || !audioStreams.length) return;
    const stored = sessionStorage.getItem(`ply_audio_${item.id}`);
    if (stored !== null) {
      const parsed = Number(stored);
      if (audioStreams.some((s) => s.index === parsed)) {
        selectedAudioIndex = parsed;
        return;
      }
    }
    selectedAudioIndex = defaultAudioStream?.index ?? audioStreams[0].index;
  });

  function handleAudioChange(e: Event) {
    const val = Number((e.currentTarget as HTMLSelectElement).value);
    if (!Number.isFinite(val)) return;
    selectedAudioIndex = val;
    if (item?.id) {
      sessionStorage.setItem(`ply_audio_${item.id}`, String(val));
    }
  }

  function handleVersionChange(e: Event) {
    const nextId = Number((e.currentTarget as HTMLSelectElement).value);
    if (!Number.isFinite(nextId) || nextId === item?.id) return;
    redirect(href.item(nextId));
  }

  let selectedSubKey = $state('');

  $effect(() => {
    if (!item?.id) return;
    const stored = sessionStorage.getItem(`ply_sub_${item.id}`);
    if (stored !== null) {
      selectedSubKey = stored;
      return;
    }
    const def = d?.subtitles?.find((s) => s.default) ?? d?.subtitles?.find((s) => s.forced);
    selectedSubKey = def?.key ?? '';
  });

  function handleSubChange(e: Event) {
    const val = (e.currentTarget as HTMLSelectElement).value;
    if (val === '__manage__') {
      managingSubs = true;
      selectedSubKey = sessionStorage.getItem(`ply_sub_${item?.id}`) ?? '';
      return;
    }
    selectedSubKey = val;
    if (item?.id) {
      sessionStorage.setItem(`ply_sub_${item.id}`, val);
    }
  }

  function formatSubTrack(sub: Subtitle): string {
    const lang = languageLabel(sub.language) || 'Unknown';
    const flags = [sub.forced && 'Forced', sub.default && 'Default'].filter(Boolean).join(', ');
    const extra = flags ? ` (${flags})` : '';
    return `${lang}${extra}`;
  }
</script>

{#if !item && detail.error}
  <div class="page center">
    <BackButton fallback={parent} />
    <p class="error">{detail.error}</p>
    <p><a href={href.home}>Back to the library</a></p>
  </div>
{:else if !item}
  <div class="skeleton hero-sk" aria-busy="true"></div>
{:else}
  <Hero {item} label={item.show || item.title} landing>
    <BackButton fallback={parent} />
    {#if isEpisode && item.show}
      <a class="show link" href={href.show(item.show, item.season)}>{meta?.title || item.show}</a>
    {/if}
    <HeroTitle {title} {logo} />
    {#if meta?.tagline && !isEpisode}<p class="tagline">{meta.tagline}</p>{/if}
    <div class="meta">
      {#if isEpisode}<span>{episodeLabel(item.season, item.episode)}</span>{/if}
      {#if year}<span>{year}</span>{/if}
      {#if meta?.certification}<span class="cert">{meta.certification}</span>{/if}
      {#if runtime}<span>{runtime}</span>{/if}
      {#if epScore}<span class="rating" title="TMDB"><Icon name="star" filled /><span class="sr-only">Rated on TMDB</span>{epScore}</span>{/if}
      <span class="badges">{#if item.watched}<WatchBadge badge={WATCHED} />{/if}<Badges {item} /><SourceBadge source={meta?.source} /></span>
    </div>
    <Ratings {ratings} />
    <div class="hero-actions">
      {#if resumeAt}
        <a class="btn primary" href={href.play(item.id, resumeAt)}>
          <Icon name="play" />Resume from {formatClock(resumeAt)}{#if endsAt} · {endsAt}{/if}
        </a>
        <a class="btn" href={href.play(item.id)}>Play from start</a>
      {:else}
        <a class="btn primary" href={href.play(item.id)}><Icon name="play" />Play{#if endsAt} · {endsAt}{/if}</a>
      {/if}
      <!-- A film's own; an episode's meta is its show's, whose trailer is on the show's page. -->
      {#if !isEpisode && meta}{#key meta.id}<TrailerButton titleId={meta.id} />{/key}{/if}
      <span class="pair">
        <button class="btn" aria-disabled={marking} onclick={toggleWatched}>
          <Icon name="check" />{item.watched ? 'Mark as unwatched' : 'Mark as watched'}
        </button>
        <Menu items={menu} />
      </span>
    </div>
  </Hero>

  <div class="body detail-body">
    {#if needsReview}
      <div class="review-note" role="note">
        <Icon name="alert" />
        <p>{isEpisode ? 'This might not be the right series.' : 'This might not be the right film.'}</p>
        <button class="btn" onclick={() => (fixing = true)}>Check the match</button>
      </div>
    {/if}
    {#if notice}<p class="muted notice" role="status">{notice}</p>{/if}
    {#if markError}<p class="error notice" role="alert">{markError}</p>{/if}

    {#if overview || meta?.genres.length || credits.length || (isEpisode && item.show)}
      <section class="about">
        <div class="about-main">
          {#if overview}<p class="title-overview">{overview}</p>{/if}
          {#if videoInfo || versions.length > 1 || audioInfo || d?.subtitles?.length}
            <dl class="media-specs">
              {#if versions.length > 1}
                <div class="spec-row">
                  <dt class="spec-label">Video</dt>
                  <dd class="spec-value">
                    <div class="spec-select-wrap">
                      <select
                        class="spec-select"
                        aria-label="Video"
                        value={String(item.id)}
                        onchange={handleVersionChange}
                      >
                        {#each versions as v (v.id)}
                          <option value={String(v.id)}>{formatVideoSpec(v) || versionLabel(v)}</option>
                        {/each}
                      </select>
                    </div>
                  </dd>
                </div>
              {:else if videoInfo}
                <div class="spec-row">
                  <dt class="spec-label">Video</dt>
                  <dd class="spec-value">{videoInfo}</dd>
                </div>
              {/if}
              {#if audioStreams.length > 1}
                <div class="spec-row">
                  <dt class="spec-label">Audio</dt>
                  <dd class="spec-value">
                    <div class="spec-select-wrap">
                      <select
                        class="spec-select"
                        aria-label="Audio"
                        value={String(selectedAudioIndex)}
                        onchange={handleAudioChange}
                      >
                        {#each audioStreams as s (s.index)}
                          <option value={String(s.index)}>{formatAudioTrack(s)}</option>
                        {/each}
                      </select>
                    </div>
                  </dd>
                </div>
              {:else if audioInfo}
                <div class="spec-row">
                  <dt class="spec-label">Audio</dt>
                  <dd class="spec-value">{audioInfo}</dd>
                </div>
              {/if}
              <div class="spec-row">
                <dt class="spec-label"><button type="button" class="spec-label-btn" onclick={() => (managingSubs = true)}>Subtitles</button></dt>
                <dd class="spec-value">
                  <div class="spec-select-wrap">
                    <select
                      class="spec-select"
                      aria-label="Subtitles"
                      bind:value={selectedSubKey}
                      onchange={handleSubChange}
                    >
                      <option value="">None</option>
                      {#each d?.subtitles ?? [] as sub (sub.key)}
                        <option value={sub.key}>{formatSubTrack(sub)}</option>
                      {/each}
                      <option value="__manage__">Manage subtitles…</option>
                    </select>
                  </div>
                </dd>
              </div>
            </dl>
          {/if}
          {#if meta?.genres.length}
            <ul class="genres" aria-label="Genres">
              {#each meta.genres as g (g.id)}<li><a class="chip" href={href.genre(g.id)}>{g.name}</a></li>{/each}
            </ul>
          {/if}
        </div>
        {#if credits.length || (isEpisode && item.show)}
          <div class="about-side">
            {#if credits.length}
              <dl class="credits">
                {#each credits as line (line.label)}
                  <dt>{line.people.length > 1 ? line.plural : line.label}</dt>
                  <dd>
                    {#each line.people as p, i (p.personId)}{#if i}{', '}{/if}<a class="link" href={href.person(p.personId)}>{p.name}</a>{/each}
                  </dd>
                {/each}
              </dl>
            {/if}
            {#if isEpisode && item.show}
              <a class="callout-card" href={href.show(item.show, item.season)}>
                <div class="callout-meta">
                  <span class="callout-kicker">Part of the series</span>
                  <span class="callout-name">{meta?.title || item.show}</span>
                </div>
                <span class="callout-arrow" aria-hidden="true">→</span>
              </a>
            {/if}
          </div>
        {/if}
      </section>
    {/if}

    {#if versions.length}
      <section class="versions">
        <h2>Versions</h2>
        <ul class="chips" aria-label="Versions of this film">
          {#each versions as v (v.id)}
            <li>
              <a class="chip" href={href.item(v.id)} aria-current={v.id === item.id ? 'page' : undefined}>{versionLabel(v)}</a>
            </li>
          {/each}
        </ul>
      </section>
    {/if}
  </div>

  <CreditRails {meta} />

  <!-- Busy until the details are in: a scroll restored on Back waits for them (lib/router). -->
  <div class="body detail-body" aria-busy={!detail.data && !detail.error}>
    {#if siblings.prev || siblings.next}
      <nav class="siblings" aria-label="Other episodes">
        {#if siblings.prev}
          <a class="panel-card" href={href.item(siblings.prev.id)}>
            <span class="muted">Previous</span>
            <span class="truncate">{episodeLabel(siblings.prev.season, siblings.prev.episode)} {epTitle(siblings.prev)}</span>
          </a>
        {/if}
        {#if siblings.next}
          <a class="next panel-card" href={href.item(siblings.next.id)}>
            <span class="muted">Next</span>
            <span class="truncate">{episodeLabel(siblings.next.season, siblings.next.episode)} {epTitle(siblings.next)}</span>
          </a>
        {/if}
      </nav>
    {/if}

    <CollectionsSection {collections} />

    <!-- A film's own extras; an episode's meta is its show's, whose extras are on its page. -->
    {#if item?.kind === 'movie' && meta}
      {#key meta.id}<ExtrasSection titleId={meta.id} />{/key}
    {/if}

    <section class="detail-section file" aria-labelledby="file-title">
      <div class="detail-section-head file-head">
        <h2 class="detail-section-title file-title" id="file-title">File and playback</h2>
        {#if decision.data}
          <span class="badge method {decision.data.method}">{methodLabel(decision.data.method)}</span>
        {/if}
      </div>

      <div class="file-body">
        {#if decision.error}
          <p class="error">{decision.error}</p>
        {:else if !decision.data}
          <p class="muted">Checking how this plays…</p>
        {:else}
          {@const pb = decision.data}
          <section class="file-block">
            <h3 class="editorial-kicker">In a web browser</h3>
            <p class="plays">
              {pb.method === 'direct'
                ? 'Plays the file as it is, with no conversion.'
                : `Video is ${pb.videoAction === 'copy' ? 'passed through' : 're-encoded'}, audio is ${
                    pb.audioAction === 'copy' ? 'passed through' : 're-encoded'
                  }.`}
            </p>
            {#if pb.reasons.length}
              <div class="file-why">
                <h3 class="editorial-kicker">Why this playback method</h3>
                <ul class="reasons">
                  {#each pb.reasons as reason}<li>{reason}</li>{/each}
                </ul>
              </div>
            {/if}
          </section>
        {/if}

        {#if detail.data}
          {@const d = detail.data}
          {@const av = d.streams.filter((s) => s.type === 'video' || s.type === 'audio')}
          <section class="file-block">
            <h3 class="editorial-kicker">File</h3>
            <table class="table file-facts">
              <tbody>
                <tr><th scope="row">Name</th><td class="wrap">{d.path}</td></tr>
                <tr><th scope="row">Folder</th><td class="wrap">{d.folder || 'Unknown'}</td></tr>
                <tr><th scope="row">Container</th><td>{d.container}</td></tr>
                <tr><th scope="row">Video</th><td>{[codecLabel(d.videoCodec), d.width ? `${d.width}×${d.height}` : ''].filter(Boolean).join(', ')}</td></tr>
                <tr><th scope="row">Audio</th><td>{codecLabel(d.audioCodec)}</td></tr>
                <tr><th scope="row">Duration</th><td>{formatDuration(d.durationSec) || 'Unknown'}</td></tr>
                <tr><th scope="row">Size</th><td>{formatBytes(d.size) || 'Unknown'}</td></tr>
                <tr><th scope="row">Bitrate</th><td>{formatBitrate(d.bitrate) || 'Unknown'}</td></tr>
              </tbody>
            </table>
          </section>

          <details class="file-details">
            <summary class="editorial-kicker">Streams and subtitles</summary>
            <section class="file-block">
              <h3 class="editorial-kicker" id="streams-title">Streams</h3>
            <!-- svelte-ignore a11y_no_noninteractive_tabindex (scrollable table region: allows keyboard scrolling on narrow screens) -->
            <div class="scroll" tabindex="0" role="region" aria-labelledby="streams-title">
              <table class="table" aria-labelledby="streams-title">
                <thead>
                  <tr>
                    <th scope="col">#</th>
                    <th scope="col">Type</th>
                    <th scope="col">Codec</th>
                    <th scope="col">Details</th>
                    <th scope="col">Language</th>
                    <th scope="col">Title</th>
                    <th scope="col">Flags</th>
                  </tr>
                </thead>
                <tbody>
                  {#each av as s (s.index)}
                    <tr>
                      <td class="tabular">{s.index}</td>
                      <td>{s.type}</td>
                      <td>{codecLabel(s.codec)}{#if s.codecTag && s.type === 'video'} <span class="muted">({s.codecTag})</span>{/if}</td>
                      <td>{streamDetails(s)}</td>
                      <td>{s.language ?? ''}</td>
                      <td>{s.title ?? ''}</td>
                      <td>{trackFlags(s)}</td>
                    </tr>
                  {:else}
                    <tr><td colspan="7" class="muted">No video or audio streams.</td></tr>
                  {/each}
                </tbody>
              </table>
            </div>
          </section>

          <section class="file-block">
            <h3 class="editorial-kicker" id="subtitles-title">Subtitles</h3>
            {#if d.subtitles.length}
              <!-- svelte-ignore a11y_no_noninteractive_tabindex (scrollable table region: allows keyboard scrolling on narrow screens) -->
              <div class="scroll" tabindex="0" role="region" aria-labelledby="subtitles-title">
                <table class="table" aria-labelledby="subtitles-title">
                  <thead>
                    <tr>
                      <th scope="col">#</th>
                      <th scope="col">Type</th>
                      <th scope="col">Format</th>
                      <th scope="col">Details</th>
                      <th scope="col">Language</th>
                      <th scope="col">Title</th>
                      <th scope="col">Flags</th>
                    </tr>
                  </thead>
                  <tbody>
                    {#each d.subtitles as sub (sub.key)}
                      {@const lang = languageLabel(sub.language)}
                      <tr>
                        <td class="tabular">{isExternalSubtitle(sub) ? '—' : sub.key}</td>
                        <td>{sub.image ? 'image' : 'text'}</td>
                        <td>{subtitleFormatLabel(sub.format)}</td>
                        <td>{subtitleDetails(sub)}</td>
                        <td>{#if lang}{lang}{:else}<span class="muted">Unknown</span>{/if}</td>
                        <td>{sub.title || sub.path || ''}</td>
                        <td>{trackFlags(sub)}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              </div>
            {:else}
              <p class="muted">No subtitles attached to this file.</p>
            {/if}
            <div class="subs-actions">
              <button class="btn pill subtle" onclick={() => (managingSubs = true)}>
                <Icon name="cc" />Manage subtitles
              </button>
            </div>
          </section>
          </details>
        {:else if detail.error}
          <p class="error">{detail.error}</p>
        {:else}
          <p class="muted">Loading file details…</p>
        {/if}

        {#if meta}
          <p class="muted source">Details from {sources[meta.source] ?? meta.source}{meta.locked ? ', with your edits' : ''}.</p>
        {/if}
      </div>
    </section>
  </div>

  <FixMatch
    bind:open={fixing}
    kind={matchKind}
    itemId={isEpisode ? undefined : item.id}
    show={isEpisode ? item.show : undefined}
    query={isEpisode ? item.show || '' : item.title}
    year={isEpisode ? undefined : item.year}
    matched={!!meta && meta.matchState !== 'unmatched'}
  />
  {#if meta && !isEpisode}<EditTitle bind:open={editing} {meta} />{/if}
  <SubtitleManager
    bind:open={managingSubs}
    itemId={item.id}
    title={title}
    isEpisode={isEpisode}
    show={item.show}
    season={item.season ?? undefined}
    episode={item.episode ?? undefined}
    subtitles={detail.data?.subtitles ?? []}
    onchange={(newSubs) => {
      if (shown) shown = { ...shown, subtitles: newSubs };
      if (fresh) fresh = { ...fresh, subtitles: newSubs };
    }}
  />
{/if}

<style>
  .show {
    font-weight: var(--fw-semibold-2);
    font-size: var(--fs-lg);
    width: fit-content;
  }
  .rating {
    display: inline-flex;
    align-items: center;
    gap: var(--space-0300);
    color: var(--text);
    font-weight: var(--fw-semibold-2);
  }
  .rating :global(svg) {
    width: 0.95em;
    height: 0.95em;
    color: var(--rating-star);
  }
  .body:last-of-type {
    padding-top: var(--shelf-pad-y);
    padding-bottom: var(--space-4000);
  }
  .notice {
    margin: 0;
  }
  .versions .chip {
    margin-bottom: var(--space-0600);
  }
  .versions ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  .versions [aria-current='page'] {
    color: var(--text-inverse);
    background: var(--text);
    border-color: var(--text);
  }
  .siblings {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: var(--space-1000);
    margin-top: var(--space-1000);
  }
  .siblings a {
    display: grid;
    gap: var(--space-0100);
    padding: var(--space-0850) var(--space-1000);
    transition:
      background var(--motion-hover),
      border-color var(--motion-hover);
  }
  .siblings a:hover {
    background: var(--fill-hover);
    border-color: var(--line-hover);
  }
  .siblings .next {
    grid-column: 2;
    text-align: right;
  }
  .siblings span:last-child {
    font-weight: var(--fw-semibold);
  }
  /* File and playback: a section at the end of the page, not a panel. A hairline and a heading
     row; the facts below read as part of the page. */
  .file {
    border-top: 1px solid var(--line);
  }
  .file-head {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-0750);
    padding: var(--space-1100) 0;
  }
  .file-title {
    font-size: var(--fs-2xl);
  }
  .file-body {
    display: grid;
    gap: var(--space-1750);
    padding: 0 0 var(--space-1750);
  }
  .file-block {
    display: grid;
    gap: var(--space-0750);
    min-width: 0;
  }
  .file-details {
    display: grid;
    gap: var(--space-1750);
  }
  .file-details > summary {
    cursor: pointer;
  }
  /* The heading belongs to the reasons under it: more space over it, less under it. */
  .file-why {
    display: grid;
    gap: var(--space-0400);
    margin-top: var(--space-0750);
  }
  .file-facts th,
  .file-facts td {
    vertical-align: top;
  }
  .file-facts th {
    width: 1%;
  }
  .file-facts td {
    white-space: normal;
  }
  .plays {
    max-width: 62ch;
    margin: 0;
    color: var(--text-muted);
    font-size: var(--fs-sm);
    line-height: var(--lh-body-2);
  }
  .file-block > p {
    margin: 0;
  }
  .subs-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: var(--space-0750);
  }
  .source {
    margin: 0;
    font-size: var(--fs-sm);
  }
  .reasons {
    margin: 0;
    padding-left: var(--space-1200);
    color: var(--text-muted);
    font-size: var(--fs-sm);
    line-height: var(--lh-body-2);
  }
  .reasons li + li {
    margin-top: var(--space-0350);
  }
  .wrap {
    overflow-wrap: anywhere;
  }
  .scroll {
    overflow-x: auto;
    border-radius: var(--radius-xs);
  }
  @media (max-width: 600px) {
    .siblings {
      grid-template-columns: 1fr;
    }
    .siblings .next {
      grid-column: 1;
    }
  }
</style>
