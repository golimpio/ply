// Accessibility, in a real browser against a mocked API (WP9): axe-core on the main pages, at a
// phone's width and a desktop's, in Cinema Dark and Warm Paper; and 200 % zoom, which is a desktop
// window at half its width in CSS pixels: no page may scroll sideways there, and the navigation
// stays reachable.
//
// Self-contained: serves web/dist (build it first: `npm run build`; PLY_E2E_DIST picks another
// directory) and answers every /api/ request with page.route. Needs Google Chrome.
//
//   npm run build && node e2e/a11y-ui.mjs
//
// PLY_E2E_ONLY=<text> runs the scenarios whose name contains it. A violation fails only at axe's
// "serious" or "critical" impact; the rest are listed, to be looked at.
import { createServer } from 'node:http';
import { existsSync, readFileSync } from 'node:fs';
import { createRequire } from 'node:module';
import { dirname, extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';
import { routeItems } from './mock-items.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const dist = process.env.PLY_E2E_DIST ?? join(here, '..', 'dist');
if (!existsSync(join(dist, 'index.html'))) {
  console.error(`No build in ${dist}: run \`npm run build\` first.`);
  process.exit(2);
}
const axeSource = readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8');

const results = [];
const notes = [];
const check = (name, ok, detail = '') => results.push(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? `  (${detail})` : ''}`);

// ---- the app: web/dist over http -----------------------------------------------------------------

const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.png': 'image/png', '.svg': 'image/svg+xml', '.woff2': 'font/woff2' };
const server = createServer((req, res) => {
  const path = new URL(req.url, 'http://x').pathname;
  const file = path === '/' ? join(dist, 'index.html') : join(dist, path);
  if (!file.startsWith(dist) || !existsSync(file) || file === dist) {
    res.writeHead(404).end();
    return;
  }
  res.writeHead(200, { 'content-type': types[extname(file)] ?? 'application/octet-stream' }).end(readFileSync(file));
});
await new Promise((r) => server.listen(0, '127.0.0.1', r));
const base = `http://127.0.0.1:${server.address().port}`;

// ---- the mocked server ---------------------------------------------------------------------------

const SHOW = 'Cool Show';
const row = { container: 'mkv', videoCodec: 'h264', audioCodec: 'aac', width: 1920, height: 1080, progress: null, art: null, matchState: 'matched', needsReview: false };
const ITEMS = [
  { ...row, id: 1, kind: 'movie', title: 'Heat', year: 1995, durationSec: 10_680, addedAt: 4, hdr: 'HDR10', width: 3840, height: 2160 },
  { ...row, id: 2, kind: 'movie', title: 'Brazil', year: 1985, durationSec: 8_520, addedAt: 3, progress: { positionSec: 1200, watched: false } },
  { ...row, id: 3, kind: 'episode', title: 'Pilot', episodeTitle: 'Pilot', show: SHOW, season: 1, episode: 1, durationSec: 2700, addedAt: 2 },
  { ...row, id: 4, kind: 'episode', title: 'Second', episodeTitle: 'Second', show: SHOW, season: 1, episode: 2, durationSec: 2700, addedAt: 1 },
];
const DETAIL = {
  path: 'file.mkv', folder: '/Volumes/NAS', size: 2_147_483_648, bitrate: 3_000_000,
  streams: [{ index: 0, type: 'video', codec: 'h264', width: 1920, height: 1080, default: true }, { index: 1, type: 'audio', codec: 'aac', channels: 2, language: 'eng', default: true }],
  subtitles: [{ key: '2', language: 'eng', format: 'subrip', image: false }],
  playback: { method: 'direct', videoAction: 'copy', audioAction: 'copy', audioIndex: 1, startSec: 0, url: '', reasons: [] },
};
const SETTINGS = { ratingsPrimary: 'imdb', ratingsShown: ['imdb'] };

async function open(browser, { width, height = 900, theme = 'dark' }) {
  const context = await browser.newContext({ viewport: { width, height }, colorScheme: theme, reducedMotion: 'reduce', serviceWorkers: 'block' });
  if (theme === 'light') await context.addInitScript(() => localStorage.setItem('ply.theme', 'light'));
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/**', async (route) => {
    const p = new URL(route.request().url()).pathname;
    if (p.startsWith('/api/images/')) return route.fulfill({ status: 404, body: '' });
    if (p === '/api/info') return json(route, { id: 'x', name: 'e2e', version: 'dev', authRequired: false });
    if (p === '/api/scan') return json(route, { running: false, itemCount: ITEMS.length, watching: [] });
    if (p === '/api/items') return routeItems(route, ITEMS);
    if (p === '/api/continue') return json(route, [ITEMS[1], { ...ITEMS[2], progress: { positionSec: 600, watched: false } }]);
    if (p === '/api/upcoming' || p === '/api/genres' || p === '/api/collections' || p === '/api/receivers') return json(route, []);
    if (p === '/api/shows') return json(route, [{ show: SHOW, seasons: [1], episodeCount: 2, matchState: 'matched', needsReview: false }]);
    if (p === '/api/settings') return json(route, SETTINGS);
    const m = /^\/api\/items\/(\d+)$/.exec(p);
    if (m) {
      const it = ITEMS.find((i) => i.id === Number(m[1]));
      // An episode transcodes, so a page shows the transcode method too.
      const playback = it?.kind === 'episode' ? { ...DETAIL.playback, method: 'transcode', videoAction: 'transcode' } : DETAIL.playback;
      return it ? json(route, { ...it, ...DETAIL, playback }) : json(route, { error: 'not found' }, 404);
    }
    // Anything else (activity feeds, folders, keys...) is empty here: the page still draws.
    return json(route, {}, 200);
  });
  return { context, page, errors };
}

const PAGES = [
  ['Home', '#/', 'main .programme a.card'],
  ['Films', '#/movies', 'main .card'],
  ['Series', '#/shows', 'main .card'],
  ['a film', '#/item/1', 'main h1'],
  ['an episode', '#/item/3', 'main h1'],
  ['a series', `#/shows/${encodeURIComponent(SHOW)}`, 'main h1'],
  ['Settings', '#/settings', 'main h1'],
];

async function visit(page, hash, ready) {
  await page.goto(`${base}/${hash}`);
  await page.locator(ready).first().waitFor({ timeout: 8000 });
  await page.waitForTimeout(150); // the page's own fade (motion is reduced, but layout settles)
}

/** axe's violations on the page, as { id, impact, nodes } with the first offending selectors. */
async function audit(page) {
  await page.evaluate(axeSource);
  return page.evaluate(async () => {
    // eslint-disable-next-line no-undef
    const r = await axe.run(document, { resultTypes: ['violations'] });
    return r.violations.map((v) => ({ id: v.id, impact: v.impact, nodes: v.nodes.slice(0, 3).map((n) => {
      const d = n.any[0]?.data; // color-contrast: the colours and the ratio
      return n.target.join(' ') + (d?.contrastRatio ? ` ${d.fgColor} on ${d.bgColor} = ${d.contrastRatio}:1` : '');
    }) }));
  });
}

const scenarios = {};
for (const theme of ['dark', 'light']) {
  for (const width of [390, 1280]) {
    // Mutants caught: Home's icon-only resume link without its aria-label (link-name); --text-faint, the
    // accent pill's ground, Warm Paper's --ok, --warn and --accent at their old values (color-contrast).
    scenarios[`axe: ${theme}, ${width} px`] = async (browser) => {
      const { context, page, errors } = await open(browser, { width, theme });
      for (const [name, hash, ready] of PAGES) {
        await visit(page, hash, ready);
        if (theme === 'light') check(`${name} (${width}): the light theme is on (control)`, (await page.evaluate(() => document.documentElement.dataset.theme)) === 'light');
        // Positive controls: check that the controls and badges we want to audit are actually present.
        if (name === 'Home') check(`Home (${width}): a compact playback link is visible (control)`, (await page.locator('.resume-play.icon').count()) > 0);
        if (name === 'a film') check(`a film (${theme} ${width}): its HDR badge is there (control)`, (await page.locator('.badge.hdr').count()) > 0);
        if (name === 'an episode') check(`an episode (${theme} ${width}): its transcode method is there (control)`, (await page.locator('.badge.method.transcode').count()) > 0);
        const found = await audit(page);
        const bad = found.filter((v) => v.impact === 'serious' || v.impact === 'critical');
        for (const v of found.filter((v) => !bad.includes(v))) notes.push(`${theme} ${width} ${name}: ${v.impact} ${v.id} ${v.nodes.join(', ')}`);
        check(`${name}, ${theme}, ${width} px: no serious or critical axe violation`, bad.length === 0, bad.map((v) => `${v.id} @ ${v.nodes.join(', ')}`).join(' | '));
      }
      check(`${theme} ${width}: no page error`, errors.length === 0, errors.join('; '));
      await context.close();
    };
  }
}

// 200 %: a 1280 × 800 window at twice the size is 640 × 400 CSS pixels (WCAG 1.4.4, 1.4.10).
// Mutants caught: a 45rem min-width on Home's stage (80 px of sideways scroll).
scenarios['200 % zoom: no sideways scroll, the navigation reachable'] = async (browser) => {
  const { context, page, errors } = await open(browser, { width: 640, height: 400 });
  for (const [name, hash, ready] of PAGES) {
    await visit(page, hash, ready);
    const over = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
    check(`${name} at 200 %: no sideways scroll`, over <= 0, `${over}px too wide`);
  }
  const nav = page.locator('header nav a[href="#/movies"], nav[aria-label] a[href="#/movies"]').first();
  check('at 200 %: Films is reachable from the page', (await nav.count()) === 1 && (await nav.isVisible()));
  check('200 %: no page error', errors.length === 0, errors.join('; '));
  await context.close();
};

const browser = await chromium.launch({ channel: 'chrome', headless: true });
const only = process.env.PLY_E2E_ONLY;
try {
  for (const [name, run] of Object.entries(scenarios)) {
    if (only && !name.includes(only)) continue;
    try {
      await run(browser);
    } catch (e) {
      check(name, false, e instanceof Error ? e.message.split('\n')[0] : String(e));
    }
  }
} finally {
  await browser.close();
  server.close();
}
console.log(results.join('\n'));
if (notes.length) console.log(`\nMinor or moderate, to look at:\n${[...new Set(notes)].join('\n')}`);
const failed = results.filter((r) => r.startsWith('FAIL')).length;
console.log(`\n${results.length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
