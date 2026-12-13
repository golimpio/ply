// Play paints from the details cache and keeps its player (WP8). A library refresh (a scan, the tab
// coming back, which bump app.libraryVersion) must not tear down a player that is playing.
// Mutants caught: `untrack` dropped around loadDetail (the effect re-runs on the version, clears the
// copy and unmounts the player); Play ignoring the cached copy (nothing painted while the fetch hangs).
import { flushSync, mount, unmount } from 'svelte';
import { describe, expect, it, vi } from 'vitest';
import type { ItemDetail } from '../lib/api';
import { app } from '../lib/state.svelte';

const calls = vi.hoisted(() => ({ n: 0 }));
// The cache as Play sees it: a copy at once, the fresh detail never answering (a share gone slow).
// Like the real one, it reads the library version.
vi.mock('../lib/details.svelte', async () => {
  const { app } = await import('../lib/state.svelte');
  return {
    detail: (id: number) => {
      void app.libraryVersion;
      calls.n++;
      return { cached: { id, kind: 'movie', title: 'Heat', streams: [], subtitles: [] }, fresh: new Promise<ItemDetail>(() => {}) };
    },
  };
});
// The player itself is not under test: a small component stands in for it.
vi.mock('../components/Player.svelte', async () => ({ default: (await import('../components/PlyLogo.svelte')).default }));

const { default: Play } = await import('./Play.svelte');

describe('Play', () => {
  it('starts from the cached copy and keeps its player through a library refresh', () => {
    const target = document.body.appendChild(document.createElement('div'));
    const c = mount(Play, { target, props: { id: 7 } });
    flushSync();
    try {
      const player = target.querySelector('svg.ply-logo');
      expect(player).not.toBeNull(); // painted from the copy, though the fetch hangs
      expect(target.querySelector('.status')).toBeNull();
      expect(calls.n).toBe(1);

      app.libraryVersion++;
      flushSync();
      expect(calls.n).toBe(1); // the cache is not asked again
      expect(target.querySelector('svg.ply-logo')).toBe(player); // the same player, not a new one
    } finally {
      unmount(c);
      target.remove();
    }
  });
});
