// The shared tap and click targets are at least 44 px on every device: one --target-min token
// (2.75rem) is the least a .btn, .chip, Back button, rail arrow, player control or jump-rail letter
// accepts. The minified build is what ships, so this asserts the values there.
import { beforeAll, describe, expect, it } from 'vitest';
import { builtCss } from '../../scripts/built-css.mjs';

let css = '';
beforeAll(async () => {
  css = await builtCss();
}, 60_000);

/** The declarations of each rule whose selector matches, from the minified CSS. */
const rules = (selector: RegExp) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => selector.test(m[1])).map((m) => m[2]);

describe('44 px tap targets in the built CSS', () => {
  it('sets the least target to 2.75rem and derives the shared control height from it', () => {
    // Mutants: --target-min shrunk to 2.5rem; --control-h back to a raw 2.5rem.
    expect(css).toMatch(/--target-min:2\.75rem/);
    expect(css).toMatch(/--control-h:var\(--target-min\)/);
  });

  it('sizes the shared chips with the token', () => {
    // Mutant: .chip min-height back to 2.25rem.
    expect(rules(/^\.chip$/).some((b) => b.includes('min-height:var(--target-min)'))).toBe(true);
  });

  it('keeps Back, the rail arrows and the player controls at 44 px', () => {
    // Mutants: BackButton min-height 2.25rem; rail arrows 2rem; .ctl 2.5rem again on phones.
    expect(rules(/^\.back\.svelte-/).some((b) => b.includes('min-height:var(--target-min)'))).toBe(true);
    expect(
      rules(/^\.arrows\.svelte-/).some((b) => b.includes('min-height:var(--target-min)') && b.includes('width:var(--target-min)')),
    ).toBe(true);
    expect(rules(/^\.ctl\.svelte-/).some((b) => b.includes('width:var(--target-min)'))).toBe(true);
    // The phone override that shrank the controls to 40 px is gone.
    expect(rules(/^\.ctl\.svelte-/).filter((b) => b.includes('2.5rem'))).toEqual([]);
  });

  it('gives the jump rail a finger-wide hit area while its letters stay compact', () => {
    // Mutants: no ::before, or a hit area narrower than --target-min.
    expect(rules(/^\.az\.svelte-.*:before/).some((b) => b.includes('--target-min'))).toBe(true);
  });
});
