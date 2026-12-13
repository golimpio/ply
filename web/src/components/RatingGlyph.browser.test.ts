// The rating glyphs are brand marks: the same colours in Cinema Dark and Warm Paper (WP9).
// Mutants caught: the IMDb mark on --warn/--on-warn again (Warm Paper turns it dark amber); the
// Metacritic m drawn in --text (dark ink on the black disc in Warm Paper: no m at all).
import '../styles/tokens.css';
import { flushSync, mount, unmount } from 'svelte';
import { afterEach, describe, expect, it } from 'vitest';
import RatingGlyph from './RatingGlyph.svelte';

const fill = (root: Element, sel: string) => getComputedStyle(root.querySelector(sel)!).fill;
/** WCAG relative luminance of an rgb() colour. */
function luminance(rgb: string): number {
  const [r, g, b] = (rgb.match(/[\d.]+/g) ?? []).slice(0, 3).map((n) => {
    const c = Number(n) / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}
const contrast = (a: string, b: string) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};

function glyphs() {
  const target = document.body.appendChild(document.createElement('div'));
  const a = mount(RatingGlyph, { target, props: { entry: { source: 'imdb', score100: 83 } } });
  const b = mount(RatingGlyph, { target, props: { entry: { source: 'metacritic', score100: 76 } } });
  flushSync();
  return { target, close: () => (unmount(a), unmount(b), target.remove()) };
}

afterEach(() => delete document.documentElement.dataset.theme);

describe('RatingGlyph in both themes', () => {
  it('keeps the IMDb mark yellow and black, and the Metacritic m readable', () => {
    const g = glyphs();
    try {
      const look = () => ({
        imdbBg: fill(g.target, '.imdb-bg'),
        imdbText: fill(g.target, '.imdb-text'),
        m: fill(g.target, '.metacritic-m'),
        disc: fill(g.target, '.metacritic-bg'),
      });
      const dark = look();
      document.documentElement.dataset.theme = 'light';
      const light = look();
      expect(dark.imdbBg).toBe('rgb(255, 207, 112)'); // control: the brand yellow, in Cinema Dark
      expect(light.imdbBg).toBe(dark.imdbBg);
      expect(light.imdbText).toBe(dark.imdbText);
      for (const t of [dark, light]) expect(contrast(t.m, t.disc)).toBeGreaterThanOrEqual(4.5);
    } finally {
      g.close();
    }
  });
});
