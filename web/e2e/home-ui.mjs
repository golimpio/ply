// The Programme's adaptive resume queue, time filters and remaining library rails.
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
  film(5, 'Unknown runtime', { addedAt: 95, durationSec: 0, year: 0 }),
  film(6, 'Watched already', { addedAt: 99, durationSec: 6000, year: 2012, watched: true }),
];
const QUEUE = Array.from({ length: 10 }, (_, index) =>
  film(20 + index, `In progress ${index + 1}`, {
    titleId: 100 + index,
    addedAt: 200 + index,
    progress: { positionSec: index === 0 ? 1000 : 1600, watched: false },
  }),
);
const unstartedCopy = film(40, 'Alternate copy', { titleId: QUEUE[0].titleId, addedAt: 500 });
const EPISODES = [
  film(41, 'First episode', { kind: 'episode', show: 'Example series', season: 1, episode: 1, durationSec: 6000, progress: { positionSec: 650, watched: false } }),
  film(42, 'Second episode', { kind: 'episode', show: 'Example series', season: 1, episode: 2, durationSec: 7300 }),
];

const section = (page, name) => page.getByRole('region', { name, exact: true });

async function open(browser, { width = 1280, queue = [], episodes = [] } = {}) {
  const items = [...ITEMS, ...queue.filter((i) => i.kind === 'movie'), ...episodes];
  if (queue.some((i) => i.titleId === unstartedCopy.titleId)) items.push(unstartedCopy);
  const context = await browser.newContext({ viewport: { width, height: 900 }, serviceWorkers: 'block' });
  const page = await context.newPage();
  const errors = [];
  page.on('pageerror', (e) => errors.push(e.message));
  const json = (route, body, status = 200) => route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });
  await page.route('**/api/**', async (route) => {
    const p = new URL(route.request().url()).pathname;
    if (p.startsWith('/api/images/')) return route.fulfill({ status: 404, body: '' });
    if (p === '/api/info') return json(route, { id: 'x', name: 'e2e', version: 'dev', authRequired: false });
    if (p === '/api/scan') return json(route, { running: false, itemCount: items.length, watching: [] });
    if (p === '/api/items') return routeItems(route, items);
    if (p === '/api/continue') return json(route, queue);
    if (p === '/api/upcoming' || p === '/api/genres') return json(route, []);
    if (p === '/api/shows') return json(route, episodes.length ? [{ show: 'Example series', seasons: [1], episodeCount: 2 }] : []);
    if (p === '/api/settings') return json(route, { metadataEnabled: false, metadataForcedOff: true });
    const m = /^\/api\/items\/(\d+)$/.exec(p);
    if (m) return json(route, { ...items.find((i) => i.id === Number(m[1])), meta: {}, streams: [] });
    return json(route, { error: `unmocked ${p}` }, 404);
  });
  await page.goto(`${base}/#/`);
  await page.getByRole('heading', { name: 'Recently added', exact: true }).waitFor();
  return { context, page, errors };
}

const browser = await chromium.launch();
try {
  {
    const { context, page, errors } = await open(browser);
    const programme = section(page, 'What fits tonight?');
    const picks = section(page, 'Fresh picks');
    check('the loaded library is ready (positive control)', (await page.getByRole('heading', { name: 'Recently added' }).count()) === 1);
    check('the Programme replaces the full-width feature', (await programme.count()) === 1 && (await page.locator('.hero').count()) === 0);
    if (await programme.count()) {
      const picksBox = await picks.boundingBox();
      const columnsBox = await programme.locator('.programme-columns').boundingBox();
      check('an empty queue gives Fresh picks all the available width',
        (await section(page, 'Continue watching').count()) === 0 && Math.abs(picksBox.width - columnsBox.width) < 2);
      check('Any length is selected on entry', (await page.getByRole('button', { name: 'Any length' }).getAttribute('aria-pressed')) === 'true');
      check('Any length includes a film without a known duration', (await picks.getByText('Unknown runtime', { exact: true }).count()) === 1);
      check('Fresh picks includes an available rating', (await picks.locator('.score-chip').count()) >= 1);
      check('watched films are in Recently added (positive control) but not in Fresh picks',
        (await page.locator('ul[aria-label="Recently added"]').getByText('Watched already', { exact: true }).count()) === 1 &&
        (await picks.getByText('Watched already', { exact: true }).count()) === 0);

      const headings = (await page.locator('section.rail > header h2').allTextContents()).map((h) => h.trim());
      check('the library rails keep their order',
        headings.join('|') === 'Highest rated|Under 100 minutes|New releases|Recently added', headings.join('|'));
      const under100 = page.locator('section.rail', { hasText: 'Under 100 minutes' });
      check('Under 100 minutes still uses the live end time',
        (await under100.locator('a.card').count()) === 3 && (await under100.locator('a.card').first().textContent()).includes('Ends '));
    }
    check('empty queue: no page errors', errors.length === 0, errors.join('; '));
    await context.close();
  }

  for (const width of [1280, 390]) {
    const { context, page, errors } = await open(browser, { width, queue: QUEUE.slice(0, 1) });
    const resume = section(page, 'Continue watching');
    const picks = section(page, 'Fresh picks');
    check(`one title at ${width}px: both sections are visible`, (await resume.count()) === 1 && (await picks.count()) === 1);
    if (await resume.count() && await picks.count()) {
      const resumeBox = await resume.boundingBox();
      const picksBox = await picks.boundingBox();
      check(`one title at ${width}px: ${width > 800 ? 'side by side' : 'Fresh picks below'}`,
        width > 800 ? picksBox.x >= resumeBox.x + resumeBox.width : picksBox.y >= resumeBox.y + resumeBox.height);
      check(`one title at ${width}px: ${width >= 800 ? 'a bounded landscape card' : 'a compact row'}`,
        (await resume.locator('a.card.compact').count()) === (width >= 800 ? 0 : 1));
      check(`one title at ${width}px: detail and resume are separate links`,
        (await resume.locator('a.card').getAttribute('href')) === '#/item/20' &&
        (await resume.getByRole('link', { name: 'Resume In progress 1', exact: true }).getAttribute('href')) === '#/play/20?t=1000');
      check(`one title at ${width}px: the started film and its other version stay out of Fresh picks`,
        (await page.locator('ul[aria-label="Recently added"] a[href="#/item/40"]').count()) === 1 &&
        (await picks.locator('a[href="#/item/20"], a[href="#/item/40"]').count()) === 0);
      check(`one title at ${width}px: no overflow control or horizontal scrolling`,
        (await resume.getByRole('button', { name: 'Show all', exact: false }).count()) === 0 &&
        (await page.evaluate(() => document.documentElement.scrollWidth === innerWidth)));
    }
    check(`one title at ${width}px: no page errors`, errors.length === 0, errors.join('; '));
    await context.close();
  }

  {
    const { context, page, errors } = await open(browser, { width: 800, queue: QUEUE });
    const resume = section(page, 'Continue watching');
    const picks = section(page, 'Fresh picks');
    const showAll = resume.getByRole('button', { name: 'Show all 10' });
    check('ten titles: a four-row preview and a disclosure', (await resume.locator('a.card').count()) === 4 && (await showAll.count()) === 1);
    if (await showAll.count()) {
      const note = resume.locator('.sub span').first();
      check('tablet: the remaining time fits next to artwork and Play',
        await note.evaluate((el) => el.getBoundingClientRect().width <= el.parentElement.clientWidth));
      await showAll.focus();
      await page.keyboard.press('Enter');
      for (let i = 0; i < QUEUE.length * 2; i++) await page.keyboard.press('Tab');
      check('ten titles: the last resume action is keyboard-reachable after expanding',
        (await resume.locator('a.card').count()) === 10 &&
        (await resume.getByRole('link', { name: 'Resume In progress 10' }).evaluate((el) => el === document.activeElement)));
      await resume.getByRole('button', { name: 'Show fewer' }).click();
      check('ten titles: collapse returns to four rows', (await resume.locator('a.card').count()) === 4);
      check('long and unknown runtimes are visible before filtering (positive control)',
        (await picks.getByText('Newest Unwatched', { exact: true }).count()) === 1 &&
        (await picks.getByText('Unknown runtime', { exact: true }).count()) === 1);
      await page.getByRole('button', { name: '90 min', exact: true }).click();
      check('90 minutes: a full movie that just fits is included, unknown and longer movies are excluded',
        (await picks.getByText('Short One', { exact: true }).count()) === 1 &&
        (await picks.getByText('Newest Unwatched', { exact: true }).count()) === 0 &&
        (await picks.getByText('Unknown runtime', { exact: true }).count()) === 0);
      const firstResume = await resume.locator('a.card').first().getAttribute('href');
      check('90 minutes: the queue is prioritised by remaining time', firstResume === '#/item/21', firstResume);
      await showAll.click();
      check('90 minutes: the longer started film is still available',
        (await resume.getByRole('list', { name: 'Other titles in progress' }).locator('a[href="#/item/20"]').count()) === 1);
      await page.getByRole('button', { name: '2 hours', exact: true }).click();
      check('2 hours: the longer fresh film returns', (await picks.getByText('Newest Unwatched', { exact: true }).count()) === 1);
    }
    check('ten titles: no page errors', errors.length === 0, errors.join('; '));
    await context.close();
  }

  {
    const { context, page } = await open(browser, { width: 320, queue: [EPISODES[0], QUEUE[0]], episodes: EPISODES });
    const resume = section(page, 'Continue watching');
    const episodePlay = resume.getByRole('link', { name: 'Resume Example series S01E01', exact: true });
    const episodeDetail = resume.locator('a.card[href="#/item/41"]');
    const present = (await episodePlay.count()) === 1;
    check('a paused episode keeps its own detail and resume point even when the next is available',
      present && (await episodeDetail.count()) === 1 && (await episodePlay.getAttribute('href')) === '#/play/41?t=650');
    if (present) {
      check('the episode number stays visible at 320px', await episodeDetail.getByText('S01E01', { exact: true }).evaluate((el) =>
        el.getBoundingClientRect().right <= el.parentElement.getBoundingClientRect().right + 1));
      await page.getByRole('button', { name: '90 min', exact: true }).click();
      check('the time filter uses the paused episode’s remaining runtime',
        (await resume.getByRole('list', { name: 'Continue watching', exact: true }).locator('a[href="#/play/41?t=650"]').count()) === 1);
    }
    await context.close();
  }
} finally {
  await browser.close();
  server.close();
}

for (const r of results) console.log(r);
const failed = results.filter((r) => r.startsWith('FAIL')).length;
console.log(`\n${results.length - failed} passed, ${failed} failed`);
process.exit(failed ? 1 : 0);
