// Extras in a real browser, against a mocked API (docs/M14-EXTRAS.md, "Clients"): a film's and a
// series' page list the title's extras grouped by type, and a row plays its file in ply's own
// player, which titles the extra. A title with none has no section at all. The unit tests pin
// lib/extras.ts; this pins what the pages do with it.
//
// Self-contained: serves web/dist (build it first: `npm run build`; PLY_E2E_DIST picks another
// directory) and answers every /api/ request with page.route. Needs Google Chrome.
//
//   npm run build && node e2e/extras-ui.mjs
//
// PLY_E2E_ONLY=<text> runs the scenarios whose name contains it. Each scenario names the mutation it
// was confirmed to catch.
import { createServer } from 'node:http';
import { existsSync, readFileSync } from 'node:fs';
import { dirname, extname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from 'playwright-core';
import { eventStream, jobsSnapshot } from './mock-feed.mjs';
import { routeItems } from './mock-items.mjs';

const here = dirname(fileURLToPath(import.meta.url));
const dist = process.env.PLY_E2E_DIST ?? join(here, '..', 'dist');
if (!existsSync(join(dist, 'index.html'))) {
  console.error(`No build in ${dist}: run \`npm run build\` first.`);
  process.exit(2);
}

const results = [];
const check = (name, ok, detail = '') => results.push(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? `  (${detail})` : ''}`);
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

// ---- the app: web/dist over http -----------------------------------------------------------------

const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.json': 'application/json', '.png': 'image/png', '.svg': 'image/svg+xml' };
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

const SHOW = 'Sherlock';
const FILM_TITLE = 603;
const BARE_TITLE = 604;
const SHOW_TITLE = 900;
const row = { durationSec: 6000, container: 'mp4', videoCodec: 'h264', audioCodec: 'aac', width: 1920, height: 1080, progress: null, art: null, matchState: 'matched', needsReview: false };
const ITEMS = [
  { ...row, id: 1, kind: 'movie', title: 'The Matrix', year: 1999, addedAt: 3, titleId: FILM_TITLE },
  { ...row, id: 2, kind: 'movie', title: 'No Extras', year: 2001, addedAt: 2, titleId: BARE_TITLE },
  { ...row, id: 3, kind: 'episode', title: 'The Empty Hearse', episodeTitle: 'The Empty Hearse', show: SHOW, season: 3, episode: 1, addedAt: 1 },
];
// The library's extras: owned by their film or series (title is the owner, as the API sends it).
const EXTRAS = [
  { ...row, id: 60, kind: 'extra', title: 'The Matrix', extraName: 'Making of the Matrix', extraType: 'featurette', addedAt: 0, durationSec: 720 },
  { ...row, id: 61, kind: 'extra', title: 'The Matrix', extraName: 'Gag Reel', extraType: 'other', addedAt: 0, durationSec: 300 },
  { ...row, id: 62, kind: 'extra', title: 'Sherlock', extraName: 'Unlocking Sherlock', extraType: 'other', season: 3, addedAt: 0, durationSec: 3540 },
  // A film's suffix-layout extra: its own name is its title, so the owner is not repeated.
  // It carries its film's year, which the player must not show on an extra.
  { ...row, id: 63, kind: 'extra', title: 'Making of', year: 1999, extraName: 'Making of', extraType: 'featurette', addedAt: 0, durationSec: 240 },
  // A type this build does not know: it reads as an "other" extra, never an error.
  { ...row, id: 64, kind: 'extra', title: 'Heat (1995)', extraName: 'Mystery clip', extraType: 'mystery', addedAt: 0, durationSec: 90 },
];
const titleMeta = (id, kind, title) => ({ id, kind, title, year: 1999, sortTitle: title, genres: [], cast: [], crew: [], source: 'tmdb', locked: false, matchState: 'matched', needsReview: false });
const META = { 1: titleMeta(FILM_TITLE, 'movie', 'The Matrix'), 2: titleMeta(BARE_TITLE, 'movie', 'No Extras'), 3: titleMeta(SHOW_TITLE, 'series', SHOW) };
const detail = (it) => ({
  ...it, path: `/m/${it.id}.mp4`, size: 1, bitrate: 1, streams: [], subtitles: [],
  playback: { method: 'direct', videoAction: 'copy', audioAction: 'copy', audioIndex: 1, reasons: [], url: '', startSec: 0 },
  meta: META[it.id],
});
const local = (e) => ({
  itemId: e.id,
  name: e.extraName,
  type: e.extraType,
  ...(e.season === undefined ? {} : { season: e.season }),
  durationSec: e.durationSec,
});
const EXTRAS_BY_TITLE = {
  [FILM_TITLE]: { extras: [local(EXTRAS[0]), local(EXTRAS[1])] },
  [BARE_TITLE]: { extras: [] },
  [SHOW_TITLE]: { extras: [local(EXTRAS[2])] },
};

/**
 * A fresh page on the mocked server.
 *   extras  what GET /api/titles/{id}/extras answers, by title id (a body), else EXTRAS_BY_TITLE
 * `asked` lists the extras requests by title id; `items` the item details asked for.
 */
async function open(browser, opts = {}) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 800 }, serviceWorkers: 'block' });
  const page = await context.newPage();
  const asked = [];
  const items = [];
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/**', async (route) => {
    const u = new URL(route.request().url());
    const p = u.pathname;
    if (p.startsWith('/api/images/')) return route.fulfill({ status: 404, body: '' });
    if (p === '/api/info') return json(route, { id: 'x', name: 'e2e', version: 'dev', authRequired: false });
    if (p === '/api/scan') return json(route, { running: false, itemCount: ITEMS.length, watching: [] });
    if (p === '/api/items') return routeItems(route, ITEMS);
    if (p === '/api/events') return route.fulfill(eventStream({ jobs: jobsSnapshot(), retry: 60_000 }));
    if (p === '/api/continue' || p === '/api/upcoming' || p === '/api/genres') return json(route, []);
    if (p === '/api/shows') return json(route, [{ show: SHOW, seasons: [3], episodeCount: 1, titleId: SHOW_TITLE, matchState: 'matched', needsReview: false }]);
    if (p === `/api/shows/${encodeURIComponent(SHOW)}`)
      return json(route, { show: SHOW, episodeCount: 1, meta: META[3], seasons: [{ season: 3, name: 'Season 3', episodeCount: 1 }] });
    const t = /^\/api\/titles\/(\d+)\/extras$/.exec(p);
    if (t) {
      const id = Number(t[1]);
      asked.push(id);
      const body = opts.extras?.[id] ?? EXTRAS_BY_TITLE[id];
      return body ? json(route, body) : json(route, { error: 'title not found' }, 404);
    }
    const m = /^\/api\/items\/(\d+)$/.exec(p);
    if (m) {
      items.push(Number(m[1]));
      const it = [...ITEMS, ...EXTRAS].find((i) => i.id === Number(m[1]));
      return it ? json(route, detail(it)) : json(route, { error: 'not found' }, 404);
    }
    return json(route, { error: `unmocked ${p}` }, 404);
  });
  return { context, page, asked, items, errors };
}

const section = (page) => page.locator('section.extras');
const rows = (page) => page.locator('section.extras .extras-list a');
const heads = (page) => page.locator('section.extras h3');
const rowText = async (page, i = 0) => (await rows(page).nth(i).textContent()) ?? '';

const scenarios = {
  // Mutants caught: the section left off a film's page; the groups not split (one heading, or the
  // wrong label); the rows not in the server's order; href.play(titleId) instead of the extra's.
  async 'a film: its extras are grouped by type, and a row plays the file'(browser) {
    const { context, page, asked, errors } = await open(browser);
    await page.goto(`${base}/#/item/1`);
    await section(page).waitFor();
    check('the film’s title was asked for its extras', asked.includes(FILM_TITLE), asked.join());
    const labels = await heads(page).allTextContents();
    check('one heading per type, in the server’s order', labels.join('|') === 'Featurettes|Other extras', labels.join('|'));
    const hrefs = await rows(page).evaluateAll((els) => els.map((e) => e.getAttribute('href')));
    check('the rows are the extras, in the server’s order', hrefs.join('|') === '#/play/60|#/play/61', hrefs.join('|'));
    check('a row names its extra and its duration', (await rowText(page)).includes('Making of the Matrix') && (await rowText(page)).includes('12m'), await rowText(page));
    await rows(page).first().click();
    await page.waitForFunction((id) => location.hash === `#/play/${id}`, 60);
    check('the first row plays its own extra', true);
    check('no page error', errors.length === 0, errors.join('; '));
    await context.close();
  },

  // Mutant caught: the section rendered without its empty check (an "Extras" heading over nothing).
  async 'a title with no extras: no section, though its title is on the page'(browser) {
    const { context, page, asked } = await open(browser);
    await page.goto(`${base}/#/item/2`);
    const title = page.locator('h1').filter({ hasText: 'No Extras' }).first();
    await title.waitFor();
    for (let i = 0; i < 50 && !asked.includes(BARE_TITLE); i++) await sleep(50);
    await sleep(200);
    check('control: the page’s title is shown', (await title.count()) === 1);
    check('control: the title was asked for its extras', asked.includes(BARE_TITLE), asked.join());
    check('no Extras heading', (await page.getByRole('heading', { name: 'Extras', exact: true }).count()) === 0);
    check('no section at all', (await section(page).count()) === 0);
    await context.close();
  },

  // Mutants caught: Show.svelte not rendering the section; the season label left out of a row;
  // a group heading shown for the only group.
  async 'a series: a season’s extra says which season it belongs to'(browser) {
    const { context, page, asked } = await open(browser);
    await page.goto(`${base}/#/shows/${encodeURIComponent(SHOW)}`);
    await rows(page).first().waitFor({ timeout: 8000 });
    check('the series was asked for its extras', asked.includes(SHOW_TITLE), asked.join());
    const text = await rowText(page);
    check('the row names the extra, its season and its duration', text.includes('Unlocking Sherlock') && text.includes('Season 3') && text.includes('59m'), text);
    check('one type: no group heading', (await heads(page).count()) === 0);
    await context.close();
  },

  // Mutants caught: the player using item.title for an extra (it would say "Sherlock"); the
  // subtitle left empty for an extra (as a film's is); a suffix-layout extra's owner repeated
  // in its subtitle ("Featurette · Making of"); an unknown extra type throwing instead of
  // reading "Extra"; the film's year shown on an extra's title.
  async 'the player titles an extra, and says whose it is'(browser) {
    const { context, page, items, errors } = await open(browser);
    await page.goto(`${base}/#/play/62`);
    const title = page.locator('.titles .title').first();
    await title.waitFor({ timeout: 8000 });
    check('the player asked for the extra item', items.includes(62), items.join());
    check('the title is the extra’s name', (await title.textContent())?.trim() === 'Unlocking Sherlock', await title.textContent());
    const sub = (await page.locator('.titles .subtitle').first().textContent())?.trim();
    check('the subtitle is the type label and the owner', sub === 'Extra · Sherlock', sub);

    // A film's suffix-layout extra: its title is its own name, so the type stands alone, and
    // the film's year is not the extra's.
    await page.goto(`${base}/#/play/63`);
    await page.waitForFunction(() => (document.querySelector('.titles .title')?.textContent ?? '').includes('Making of'));
    const extraTitle = (await page.locator('.titles .title').first().textContent())?.trim();
    check('an extra’s player title has no year', extraTitle === 'Making of', extraTitle);
    const own = (await page.locator('.titles .subtitle').first().textContent())?.trim();
    check('an extra named after itself shows the type alone', own === 'Featurette', own);

    // A type this build does not know: the labels fall back rather than throwing.
    await page.goto(`${base}/#/play/64`);
    await page.waitForFunction(() => document.querySelector('.titles .title')?.textContent?.trim() === 'Mystery clip');
    const unknown = (await page.locator('.titles .subtitle').first().textContent())?.trim();
    check('an unknown extra type reads as an Extra, with its owner', unknown === 'Extra · Heat (1995)', unknown);
    check('no page error', errors.length === 0, errors.join('; '));
    await context.close();
  },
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
const failed = results.filter((r) => r.startsWith('FAIL')).length;
console.log(`\n${results.length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
