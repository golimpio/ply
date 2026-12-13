<script lang="ts">
  import { untrack } from 'svelte';
  import type { Img } from '../lib/meta';
  import Tile from './Tile.svelte';

  // An image in a fixed-ratio frame that fades in once loaded, with the
  // generated title tile standing in when there is none or it fails, and
  // under it while it loads (a slow NAS never leaves a blank slab).
  // `priority` (a virtual grid's): high loads at once, before the rest; low
  // lazily, after it. `eager` is high. `hold` (a virtual grid's new row): not
  // asked for yet; once released it loads, and a later hold changes nothing.
  let {
    img,
    ratio,
    label = '',
    sizes = undefined,
    eager = false,
    priority = undefined,
    hold = false,
    fit = 'cover',
    onload = undefined,
  }: {
    img: Img | null;
    ratio: string;
    label?: string;
    sizes?: string;
    eager?: boolean;
    priority?: 'high' | 'low';
    hold?: boolean;
    fit?: 'cover' | 'contain';
    onload?: (el: HTMLImageElement) => void;
  } = $props();
  const urgent = $derived(eager || priority === 'high');
  let released = $state(false);
  $effect.pre(() => {
    if (!hold) released = true;
  });
  const asked = $derived(released || !hold);

  let el = $state<HTMLImageElement>();
  let loaded = $state(false);
  let failed = $state(false);

  // Reset only when the address changes: a new Img object with the same src
  // (the page swapping a cached summary for the full detail) loads nothing
  // new, so no load event would come to show it again.
  const src = $derived(img?.src ?? '');
  $effect(() => {
    void src;
    failed = false;
    // A cached image can finish before the load listener is attached.
    const node = untrack(() => el);
    loaded = !!node?.complete && node.naturalWidth > 0;
  });
  $effect(() => {
    if (el?.complete && el.naturalWidth > 0) {
      loaded = true;
      onload?.(el);
    }
  });
  // Dropped before it has loaded (a virtual grid's row scrolled away): let go of the request.
  $effect(() => {
    const node = el;
    return () => {
      if (!node || node.complete) return;
      node.removeAttribute('srcset');
      node.removeAttribute('src');
    };
  });
</script>

<div class="picture" style:aspect-ratio={ratio} data-art>
  {#if !img?.src || failed}
    <Tile title={label} {ratio} />
  {:else}
    <div class="under" class:gone={loaded}><Tile title={label} {ratio} /></div>
    <img
      bind:this={el}
      src={asked ? img.src : undefined}
      srcset={asked ? img.srcset : undefined}
      {sizes}
      alt=""
      loading={urgent ? 'eager' : 'lazy'}
      fetchpriority={urgent ? 'high' : (priority ?? 'auto')}
      decoding="async"
      style:object-fit={fit}
      class:loaded
      onload={() => {
        loaded = true;
        if (el) onload?.(el);
      }}
      onerror={() => (failed = true)}
    />
  {/if}
</div>

<style>
  .picture {
    position: relative;
    width: 100%;
    overflow: hidden;
    border-radius: inherit;
    background: var(--surface-raised);
  }
  /* Hidden once the image has faded in over it, not before: no blank frame between the two. */
  .under {
    position: absolute;
    inset: 0;
  }
  .under.gone {
    visibility: hidden;
    /* After the fade; a new address shows it again at once (the base rule has no delay). */
    transition-property: visibility;
    transition-delay: var(--motion-image);
  }
  img {
    position: relative; /* over the tile */
    width: 100%;
    height: 100%;
    opacity: 0;
    transition: opacity var(--motion-image) var(--ease);
  }
  img.loaded {
    opacity: 1;
  }
  .picture :global(.tile) {
    height: 100%;
    border-radius: inherit;
  }
</style>
