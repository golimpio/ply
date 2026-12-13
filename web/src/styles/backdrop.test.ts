// The frosted glass of dialogs, menus and the bars must reach every browser. The minifier keeps
// only -webkit-backdrop-filter when a rule spells out both (Safari blurred, Chrome and Firefox
// didn't), so the components write the unprefixed property alone and the build adds the prefix.
import { beforeAll, describe, expect, it } from 'vitest';
import { builtCss } from '../../scripts/built-css.mjs';

let css = '';
beforeAll(async () => {
  css = await builtCss();
}, 60_000);

/** The declarations of each rule whose selector matches, from the minified CSS. */
const rules = (selector: RegExp) => [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => selector.test(m[1])).map((m) => m[2]);
const unprefixed = (body: string) => /(^|;)backdrop-filter:/.test(body);

describe('backdrop-filter in the built CSS', () => {
  it.each([
    ['the dialogs (Dialog, the search palette)', /^dialog\.svelte-/, 2],
    ['the season-row arrows', /^\.arrow(\.back|\.forward)?\.svelte-/, 1],
    ["the header, once scrolled", /^\.bar\.scrolled\.svelte-/, 1],
    ['the tab bar', /^\.tabs\.svelte-/, 1],
  ])('%s: unprefixed, for Chrome and Firefox', (_, selector, at_least) => {
    const blurred = rules(selector).filter((body) => body.includes('backdrop-filter'));
    // Positive control: the rules are there, with a blur.
    expect(blurred.length).toBeGreaterThanOrEqual(at_least);
    for (const body of blurred) expect(unprefixed(body), body).toBe(true);
  });

  it('the badges, rating chips, panels and the setup card are opaque (no glass blur)', () => {
    const blurred = (body: string) => body.includes('backdrop-filter') && !body.includes('backdrop-filter:none');
    const opaque = [/^\.badge/, /\.score-chip/, /\.panel-card/, /\.callout-card/, /\.setup\.svelte-/, /^\.back\.svelte-/];
    for (const sel of opaque) {
      expect(rules(sel).filter(blurred)).toEqual([]);
    }
  });

  it('the header when not scrolled has no backdrop-filter (transparent over hero)', () => {
    // Positive control: the header once scrolled DOES have backdrop-filter.
    const scrolled = rules(/^\.bar\.scrolled\.svelte-/).filter((b) => b.includes('backdrop-filter'));
    expect(scrolled.length).toBeGreaterThanOrEqual(1);

    // When unscrolled, .bar has no backdrop-filter property.
    const unscrolled = rules(/^\.bar(?!\.scrolled)\.svelte-/).filter(unprefixed);
    expect(unscrolled).toEqual([]);
  });

  it('the hero scrim darkens toward the top with --scrim-hero-top', () => {
    const scrimRules = rules(/^\.scrim\.svelte-/).filter((b) => b.includes('--scrim-hero-top'));
    expect(scrimRules.length).toBeGreaterThanOrEqual(1);
    for (const body of scrimRules) {
      expect(body).toContain('--scrim-hero-top');
    }
  });

  it('the scrolled header uses an atmospheric gradient fade into --surface-bar-fade', () => {
    const scrolledBars = rules(/^\.bar\.scrolled\.svelte-/);
    expect(scrolledBars.length).toBeGreaterThanOrEqual(1);
    const grad = scrolledBars.filter((b) => b.includes('--surface-bar') && b.includes('--surface-bar-fade'));
    expect(grad.length).toBeGreaterThanOrEqual(1);
  });

  it('the scrolled header uses a subtle hairline border at the bottom', () => {
    const scrolledBars = rules(/^\.bar\.scrolled\.svelte-/);
    const hairline = scrolledBars.filter((b) => b.includes('--line-hairline'));
    expect(hairline.length).toBeGreaterThanOrEqual(1);
  });

  it('the season row keeps a room either side for its arrows, out of the page margin on a wide screen', () => {
    const rowWrap = rules(/^\.row-wrap\.has-arrows\.svelte-/).filter((b) => b.includes('--season-arrow-room'));
    // The posters are inset by the room, and a wide window pulls that same room out of the page margin.
    expect(rowWrap.some((b) => b.includes('padding-inline'))).toBe(true);
    expect(rowWrap.some((b) => b.includes('margin-inline'))).toBe(true);
    // The room is the arrow, its inset and its gap: the arrow must agree with it.
    const arrows = rules(/^\.arrow(\.back|\.forward)?\.svelte-/);
    expect(arrows.some((b) => b.includes('width:var(--season-arrow-w)'))).toBe(true);
    expect(arrows.some((b) => b.includes('left:var(--season-arrow-inset)'))).toBe(true);
    expect(arrows.some((b) => b.includes('right:var(--season-arrow-inset)'))).toBe(true);
    expect(css).toMatch(/--season-arrow-room:calc\(/);
  });

  it('the hero backdrop and scrim fade smoothly to transparent at the bottom without a hard seam', () => {
    const backdropRules = rules(/^\.backdrop\.svelte-/);
    expect(backdropRules.some((b) => b.includes('--hero-backdrop-mask'))).toBe(true);

    const scrimRules = rules(/^\.scrim\.svelte-/);
    expect(scrimRules.some((b) => b.includes('--hero-scrim-mask'))).toBe(true);

    const lightRules = rules(/^\.light\.svelte-/);
    expect(lightRules.some((b) => b.includes('--ambient-wash'))).toBe(true);
  });

  it('the detail column stays left-aligned rather than centred on a wide screen', () => {
    const pageContainer = rules(/(?:^|,)\.page-container(?:,|$)/);
    // Positive control: .page-container (Settings, Activity) is centred on a wide screen.
    expect(pageContainer.some((b) => b.includes('margin-inline:auto'))).toBe(true);

    const detailBody = rules(/(?:^|,)\.detail-body(?:,|$)/);
    expect(detailBody.length).toBeGreaterThanOrEqual(1);
    expect(detailBody.some((b) => b.includes('max-width:var(--detail-max)'))).toBe(true);
    for (const body of detailBody) {
      expect(body).not.toContain('margin-inline:auto');
    }
  });

  it('uses consistent rounded corners across rows, badges, and callout panels', () => {
    expect(css).toMatch(/--radius-sm:var\(--radius-6\)/);
    expect(css).toMatch(/--radius-row:var\(--radius-item\)/);

    const review = rules(/(?:^|,)\.review-note(?:,|$)/);
    expect(review.some((b) => b.includes('border-radius:var(--radius-lg)'))).toBe(true);
  });

  it('no rule anywhere has the -webkit- form alone', () => {
    const lone = [...css.matchAll(/([^{}]+)\{([^{}]*)\}/g)].filter((m) => m[2].includes('-webkit-backdrop-filter') && !unprefixed(m[2])).map((m) => m[1]);
    expect(lone).toEqual([]);
  });
});
