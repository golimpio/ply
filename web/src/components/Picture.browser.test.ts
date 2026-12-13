// Slow-NAS artwork (WP8): the title tile stands under an image until it has loaded, so a slow
// share never shows blank slabs, and a fallback season card (the show's poster on every season)
// carries the season's number.
// Mutants caught: the `.under` tile dropped (no tile while loading); `class:gone` never set (the
// tile stays visible over a transparent logo); the delayed hide dropped (a blank frame mid-fade); SeasonRow's `.code` dropped or shown for Specials.
import '../styles/tokens.css';
import { flushSync, mount, unmount, type Component } from 'svelte';
import { describe, expect, it } from 'vitest';
import Picture from './Picture.svelte';
import SeasonRow from './SeasonRow.svelte';

// A 1×1 PNG: loads at once, without a network.
const PIXEL =
  'data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=';

// eslint-disable-next-line @typescript-eslint/no-explicit-any
function place<P extends Record<string, any>>(component: Component<P>, props: P) {
  const target = document.body.appendChild(document.createElement('div'));
  const c = mount(component, { target, props });
  flushSync();
  return {
    target,
    close() {
      unmount(c);
      target.remove();
    },
  };
}

const until = async (what: string, ok: () => boolean) => {
  for (let i = 0; i < 100 && !ok(); i++) await new Promise((r) => setTimeout(r, 20));
  if (!ok()) throw new Error(`timed out: ${what}`);
};

describe('Picture', () => {
  it('shows the title tile while the image has not loaded', () => {
    // `hold`: the address is not asked for yet, as on a slow share's first paint.
    const p = place(Picture, { img: { src: PIXEL }, ratio: '2 / 3', label: 'Arrival', hold: true });
    try {
      const under = p.target.querySelector<HTMLElement>('.under')!;
      expect(p.target.querySelector('img')).not.toBeNull(); // the image is there, still loading
      expect(under.querySelector('.tile')?.textContent).toBe('A');
      expect(getComputedStyle(under).visibility).toBe('visible');
    } finally {
      p.close();
    }
  });

  it('hides the tile once the image has faded in over it', async () => {
    // Fetched from the test server, so it arrives after the first paint, as from a share.
    const src = `/icon-192.png?t=${Date.now()}`;
    const p = place(Picture, { img: { src }, ratio: '2 / 3', label: 'Arrival', eager: true });
    try {
      const under = p.target.querySelector<HTMLElement>('.under')!;
      expect(getComputedStyle(under).visibility).toBe('visible'); // positive control: the tile is there while it loads
      await until('image loaded', () => !!p.target.querySelector('img.loaded'));
      // Still there while the image fades in over it (--motion-image): no blank frame between.
      expect(getComputedStyle(under).visibility).toBe('visible');
      await until('tile hidden', () => getComputedStyle(under).visibility === 'hidden');
    } finally {
      p.close();
    }
  });
});

describe('SeasonRow', () => {
  const card = (season: number, name: string) => ({ season, name, poster: null, fallback: true, episodes: 3, badge: null });

  it('marks a fallback season card with its number, but not Specials', () => {
    const p = place(SeasonRow, {
      seasons: [card(0, 'Specials'), card(1, 'Season 1'), card(12, 'The Long Night')],
      selected: 1,
      onselect: () => {},
      panel: 'episodes',
      label: 'Show',
      ready: true,
    });
    try {
      const overs = [...p.target.querySelectorAll('.over')];
      expect(overs).toHaveLength(3);
      expect(overs.map((o) => o.querySelector('.code')?.textContent ?? null)).toEqual([null, 'S01', 'S12']);
      expect(overs[2].textContent).toContain('The Long Night');
    } finally {
      p.close();
    }
  });
});
