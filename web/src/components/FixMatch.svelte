<script lang="ts">
  import { untrack } from 'svelte';
  import { api, ApiError, candidateRef, imageUrl, parseMatchInput, type MatchCandidate, type MatchInput, type MatchRef, type TitleKind } from '../lib/api';
  import { messageOf } from '../lib/errors';
  import { href } from '../lib/router.svelte';
  import { app } from '../lib/state.svelte';
  import Dialog from './Dialog.svelte';
  import Picture from './Picture.svelte';

  // "Fix match": search TMDB (and TVDB, for shows) for the right film or show,
  // or paste its TMDB, TVDB or IMDb link, and link the file, or the whole show,
  // to it. A match made here is never replaced by the automatic matcher.
  let {
    open = $bindable(false),
    kind,
    itemId = undefined,
    show = undefined,
    query: initialQuery,
    year: initialYear = undefined,
    matched = false,
  }: {
    open: boolean;
    kind: TitleKind;
    itemId?: number;
    show?: string;
    query: string;
    year?: number;
    /** It has a match now: offer to remove it. */
    matched?: boolean;
  } = $props();

  let query = $state('');
  let year = $state('');
  let results = $state<MatchCandidate[]>([]);
  let searched = $state(false);
  let busy = $state(false);
  let error = $state('');
  let offline = $state(false);
  /** Where in Settings that is fixed: the lookups switch, or the key. */
  let fixIn = $state<'details' | 'keys'>('details');
  let input = $state<HTMLInputElement>();
  // Each search takes a number; an answer is shown only while its number is
  // the latest, so a slow answer for an earlier query (or an earlier opening
  // of the dialog, for another film) can never be clicked.
  let searchSeq = 0;

  // Each opening starts from what the file says, and searches for it. Only
  // `open` is a dependency: typing, or a library refresh, must not re-run it.
  $effect(() => {
    if (!open) {
      searchSeq++; // answers still on their way belong to a closed dialog
      return;
    }
    untrack(() => {
      query = initialQuery;
      year = initialYear ? String(initialYear) : '';
      results = [];
      searched = false;
      error = '';
      offline = false;
      busy = false; // a search cut off by closing never cleared it
      void search();
    });
    // The search box, not Close, takes the focus (after showModal has placed it).
    const t = setTimeout(() => input?.focus(), 0);
    return () => clearTimeout(t);
  });

  const pasted = $derived(parseMatchInput(query));
  const what = $derived(kind === 'movie' ? 'film' : 'show');
  // A themoviedb.org link to the other kind of title (a show's link in a film's dialog), or TVDB's in a film's.
  const wrongKind = $derived(!!pasted?.kind && pasted.kind !== kind);
  const hint = $derived(kind === 'movie' ? 'Title, or a TMDB or IMDb link' : 'Title, or a TVDB, TMDB or IMDb link');

  function pastedLabel(p: MatchInput): string {
    if (p.tvdb) return `TVDB show ${p.tvdb.id || p.tvdb.slug}`;
    if ('imdbId' in p.ref) return `IMDb ${p.ref.imdbId}`;
    return 'tmdbId' in p.ref ? `TMDB ${what} ${p.ref.tmdbId}` : '';
  }
  // A bare number is searched as a title ("1917"); it may also be a TMDB id.
  const numeric = $derived(/^\d{1,10}$/.test(query.trim()) && Number(query.trim()) > 0 ? Number(query.trim()) : 0);

  function explain(e: unknown): string {
    // The server's words (internal/api/meta.go): 409 "online metadata lookups are off: …" or
    // "TheTVDB is not set up: …" / "TMDB is not set up: …"; 502 "TVDB refused the key" or
    // "could not reach TVDB: …" (TMDB alike).
    offline = false;
    if (e instanceof ApiError && e.status === 409) {
      offline = true;
      const noKey = /\bis not set up\b/.test(e.message);
      fixIn = noKey ? 'keys' : 'details';
      return noKey ? e.message : 'Online lookups are off, so there is nothing to search.';
    }
    if (e instanceof ApiError && e.status === 502) {
      const refused = /^(TVDB|TMDB) refused the key/.exec(e.message);
      if (refused) {
        offline = true; // the settings are where the key is fixed
        fixIn = 'keys';
        return `${refused[1]} refused the key. Check it in the settings.`;
      }
      return `${/could not reach TVDB/.test(e.message) ? 'TVDB' : 'TMDB'} could not be reached. Try again in a moment.`;
    }
    return messageOf(e);
  }

  async function search(e?: Event) {
    e?.preventDefault();
    const q = query.trim();
    if (!q || pasted) return;
    const mine = ++searchSeq;
    busy = true;
    error = '';
    results = [];
    try {
      const y = Number(year);
      const found = await api.searchMetadata(kind, q, Number.isInteger(y) && y > 1800 ? y : undefined);
      if (mine !== searchSeq) return;
      results = found;
      searched = true;
    } catch (err) {
      if (mine !== searchSeq) return;
      error = explain(err);
      results = [];
    } finally {
      if (mine === searchSeq) busy = false;
    }
  }

  // Chrome clears a type="search" box with the first Escape, and only the second reaches the
  // dialog: take the key before the box does, so one press closes. An Escape that cancels an
  // input-method composition (Japanese, Chinese) is the input method's.
  function closeOnEscape(e: KeyboardEvent) {
    if (e.key !== 'Escape' || e.isComposing) return;
    e.preventDefault();
    open = false;
  }

  async function apply(ref: MatchRef) {
    busy = true;
    error = '';
    try {
      if (kind === 'movie' && itemId) await api.matchItem(itemId, ref);
      else if (show) await api.matchShow(show, ref);
      app.libraryVersion++; // every page shows the new metadata
      open = false;
    } catch (err) {
      error = explain(err);
    } finally {
      busy = false;
    }
  }

  async function unmatch() {
    busy = true;
    error = '';
    try {
      if (kind === 'movie' && itemId) await api.unmatchItem(itemId);
      else if (show) await api.unmatchShow(show);
      app.libraryVersion++;
      open = false;
    } catch (err) {
      error = explain(err);
    } finally {
      busy = false;
    }
  }
</script>

<Dialog bind:open title={kind === 'movie' ? 'Fix the match' : 'Fix the show’s match'} wide>
  <form class="search" onsubmit={search}>
    <label class="q">
      <span class="sr-only">{hint}</span>
      <input
        class="text-field"
        bind:this={input}
        bind:value={query}
        type="search"
        placeholder={hint}
        autocomplete="off"
        onkeydown={closeOnEscape}
      />
    </label>
    <label class="y">
      <span class="sr-only">Year</span>
      <input class="text-field" bind:value={year} inputmode="numeric" maxlength="4" placeholder="Year" />
    </label>
    <button class="btn" disabled={busy || !query.trim() || !!pasted}>Search</button>
  </form>

  {#if pasted && wrongKind}
    <p class="error" role="alert">
      {#if pasted.tvdb}
        TVDB has shows only; this needs a {what}.
      {:else}
        That is a link to a {pasted.kind === 'series' ? 'show' : 'film'}; this needs a {what}.
      {/if}
    </p>
  {:else if pasted}
    <div class="pasted panel-card">
      <p>{pastedLabel(pasted)}</p>
      <button class="btn primary" disabled={busy} onclick={() => apply(pasted.ref)}>Use this {what}</button>
    </div>
  {/if}

  {#if error}
    <p class="error" role="alert">
      {error}
      {#if offline}<a class="link" href={href.settingsTab(fixIn)} onclick={() => (open = false)}>Open settings</a>{/if}
    </p>
  {/if}

  {#if !pasted}
    <ul class="results" aria-busy={busy}>
      {#each results as r (`${r.source}:${r.id}`)}
        <li>
          <button class="result" disabled={busy} onclick={() => apply(candidateRef(r))}>
            <div class="poster">
              <Picture img={r.poster ? { src: imageUrl(r.poster, 'w185') } : null} ratio="2 / 3" label={r.title} />
            </div>
            <div class="text">
              <div class="title">
                {r.title}{#if r.year}<span class="year">{r.year}</span>{/if}<span
                  class="badge source"
                  title={r.source === 'tvdb' ? 'From TheTVDB' : 'From TMDB'}>{r.source === 'tvdb' ? 'TVDB' : 'TMDB'}</span
                >
              </div>
              {#if r.originalTitle && r.originalTitle !== r.title}<div class="muted orig">{r.originalTitle}</div>{/if}
              {#if r.overview}<p class="overview">{r.overview}</p>{/if}
            </div>
          </button>
        </li>
      {:else}
        {#if searched && !busy && !error}
          <li class="none muted">
            Nothing found. Try the original title, or paste the {what}’s {kind === 'movie' ? 'TMDB' : 'TVDB or TMDB'} link.
          </li>
        {/if}
      {/each}
    </ul>
    {#if numeric && searched && !busy}
      <p class="by-id muted">
        Or is {numeric} the {what}’s TMDB id?
        <button class="link-btn" disabled={busy} onclick={() => apply({ tmdbId: numeric })}>Use TMDB id {numeric}</button>
      </p>
    {/if}
  {/if}

  {#snippet footer()}
    {#if matched}
      <button class="btn" disabled={busy} onclick={unmatch}>Remove the match</button>
    {/if}
    <button class="btn" onclick={() => (open = false)}>Cancel</button>
  {/snippet}
</Dialog>

<style>
  .search {
    display: grid;
    grid-template-columns: 1fr 5.5rem auto;
    gap: var(--space-0500);
  }
  input {
    width: 100%;
    padding: var(--space-0500) var(--space-0850);
  }
  .pasted {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: var(--space-1000);
    margin-top: var(--space-1000);
    padding: var(--space-0750) var(--space-0900);
  }
  .pasted p {
    margin: 0;
    font-weight: var(--fw-semibold);
  }
  .error {
    margin: var(--space-1000) 0 0;
  }
  .error .link {
    margin-left: var(--space-0500);
  }
  .results {
    list-style: none;
    margin: var(--space-1000) 0 0;
    padding: 0;
    display: grid;
    gap: var(--space-0250);
  }
  .result {
    display: grid;
    grid-template-columns: 3.4rem 1fr;
    gap: var(--space-0900);
    width: 100%;
    padding: var(--space-0500);
    font: inherit;
    text-align: left;
    color: inherit;
    background: transparent;
    border: 0;
    border-radius: var(--radius-item);
    cursor: pointer;
  }
  .result:hover:not(:disabled),
  .result:focus-visible {
    background: var(--fill-subtle);
  }
  .poster {
    border-radius: var(--radius-sm);
    overflow: hidden;
  }
  .poster :global(.tile) {
    font-size: var(--fs-xs);
  }
  .text {
    min-width: 0;
  }
  .title {
    font-weight: var(--fw-semibold-2);
  }
  .title .badge {
    margin-left: var(--space-0500);
    vertical-align: 0.1em;
  }
  .year {
    margin-left: var(--space-0500);
    color: var(--text-muted);
    font-weight: var(--fw-medium);
    font-variant-numeric: tabular-nums;
  }
  .orig {
    font-size: var(--fs-xs-3);
  }
  .overview {
    margin: var(--space-0200) 0 0;
    color: var(--text-muted);
    font-size: var(--fs-sm);
    display: -webkit-box;
    -webkit-line-clamp: 2;
    line-clamp: 2;
    -webkit-box-orient: vertical;
    overflow: hidden;
  }
  .none {
    padding: var(--space-1000) var(--space-0500);
  }
  .by-id {
    margin: var(--space-0750) var(--space-0500) 0;
    font-size: var(--fs-sm-3);
  }
  .link-btn {
    padding: 0;
    font: inherit;
    color: var(--text);
    background: none;
    border: 0;
    text-decoration: underline;
    text-decoration-color: color-mix(in oklab, var(--tint) 70%, transparent);
    text-underline-offset: 0.2em;
    cursor: pointer;
  }
  @media (max-width: 600px) {
    .search {
      grid-template-columns: 1fr 4.5rem;
    }
    .search .btn {
      grid-column: 1 / -1;
    }
  }
</style>
