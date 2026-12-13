<script lang="ts">
  import Icon from './Icon.svelte';

  // A "more actions" button, or a labelled one when `text` is given, and the list it opens: links
  // and actions, with a check on the items that are on. Arrow keys move through the items, Escape
  // or a click elsewhere closes it.
  export type MenuItem = {
    label: string;
    /** Run on choose (an action); ignored when `href` is set. */
    run?: () => void;
    /** A link (URL-state toggles); when set the item is an <a>. */
    href?: string;
    /** A toggle's on state, shown as a check and read by assistive tech. */
    checked?: boolean;
    hidden?: boolean;
  };

  let {
    label = 'More actions',
    items,
    text = '',
    count = 0,
  }: {
    label?: string;
    items: MenuItem[];
    /** Visible trigger text (an icon button when empty). */
    text?: string;
    /** Active count, shown as a badge and in the label. */
    count?: number;
  } = $props();

  let open = $state(false);
  let root = $state<HTMLDivElement>();
  let button = $state<HTMLButtonElement>();
  const shown = $derived(items.filter((i) => !i.hidden));
  const triggerLabel = $derived(count > 0 ? `${label}, ${count} active` : label);

  function buttons(): HTMLElement[] {
    return root ? [...root.querySelectorAll<HTMLElement>('[role^="menuitem"]')] : [];
  }

  function toggle() {
    open = !open;
    if (open) queueMicrotask(() => buttons()[0]?.focus());
  }

  function close(refocus = true) {
    open = false;
    if (refocus) button?.focus();
  }

  function onkeydown(e: KeyboardEvent) {
    if (!open) return;
    const list = buttons();
    const i = list.indexOf(document.activeElement as HTMLElement);
    if (e.key === 'Escape') {
      e.preventDefault();
      close();
    } else if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      const n = list.length;
      list[(i + (e.key === 'ArrowDown' ? 1 : n - 1) + n) % n]?.focus();
    } else if (e.key === 'Tab') {
      close(false);
    }
  }
</script>

<svelte:window
  onpointerdown={(e) => {
    if (open && root && !root.contains(e.target as Node)) close(false);
  }}
/>

<!-- svelte-ignore a11y_no_static_element_interactions -->
<div class="menu" bind:this={root} {onkeydown}>
  <button
    bind:this={button}
    class="btn"
    class:icon={!text}
    aria-label={triggerLabel}
    aria-haspopup="menu"
    aria-expanded={open}
    onclick={toggle}
  >
    {#if text}
      <span>{text}</span>
      {#if count > 0}<span class="count tabular">{count}</span>{/if}
    {:else}
      <Icon name="more" />
    {/if}
  </button>
  {#if open}
    <div class="list panel-card" role="menu" aria-label={label}>
      {#each shown as item (item.label)}
        {#if item.href}
          <a role={item.checked !== undefined ? 'menuitemcheckbox' : 'menuitem'} aria-checked={item.checked} href={item.href} onclick={() => close(false)}>
            {#if item.checked}<Icon name="check" />{/if}<span class="label">{item.label}</span>
          </a>
        {:else}
          <button role={item.checked !== undefined ? 'menuitemcheckbox' : 'menuitem'} onclick={() => { close(); item.run?.(); }}>
            {#if item.checked}<Icon name="check" />{/if}<span class="label">{item.label}</span>
          </button>
        {/if}
      {/each}
    </div>
  {/if}
</div>

<style>
  .menu {
    position: relative;
    display: inline-block;
  }
  .count {
    margin-left: var(--space-0400);
    padding: 0 var(--space-0350);
    border-radius: var(--radius-pill);
    background: var(--text);
    color: var(--text-inverse);
    font-size: var(--fs-xs);
    font-weight: var(--fw-bold);
    line-height: var(--lh-tight);
  }
  .list {
    position: absolute;
    z-index: var(--z-bar);
    top: calc(100% + 0.4rem);
    left: 0;
    min-width: 13rem;
    padding: var(--space-0350);
    display: grid;
    box-shadow: var(--shadow-menu);
  }
  [role^='menuitem'] {
    display: flex;
    align-items: center;
    gap: var(--space-0500);
    padding: var(--space-0600) var(--space-0800);
    font: inherit;
    text-align: left;
    color: var(--text);
    text-decoration: none;
    background: transparent;
    border: 0;
    border-radius: var(--radius-item);
    cursor: pointer;
    transition: background var(--motion-hover) var(--ease);
  }
  [role^='menuitem'] :global(svg) {
    width: 1em;
    height: 1em;
    flex: none;
    color: var(--ok);
  }
  [role^='menuitem']:hover,
  [role^='menuitem']:focus-visible {
    background: var(--fill-hover);
    outline: none;
  }
</style>
