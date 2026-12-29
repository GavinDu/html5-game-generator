#!/usr/bin/env node
// Browser test of the phone web app (/app) against a real server, at an
// iPhone-sized viewport in Chromium and WebKit (the engine iPhone Safari
// and iPhone Chrome both use). It walks the whole loop a phone user does:
// swipe feed -> play a game -> sign in with the access code -> make a game
// from a typed idea, which posts it -> play it -> see it under Mine and in
// the feed -> make one just for me, which stays private. The server must run with DQ_AUTH_HMAC_SECRET and
// DQ_WEB_ACCESS_CODE set; typed-idea games call no model.
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { chromium, webkit } from 'playwright';

const arg = (key, fallback) => { const i = process.argv.indexOf('--' + key); return i >= 0 ? process.argv[i + 1] : fallback; };
const base = arg('base', 'http://localhost:18100');
const code = arg('code', 'ci-web-code');
const shots = arg('shots', '/tmp/web-app');
const engineName = arg('browser', 'chromium') === 'webkit' ? 'webkit' : 'chromium';
const engine = engineName === 'webkit' ? webkit : chromium;
mkdirSync(shots, { recursive: true });

const browser = await engine.launch({ headless: true });
const checks = [];
const check = name => checks.push(name);
try {
  const context = await browser.newContext({
    viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true,
  });
  const page = await context.newPage();
  const pageErrors = [];
  page.on('pageerror', err => pageErrors.push(String(err)));

  // 1. The feed: one post per screen, nothing wider than the phone.
  await page.goto(base + '/');
  await page.waitForURL(/\/app$/);
  const firstPost = page.locator('.post').first();
  await firstPost.waitFor({ timeout: 20000 });
  assert.ok((await firstPost.locator('.title').textContent()).trim().length > 0, 'post needs a title');
  const layout = await page.evaluate(() => {
    const post = document.querySelector('.post').getBoundingClientRect();
    const tabs = document.querySelector('nav.tabs').getBoundingClientRect();
    return { scrollWidth: document.documentElement.scrollWidth, width: innerWidth, height: innerHeight,
      postTop: post.top, postBottom: post.bottom, tabsTop: tabs.top, tabsBottom: tabs.bottom };
  });
  assert.ok(layout.scrollWidth <= layout.width, `page is wider than the phone: ${layout.scrollWidth}`);
  assert.equal(Math.round(layout.tabsBottom), layout.height, 'tab bar sits at the bottom');
  assert.ok(Math.abs(layout.postBottom - layout.tabsTop) < 2 && layout.postTop <= 1, 'a post fills the screen above the tab bar');
  await page.screenshot({ path: `${shots}/1-feed-${engineName}.png` });
  check('feed-fills-phone');

  // 2. Play from the feed and come back.
  await firstPost.locator('.play-btn').click();
  await page.waitForURL(/presentation=play&entry=app/);
  await page.locator('#stage canvas').waitFor({ state: 'visible', timeout: 30000 });
  assert.match(await page.locator('#feed-return').getAttribute('href'), /^\/app$/);
  await page.screenshot({ path: `${shots}/2-play-${engineName}.png` });
  await page.locator('#feed-return').click();
  await page.waitForURL(/\/app/);
  await page.locator('.post').first().waitFor();
  check('play-from-feed-and-back');

  // 3. Make without signing in explains what to do.
  await page.locator('nav.tabs a[data-tab="create"]').click();
  const genreChips = page.locator('#genres .chip');
  await genreChips.first().waitFor();
  assert.ok(await genreChips.count() >= 2, 'genre choices load before sign-in');
  assert.ok(await page.locator('#styles .chip').count() >= 1, 'style choices load');
  await page.locator('#idea').fill('A cat catching falling fish while dodging rain clouds');
  await page.locator('#make').click();
  await page.locator('#create-error').filter({ hasText: 'Sign in under Mine' }).waitFor();
  check('create-asks-for-sign-in');

  // 4. Sign in with the access code.
  await page.locator('nav.tabs a[data-tab="mine"]').click();
  await page.locator('#access-code').fill('not-the-code');
  await page.locator('#sign-in').click();
  await page.locator('#sign-in-error').filter({ hasText: 'not right' }).waitFor();
  await page.locator('#access-code').fill(code);
  await page.locator('#sign-in').click();
  await page.locator('#signed-in').waitFor({ state: 'visible' });
  assert.ok(await page.evaluate(() => sessionStorage.getItem('dq.session.bearer')), 'play surface gets the session');
  check('access-code-sign-in');

  // 5. Make a game from the typed idea, in the second genre.
  await page.locator('nav.tabs a[data-tab="create"]').click();
  await genreChips.nth(1).click();
  assert.equal(await genreChips.nth(1).getAttribute('aria-pressed'), 'true');
  await page.locator('#make').click();
  await page.locator('#create-progress').waitFor({ state: 'visible' });
  await page.locator('#create-done').waitFor({ state: 'visible', timeout: 120000 });
  assert.match(await page.locator('#done-title').textContent(), /is ready/);
  const playHref = await page.locator('#done-play').getAttribute('href');
  assert.match(playHref, /^\/player\?game=[^&]+&presentation=play&entry=app$/);
  await page.locator('#publish-msg').filter({ hasText: 'It is in the feed now' }).waitFor();
  assert.equal(await page.locator('#publish').isVisible(), false, 'nothing is left to confirm');
  await page.screenshot({ path: `${shots}/3-made-${engineName}.png` });
  check('one-tap-makes-and-posts');

  // 6. It is public, with its comic.
  const gameId = new URL(playHref, base).searchParams.get('game');
  const feed = await (await context.request.get(base + '/v1/feed')).json();
  const card = (feed.cards || []).find(c => c.game_id === gameId);
  assert.ok(card, 'the new game is in the feed');
  assert.ok(card.comic && card.comic.panels.length >= 3, 'its comic tells a story');
  assert.equal(card.comic.panels[0].text, 'A cat catching falling fish while dodging rain clouds');
  check('in-the-feed-with-a-comic');

  // 7. Play the new game with the session.
  await page.locator('#done-play').click();
  await page.waitForURL(/presentation=play&entry=app/);
  await page.locator('#stage canvas').waitFor({ state: 'visible', timeout: 30000 });
  assert.equal(await page.getByText('not found', { exact: false }).count(), 0, 'own game must load');
  await page.screenshot({ path: `${shots}/4-play-own-${engineName}.png` });
  // Let the player's boot telemetry finish before leaving: WebKit reports
  // a fetch that navigation cancels as a page error, which is the test's
  // timing, not a fault in the app.
  await page.waitForLoadState('networkidle', { timeout: 10000 }).catch(() => {});
  await page.goBack();
  check('play-own-game');

  // 8. Mine lists it as posted: public without a review.
  await page.goto(base + '/app#mine');
  const item = page.locator('.mine-item').first();
  await item.waitFor({ timeout: 15000 });
  assert.match(await item.locator('.state').textContent(), /In the feed/);
  await page.screenshot({ path: `${shots}/5-mine-${engineName}.png` });
  check('mine-lists-posted-game');

  // 9. Just for me stays private until it is posted.
  await page.locator('nav.tabs a[data-tab="create"]').click();
  await page.locator('#done-new').click().catch(() => {});
  await page.locator('#idea').fill('A dog who collects stars');
  assert.match(await page.locator('#make').textContent(), /Make and post it/);
  await page.locator('#only-me').check();
  assert.match(await page.locator('#make').textContent(), /just for me/);
  await page.locator('#make').click();
  await page.locator('#create-done').waitFor({ state: 'visible', timeout: 120000 });
  await page.locator('#publish-msg').filter({ hasText: 'Only you can see it' }).waitFor();
  const privateId = new URL(await page.locator('#done-play').getAttribute('href'), base).searchParams.get('game');
  assert.equal((await context.request.get(`${base}/v1/games/${privateId}`)).status(), 404, 'nobody else can open it');
  await page.screenshot({ path: `${shots}/6-only-me-${engineName}.png` });
  await page.locator('#publish').click();
  await page.locator('#publish-msg').filter({ hasText: 'It is in the feed now' }).waitFor();
  check('only-me-then-post');

  assert.deepEqual(pageErrors, [], 'no script errors');
  console.log(JSON.stringify({ passed: true, browser: engineName, checks }));
} finally {
  await browser.close();
}
