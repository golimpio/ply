// The Home page after the Lumière v2 cleanup: one deterministic editorial feature painted from the
// library entry at once, no mood lens / Shuffle / Double Bill, and honest rails — Continue watching,
// Highest rated, Under 100 minutes, New releases, Recently added — in that order, with no numbered
// chapter prefixes and a live "Ends HH:MM" on the under-100 cards.
//
// Self-contained: serves web/dist (build it first: `npm run build`; PLY_E2E_DIST picks another
// directory) and answers every /api/ request with page.route. Needs Google Chrome.
import { createServer } from 'node:http';
import { existsSync, readFileSync } from 'node:fs';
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

const results = [];
const check = (name, ok, detail = '') => results.push(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? `  (${detail})` : ''}`);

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

const rating = (source, value, scale, score100) => ({ source, value, scale, score100 });
const film = (id, title, o = {}) => ({
  id,
  kind: 'movie',
  title,
  sortTitle: title,
  year: 2020,
  durationSec: 7000,
  addedAt: id,
  art: null,
  poster: `/api/images/tmdb/w342/f${id}.jpg`,
  rating: null,
  watched: false,
  progress: null,
  width: 1920,
  height: 1080,
  container: 'mkv',
  videoCodec: 'h264',
  audioCodec: 'aac',
  matchState: 'matched',
  needsReview: false,
  ...o,
});
const ITEMS = [
  film(1, 'Newest Unwatched', { addedAt: 100, backdrop: '/api/images/tmdb/w1280/f1.jpg', year: 2024, rating: rating('imdb', 8.5, 10, 85) }),
  film(2, 'Rated Classic', { addedAt: 90, backdrop: '/api/images/tmdb/w1280/f2.jpg', year: 1995, durationSec: 5000, rating: rating('imdb', 9, 10, 90) }),
  film(3, 'Short One', { addedAt: 80, year: 2023, durationSec: 5400, rating: rating('rt_critics', 95, 100, 95) }),
  film(4, 'No Rating', { addedAt: 70, year: 2010 }),
];

async function open(browser) {
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 }, serviceWorkers: 'block' });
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
    if (p === '/api/continue') return json(route, [{ ...film(5, 'In Progress', { addedAt: 110 }), progress: { positionSec: 1000, watched: false } }]);
    if (p === '/api/upcoming' || p === '/api/genres') return json(route, []);
    if (p === '/api/shows') return json(route, []);
    if (p === '/api/settings') return json(route, { metadataEnabled: false, metadataForcedOff: true });
    const m = /^\/api\/items\/(\d+)$/.exec(p);
    if (m) return json(route, { ...ITEMS.find((i) => i.id === Number(m[1])), meta: {}, streams: [] });
    return json(route, { error: `unmocked ${p}` }, 404);
  });
  await page.goto(`${base}/#/`);
  await page.locator('.hero').waitFor();
  return { context, page, errors };
}

const browser = await chromium.launch();
try {
  const { context, page, errors } = await open(browser);

  // One deterministic feature; the newest unwatched film with a backdrop.
  check('one editorial feature', (await page.locator('.hero').count()) === 1);
  check('the lead is the newest unwatched film with a backdrop', (await page.locator('.hero h1').textContent()) === 'Newest Unwatched');

  // The mood lens, Shuffle and Double Bill are gone.
  check('no mood lens bar', (await page.locator('.lens-bar').count()) === 0);
  check('no Shuffle', (await page.locator('text=Shuffle').count()) === 0);
  check('no Double Bill', (await page.locator('text=Double Bill').count()) === 0);

  // The honest rails, in order, with no numbered chapter prefixes.
  const headings = (await page.locator('section.rail > header h2').allTextContents()).map((h) => h.trim());
  check(
    'rails in order: Continue watching, Highest rated, Under 100, New releases, Recently added',
    headings.join('|') === 'Continue watching|Highest rated|Under 100 minutes|New releases|Recently added',
    headings.join('|'),
  );
  check('no numbered chapter prefixes', (await page.locator('section.rail header .chapter-idx').count()) === 0);

  // Under 100 minutes: only films of 6000 s or less, each with a live Ends time.
  const under100 = page.locator('section.rail', { hasText: 'Under 100 minutes' });
  check('under 100 minutes: the two short films, and a live Ends time', (await under100.locator('a.card').count()) === 2 && (await under100.locator('a.card').first().textContent()).includes('Ends '));

  check('no page errors', errors.length === 0, errors.join('; '));
  await context.close();
} finally {
  await browser.close();
  server.close();
}

for (const r of results) console.log(r);
const failed = results.filter((r) => r.startsWith('FAIL')).length;
console.log(`\n${results.length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
