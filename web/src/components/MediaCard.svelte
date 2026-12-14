<script lang="ts" module>
  import type { ItemSummary } from '../lib/api';
  import type { PictureSource } from '../lib/meta';
  import type { RatingLike } from '../lib/ratings';

  /** What a card reads of its item: a movie card (lib/api MovieCard) and a full row both fit. */
  export type CardItem = PictureSource &
    Pick<ItemSummary, 'width' | 'height' | 'hdr' | 'durationSec' | 'progress' | 'poster' | 'watched'>;
</script>

<script lang="ts">
  import { prefetch } from '../lib/details.svelte';
  import { posterImg, wideImg, type Img } from '../lib/meta';
  import { morph } from '../lib/nav';
  import { parseRoute } from '../lib/router.svelte';
  import { progressOf } from '../lib/ui-types';
  import { itemBadge, type WatchBadge as Watch } from '../lib/watched';
  import Badges from './Badges.svelte';
  import Picture from './Picture.svelte';
  import Rating from './Rating.svelte';
  import WatchBadge from './WatchBadge.svelte';

  // A card: picture, title under it, an optional second line, and a
  // watch-progress bar when the item has been started. `wide` is 16:9 (frame
  // grab, still or backdrop), `poster` is 2:3; `img` overrides the picture
  // (a show's poster, a title's). `note` is a short flag over the picture. `rating` is the title's
  // primary rating, shown quietly at the start of the second line. A virtual grid passes the
  // picture's load `priority`, its `sizes` (the width of its columns) and whether to `hold` it.
  // `watch` is the watch badge in the top corner (a show's "3 left"); by default the item's ✓.
  // Both badges sit over the picture: the card is as tall with them as without.
  let {
    item = undefined,
    img = undefined,
    shape = 'wide',
    compact = false,
    href,
    title,
    sub = '',
    label = '',
    note = '',
    rating = null,
    priority = undefined,
    sizes = undefined,
    hold = false,
    watch = undefined,
    onclick = undefined,
  }: {
    item?: CardItem;
    img?: Img | null;
    shape?: 'wide' | 'poster';
    compact?: boolean;
    href: string;
    title: string;
    sub?: string | (string | number | null | undefined)[];
    label?: string;
    note?: string;
    rating?: RatingLike | null;
    priority?: 'high' | 'low';
    sizes?: string;
    hold?: boolean;
    watch?: Watch | null;
    onclick?: (e: MouseEvent) => void;
  } = $props();
  const badge = $derived(watch === undefined ? itemBadge(item) : watch);

  const progress = $derived(item ? progressOf(item) : 0);
  const parts = $derived((Array.isArray(sub) ? sub : [sub]).filter((p) => p !== '' && p != null));
  const picture = $derived(img !== undefined ? img : shape === 'poster' ? posterImg(item) : wideImg(item));

  // A pointer on the card, or a finger down, is a visit on its way: ask for an item page's detail
  // now, so it paints at once on a slow share.
  function warm() {
    const r = parseRoute(href);
    if (r.name === 'item' || r.name === 'play') prefetch(r.id);
  }
</script>

<a
  class="card {shape}"
  class:compact
  {href}
  onpointerenter={warm}
  ontouchstart={warm}
  onclick={(e) => {
    if (onclick) {
      e.preventDefault();
      onclick(e);
    } else {
      morph(e);
    }
  }}
>
  <div class="frame">
    <Picture
      img={picture}
      ratio={shape === 'poster' ? '2 / 3' : '16 / 9'}
      sizes={sizes ?? (compact ? '88px' : shape === 'poster' ? '(max-width: 600px) 40vw, 200px' : '(max-width: 600px) 70vw, 320px')}
      label={label || title}
      {priority}
      {hold}
    />
    {#if item && !compact}<div class="badges"><Badges {item} notable /></div>{/if}
    {#if !compact && (note || badge)}
      <div class="corner">
        {#if badge}<WatchBadge {badge} />{/if}
        {#if note}<span class="note">{note}</span>{/if}
      </div>
    {/if}
    {#if progress > 0}
      <div class="progress" role="progressbar" aria-label="Watched" aria-valuenow={Math.round(progress * 100)}>
        <span style:width="{progress * 100}%"></span>
      </div>
    {/if}
  </div>
  <div class="title truncate">{title}</div>
  <!-- Always there, one line tall, a rating glyph or not: every card is as tall as the next (a
       virtual grid places its rows by one measured height). -->
  <div class="sub truncate">
    {#if rating}<span class="rating"><Rating entry={rating} compact /></span>{/if}
    {#each parts as p, i (i)}<span>{p}</span>{/each}
  </div>
</a>

<style>
  .card {
    display: block;
    min-width: 0;
    content-visibility: auto;
    contain-intrinsic-size: auto 280px;
  }
  .card.poster {
    contain-intrinsic-size: auto 390px;
  }
  .card.compact {
    display: grid;
    grid-template-columns: var(--space-5500) minmax(0, 1fr);
    column-gap: var(--space-0750);
    align-items: center;
    content-visibility: visible;
  }
  .compact .frame {
    grid-row: span 2;
  }
  .compact .title {
    align-self: end;
    margin: 0;
    white-space: normal;
    overflow-wrap: anywhere;
  }
  .compact .sub {
    align-self: start;
    height: auto;
    flex-wrap: wrap;
    row-gap: var(--space-0150);
  }
  .frame {
    position: relative;
    border-radius: var(--radius);
    overflow: hidden;
    box-shadow: var(--ring-hairline);
  }
  .frame::after {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
    box-shadow: inset 0 0 0 2px transparent;
    transition: box-shadow var(--motion-hover);
  }
  .card:hover .frame::after {
    box-shadow: var(--ring-hover-inset);
  }
  .card:focus-visible {
    outline: none;
  }
  .card:focus-visible .frame::after {
    box-shadow: var(--ring-focus-inset);
  }
  .badges {
    position: absolute;
    top: var(--space-px-8);
    left: var(--space-px-8);
    display: flex;
    gap: var(--space-px-4);
  }
  .corner {
    position: absolute;
    top: var(--space-px-8);
    right: var(--space-px-8);
    display: flex;
    align-items: center;
    gap: var(--space-px-4);
  }
  .note {
    padding: var(--space-0150) var(--space-0500);
    border-radius: var(--radius-pill);
    background: var(--accent-fill);
    color: var(--on-accent);
    font-size: var(--fs-xs);
    font-weight: var(--fw-bold);
  }
  .progress {
    position: absolute;
    left: 0;
    right: 0;
    bottom: 0;
    height: 3px;
    background: var(--progress-track);
  }
  .progress span {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  .title {
    margin-top: var(--space-0650);
    font-family: var(--font-display);
    font-size: var(--fs-xl);
    font-weight: var(--fw-regular);
    line-height: var(--lh-tight);
    color: var(--text);
  }
  /* One line tall: a rating glyph (1.3em) no longer makes it taller, its text where it was. */
  .sub {
    display: flex;
    align-items: center;
    height: 1lh;
    gap: var(--space-0550);
    margin-top: var(--space-0150);
    color: var(--text-muted);
    font-family: var(--font-mono);
    font-size: var(--fs-xs);
    font-variant-numeric: tabular-nums;
  }
  /* The last part (a character, an episode title) gives way, with an ellipsis. */
  .sub span {
    flex: none;
  }
  .sub span:last-child {
    flex: 0 1 auto;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .rating {
    display: inline-flex;
    align-items: center;
    color: var(--text);
  }
  .rating :global(.score-chip) {
    display: inline-flex;
    align-items: center;
    gap: var(--space-0250);
    border: none;
    background: transparent;
    padding: 0;
    line-height: var(--lh-none);
  }
  .rating :global(.glyph) {
    height: 1.15em;
    width: auto;
    max-width: 2.5em;
    flex: none;
    display: inline-block;
    vertical-align: middle;
  }
  .rating :global(.glyph-imdb),
  .rating :global(.glyph-tmdb) {
    height: 1.05em;
    width: auto;
  }
</style>
