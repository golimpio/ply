<script lang="ts">
  import { MIN_RATINGS } from '../lib/ratings';
  import type { Filter, LibraryView, Sort } from '../lib/router.svelte';
  import Menu, { type MenuItem } from './Menu.svelte';

  // Sort (one of) stays in plain view; the filters and a minimum rating (one of) live in one Filters
  // menu. State lives in the URL hash, so a view can be bookmarked and Back undoes a change.
  let {
    view,
    sorts,
    filters = [],
    minRatings = false,
    link,
  }: {
    view: LibraryView;
    sorts: { value: Sort; label: string }[];
    filters?: { value: Filter; label: string }[];
    /** Offer Any, 60+, 70+ and 80+ (on score100: every source on one scale). */
    minRatings?: boolean;
    link: (v: Partial<LibraryView>) => string;
  } = $props();

  const toggled = (f: Filter) =>
    view.filters.includes(f) ? view.filters.filter((x) => x !== f) : [...view.filters, f];
  const mins = [0, ...MIN_RATINGS];

  // How many filters are on, plus the minimum rating when it is not "any".
  const active = $derived(view.filters.length + (minRatings && view.minRating > 0 ? 1 : 0));

  const items = $derived<MenuItem[]>([
    ...filters.map((f) => ({
      label: f.label,
      href: link({ ...view, filters: toggled(f.value) }),
      checked: view.filters.includes(f.value),
    })),
    ...(minRatings
      ? mins.map((m) => ({
          label: m ? `${m}+` : 'Any rating',
          href: link({ ...view, minRating: m }),
          checked: view.minRating === m,
        }))
      : []),
    { label: 'Clear filters', href: link({ sort: view.sort, filters: [], minRating: 0 }), hidden: active === 0 },
  ]);
</script>

<div class="controls">
  <div class="chips" role="radiogroup" aria-label="Sort by">
    {#each sorts as s (s.value)}
      <a class="chip" role="radio" aria-checked={view.sort === s.value} href={link({ ...view, sort: s.value })}>{s.label}</a>
    {/each}
  </div>
  {#if filters.length || minRatings}
    <Menu label="Filters" text="Filters" count={active} {items} />
  {/if}
</div>

<style>
  .controls {
    display: flex;
    flex-wrap: wrap;
    gap: var(--space-0750) var(--space-2000);
    margin: var(--space-1250) 0 var(--space-1750);
  }
</style>
