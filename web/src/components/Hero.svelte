<script lang="ts">
  import type { Snippet } from 'svelte';
  import { useHeroAmbient } from '../lib/ambient.svelte';
  import type { Img } from '../lib/meta';
  import Art, { type ArtItem } from './Art.svelte';

  // Full-bleed backdrop with the page's headline set over its lower-left
  // corner. `tall` is for the home page; detail pages use the shorter default
  // and are the landing point of the card morph (`landing`, see lib/nav).
  // `img` replaces the item's own backdrop (a show's, a collection's). `back` keeps the top clear
  // for the page's floating Back button when the headline is taller than the hero. The hero only
  // draws the picture, so a movie card will do for a first paint; the page's `children` draw the
  // rest (logo, certification) from whatever the item has.
  let {
    item,
    img = undefined,
    label = '',
    tall = false,
    landing = false,
    back = false,
    children,
  }: {
    item: ArtItem | undefined;
    img?: Img | null;
    label?: string;
    tall?: boolean;
    landing?: boolean;
    back?: boolean;
    children: Snippet;
  } = $props();

  const heroAmbient = useHeroAmbient();
</script>

<section class="hero" class:tall class:back>
  <div class="backdrop" style:view-transition-name={landing ? 'hero-art' : undefined}>
    <Art {item} {img} kind="backdrop" ratio="auto" {label} eager onload={heroAmbient.apply} />
  </div>
  <div class="scrim"></div>
  <div class="content">
    {@render children()}
  </div>
</section>

<style>
  .hero {
    position: relative;
    display: grid;
    align-items: end;
    min-height: min(68vh, 56vw);
    isolation: isolate;
  }
  .hero.tall {
    min-height: min(82vh, 64vw);
  }
  .backdrop {
    position: absolute;
    inset: 0;
    z-index: var(--z-backdrop);
    /* Smooth eased dissolve into the room and its artwork-matched background wash. */
    mask-image: var(--hero-backdrop-mask);
    -webkit-mask-image: var(--hero-backdrop-mask);
  }
  .backdrop :global(.picture) {
    height: 100%;
    border-radius: 0;
  }
  .backdrop :global(.picture img) {
    object-position: 50% 20%; /* faces sit high in a backdrop */
  }
  .backdrop :global(.tile span) {
    display: none; /* initials read as noise behind a headline */
  }
  .scrim {
    position: absolute;
    inset: 0;
    z-index: var(--z-under);
    /* Written top to bottom on purpose; don't turn it back into "to top, ... 0%, 30%, 62%". With
       literal colours the minifier rewrote that into this form (stops 38%, 70%, 100%), and Chrome
       rasterises the two forms one row apart (a 1-level difference around y=261 at 1280 px). With
       var() colours the minifier leaves a gradient alone, so this is the form that matches what
       was on screen before the tokens. The same holds for the narrow scrim below. */
    background:
      linear-gradient(to bottom, var(--scrim-hero-top) 0%, var(--scrim-hero-top-mid) 22%, transparent 45%),
      linear-gradient(transparent 38%, var(--scrim-hero-mid) 70%, var(--scrim-hero-bottom) 100%),
      linear-gradient(90deg, var(--scrim-hero-side) 0%, var(--scrim-hero-side-mid) 45%, transparent 75%);
    /* Fade the scrim itself out to transparent before the bottom edge so there is never a hard seam. */
    mask-image: var(--hero-scrim-mask);
    -webkit-mask-image: var(--hero-scrim-mask);
  }
  .content {
    padding: calc(var(--bar-h) + var(--space-2000)) var(--gutter) clamp(var(--space-1500), 4vw, var(--space-3000));
    max-width: min(68rem, 100%);
    display: grid;
    gap: var(--space-0850);
  }
  .back .content {
    padding-top: calc(var(--bar-h) + var(--space-3750));
  }
  .content :global(h1) {
    font-size: var(--fs-display);
    text-shadow: var(--text-shadow-hero);
  }
  /* A title's logo stands in for its h1 (the h1 stays, for screen readers). */
  .content :global(.logo) {
    display: block;
    max-width: min(28rem, 80%);
    max-height: clamp(5rem, 14vw, 9rem);
    width: auto;
    height: auto;
    object-fit: contain;
    object-position: left bottom;
    filter: var(--drop-shadow-logo);
  }
  @media (max-width: 600px) {
    .hero,
    .hero.tall {
      min-height: 72vh;
    }
    .scrim {
      background:
        linear-gradient(to bottom, var(--scrim-hero-top) 0%, var(--scrim-hero-top-mid) 22%, transparent 45%),
        linear-gradient(transparent 25%, var(--scrim-hero-narrow-mid) 62%, var(--scrim-hero-narrow) 100%);
    }
  }
</style>
