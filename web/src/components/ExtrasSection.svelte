<script lang="ts">
  import { api } from '../lib/api';
  import { groupExtras, seasonLabel } from '../lib/extras';
  import { formatDuration } from '../lib/format';
  import { resource } from '../lib/resource.svelte';
  import { href } from '../lib/router.svelte';
  import { app } from '../lib/state.svelte';
  import Icon from './Icon.svelte';

  // A title's extras (docs/M14-EXTRAS.md, "Clients"): one group per type, each row playing its file
  // in ply's player. A title with none has no section at all.
  let { titleId }: { titleId: number } = $props();

  const list = resource(() => {
    void app.libraryVersion; // an extra indexed is a change of the library
    return api.extras(titleId);
  });
  const groups = $derived(groupExtras(list.data?.extras ?? []));
</script>

{#if groups.length}
  <section class="detail-section extras" aria-labelledby="extras-title">
    <div class="detail-section-head">
      <h2 class="detail-section-title" id="extras-title">Extras</h2>
    </div>
    {#each groups as group (group.type)}
      <div class="extras-group">
        {#if groups.length > 1}
          <h3 class="editorial-kicker">{group.label}</h3>
        {/if}
        <ul class="extras-list">
          {#each group.items as extra (extra.itemId)}
            <li>
              <a class="link" href={href.play(extra.itemId)}>
                <Icon name="play" />
                <span class="truncate">{extra.name}</span>
                {#if extra.season !== undefined}<span class="muted">{seasonLabel(extra.season)}</span>{/if}
                {#if extra.durationSec}<span class="muted tabular">{formatDuration(extra.durationSec)}</span>{/if}
              </a>
            </li>
          {/each}
        </ul>
      </div>
    {/each}
  </section>
{/if}

<style>
  .extras {
    padding-bottom: var(--space-2000);
  }
  .extras-group + .extras-group {
    margin-top: var(--space-1250);
  }
  .extras-group h3 {
    margin: 0 0 var(--space-0500);
  }
  .extras-list {
    list-style: none;
    margin: 0;
    padding: 0;
    display: grid;
  }
  .extras-list a {
    display: flex;
    align-items: center;
    gap: var(--space-0750);
    padding: var(--space-0400) 0;
  }
  .extras-list a:hover {
    color: var(--accent);
  }
  .extras-list :global(svg) {
    width: 1em;
    height: 1em;
    flex: none;
  }
  .extras-list .truncate {
    min-width: 0;
  }
</style>
