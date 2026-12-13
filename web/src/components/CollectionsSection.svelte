<script lang="ts">
  import type { CollectionRef } from '../lib/api';
  import { plural } from '../lib/format';
  import { collections as collectionsStore } from '../lib/library.svelte';
  import { backdropOf, posterImg } from '../lib/meta';
  import { href } from '../lib/router.svelte';
  import MediaCard from './MediaCard.svelte';

  let { collections }: { collections: CollectionRef[] } = $props();

  const title = $derived(collections.length > 1 ? 'Collections' : 'Collection');
  const cards = $derived(
    collections.map((c) => {
      const cached = collectionsStore.get(c.id);
      return {
        ...c,
        poster: c.poster ?? cached?.poster,
        backdrop: c.backdrop ?? cached?.backdrop,
        count: c.count ?? cached?.count,
      };
    }),
  );
</script>

{#if cards.length}
  <section class="detail-section collections" aria-labelledby="collections-title">
    <div class="detail-section-head">
      <h2 class="detail-section-title" id="collections-title">{title}</h2>
    </div>
    <ul class="poster-grid collections-grid">
      {#each cards as c (c.id)}
        <li>
          <MediaCard
            shape="poster"
            img={posterImg(c) ?? backdropOf(c)}
            href={href.collection(c.id)}
            title={c.name}
            label={c.name}
            sub={c.count != null ? [plural(c.count, 'title')] : []}
          />
        </li>
      {/each}
    </ul>
  </section>
{/if}

<style>
  .collections {
    padding-bottom: var(--space-2000);
  }
  .collections-grid {
    list-style: none;
    margin: 0;
    padding: 0;
  }
</style>
