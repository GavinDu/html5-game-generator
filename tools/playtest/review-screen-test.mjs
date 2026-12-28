#!/usr/bin/env node
// Browser test of the review screen (/review) on a practice server, at an
// iPhone-sized viewport: sign in with a made-up password, look at a game that
// went public by itself, play it, take it down and put it back, take down only
// its comic, answer a report, decide on a post that waits, sign out. The server must run with DQ_AUTH_HMAC_SECRET,
// DQ_WEB_ACCESS_CODE and DQ_MODERATION_TOKEN set, on its own fresh state.
// Every game, name and picture here is drawn or made up by this script.
import assert from 'node:assert/strict';
import { mkdirSync } from 'node:fs';
import { chromium, webkit } from 'playwright';

const arg = (key, fallback) => { const i = process.argv.indexOf('--' + key); return i >= 0 ? process.argv[i + 1] : fallback; };
const base = arg('base', 'http://localhost:18103');
const code = arg('code', 'ci-web-code');
const password = arg('password', 'ci-only-review-password');
const shots = arg('shots', '/tmp/review-screen');
const engineName = arg('browser', 'chromium') === 'webkit' ? 'webkit' : 'chromium';
mkdirSync(shots, { recursive: true });

const browser = await (engineName === 'webkit' ? webkit : chromium).launch({ headless: true });
const checks = [];
const check = name => checks.push(name);

async function call(method, path, body, token) {
  const res = await fetch(base + path, { method, headers: { 'Content-Type': 'application/json', ...(token ? { Authorization: 'Bearer ' + token } : {}) },
    body: body && JSON.stringify(body) });
  const data = await res.json().catch(() => null);
  assert.ok(res.ok, `${method} ${path}: ${res.status} ${JSON.stringify(data)}`);
  return data;
}
// Reads each answer to its end: one left unread keeps this process running.
const status = async path => { const res = await fetch(base + path); await res.arrayBuffer(); return res.status; };

async function creator(name) {
  const { access_token: token } = await call('POST', '/v1/auth/web', { access_code: code, device_key: `review-test-${name}`.padEnd(40, 'x').replace(/[^A-Za-z0-9_-]/g, '-') });
  await call('PUT', '/v1/users/me/profile', { display_name: name }, token);
  return token;
}
async function make(token, body) {
  const { game, job } = await call('POST', '/v1/games', { ...body, auto_confirm: true }, token);
  for (let i = 0; i < 240; i++) {
    const { status: s } = await call('GET', '/v1/jobs/' + job.job_id, undefined, token);
    if (s === 'done') return game.game_id;
    assert.notEqual(s, 'failed', 'the game could not be made');
    await new Promise(r => setTimeout(r, 500));
  }
  throw new Error('the game took too long');
}

try {
  const context = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, hasTouch: true, isMobile: true });
  const page = await context.newPage();
  const pageErrors = [];
  page.on('pageerror', err => pageErrors.push(String(err)));
  page.on('console', msg => { if (/Content Security Policy/i.test(msg.text())) pageErrors.push(msg.text()); });
  const shot = name => page.screenshot({ path: `${shots}/${name}-${engineName}.png` });
  const fits = async () => {
    const { scroll, width, small, wide } = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, width: innerWidth,
      wide: [...document.querySelectorAll('main *')].filter(n => !n.closest('.decide') && n.getClientRects().length && n.getBoundingClientRect().right > innerWidth - 15).map(n => n.textContent || n.tagName),
      small: [...document.querySelectorAll('button, a, dialog label')].filter(n => n.getClientRects().length && n.getBoundingClientRect().height < 44).map(n => n.textContent) }));
    assert.ok(scroll <= width, `wider than the phone: ${scroll}`);
    assert.deepEqual(wide, [], 'everything stays inside the right margin');
    assert.deepEqual(small, [], 'every control is at least 44 points tall');
  };

  // Two pictures drawn here stand in for a creator's own.
  const pictures = await page.evaluate(() => [
    ['#ffd9a0', '#7ab87a', '#f4f0e6'], ['#26305c', '#4a5a8c', '#ffe9a8'],
  ].map(([sky, hill, body], night) => {
    const c = document.createElement('canvas'); c.width = 900; c.height = 700;
    const g = c.getContext('2d');
    const round = (x, y, rx, ry, color) => { g.fillStyle = color; g.beginPath(); g.ellipse(x, y, rx, ry, 0, 0, 7); g.fill(); };
    g.fillStyle = sky; g.fillRect(0, 0, 900, 700);
    if (night) for (let i = 0; i < 40; i++) round((i * 223) % 900, (i * 97) % 360, 3, 3, '#fff');
    round(740, 130, 62, 62, night ? '#fff6d0' : '#ffb347');
    round(450, 820, 760, 320, hill);
    round(430, 470, 120, 140, body); round(350, 330, 34, 80, body); round(500, 330, 34, 80, body);
    round(390, 430, 12, 16, '#222'); round(470, 430, 12, 16, '#222'); round(430, 475, 16, 11, '#e58a8a');
    if (night) { round(640, 520, 34, 44, '#ffcf4a'); round(640, 520, 70, 80, 'rgba(255,207,74,.35)'); }
    return c.toDataURL('image/jpeg', 0.9);
  }));

  // 1. Signed out: the page says nothing about what waits, and refuses a wrong password.
  assert.equal(await status('/v1/moderation/queue'), 403);
  await page.goto(base + '/review');
  await page.locator('#password').waitFor();
  await fits();
  await shot('1-sign-in');
  await page.locator('#password').fill('not-the-password');
  await page.locator('#sign-in').click();
  await page.locator('#sign-in-error').filter({ hasText: "isn't right" }).waitFor();
  await page.locator('#password').fill(password);
  await page.locator('#sign-in').click();
  await page.locator('#empty').waitFor();
  await shot('2-nothing-to-do');
  const kept = await page.evaluate(() => document.cookie + JSON.stringify([{ ...localStorage }, { ...sessionStorage }]) + document.documentElement.outerHTML);
  assert.ok(!kept.includes(password) && !kept.includes('dq_review'), 'no script can read the password or the session');
  const cookie = (await context.cookies(base + '/v1/')).find(c => c.name === 'dq_review');
  assert.ok(cookie?.httpOnly && cookie.sameSite === 'Strict' && !cookie.value.includes(password));
  check('sign-in');

  const seen = () => page.waitForFunction(() => { const all = [...document.querySelectorAll('#comic img')]; return all.length && all.every(i => i.complete && i.naturalWidth); });
  const refresh = () => page.getByRole('button', { name: 'Refresh' }).click();

  // 2. A game and its comic are public the moment their creator posts them.
  // One whose words match the screening list waits.
  const ada = await creator('Ada Moon');
  const pip = await make(ada, { intent: 'PRIVATE-IDEA', content: { title: "Pip's Little Light", story: ['Pip wants to see the stars.', 'The hill is dark.', 'A little light helps.'],
    assets: [{ image: { data_url: pictures[0] }, caption: 'Pip', role: 'hero' }, { image: { data_url: pictures[1] }, caption: 'a lantern' }, { text: 'PRIVATE-NOTE' }] } });
  assert.equal(await status(`/v1/games/${pip}/package`), 404, 'a game nobody posted is private');
  const posted = await call('POST', `/v1/games/${pip}/publish`, { idea: 'A small rabbit who carries a light up the hill', caption: 'Made with my drawings', topics: ['rabbits', 'night'],
    comic: { why: 'For my little brother, who is scared of the dark.', panels: [{ picture: 'asset_1', text: 'Pip wants to see the stars.' },
      { picture: 'asset_2', text: 'I am not scared with my light!', speech: true }] } }, ada);
  assert.equal(posted.moderation_status, 'approved');
  assert.equal(await status(`/v1/games/${pip}/package`), 200);
  assert.ok((await call('GET', '/v1/feed')).games.some(g => g.game_id === pip), 'it is in the feed');
  const rae = await creator('Rae Pixel');
  const sneaky = "<img src=x onerror=\"document.title=1\"> Don't tell your parents";
  const fish = await make(rae, { intent: 'A cat catching falling fish while dodging rain clouds' });
  await call('POST', `/v1/games/${fish}/publish`, { idea: 'A cat catching falling fish', caption: sneaky }, rae);
  assert.equal(await status(`/v1/games/${fish}/package`), 404, 'nobody else can play a waiting game');
  await refresh();
  await page.locator('#list').filter({ hasText: '1 waiting' }).waitFor();
  assert.equal(await page.locator('#public strong').first().textContent(), "Pip's Little Light", 'the newest comes first');
  await fits();
  await page.waitForFunction(() => [...document.querySelectorAll('#waiting img.thumb, #public li:first-child img.thumb')].every(i => i.complete));
  await shot('3-waiting-and-public');
  check('public-at-once');

  // 3. Look at the game with its comic, as a reader would, and play it.
  const openPip = () => page.locator('ul button').filter({ hasText: "Pip's Little Light" }).first().click();
  await openPip();
  await seen();
  assert.equal(await page.locator('#comic .panel').count(), 2);
  assert.ok(!/PRIVATE/.test(await page.content()), 'the private idea and notes stay private');
  assert.equal(await page.locator('#approve').count(), 0, 'nothing to approve on a public game');
  await fits();
  await shot('4-public-game');
  await page.screenshot({ path: `${shots}/4-public-game-full-${engineName}.png`, fullPage: true });
  const picture = await page.locator('#comic img').first().getAttribute('src');
  assert.equal(await status(picture), 200);
  await page.locator('#play').click();
  await page.locator('#stage canvas').waitFor({ state: 'visible', timeout: 30000 });
  await page.locator('#feed-return').filter({ hasText: 'Review' }).click();
  await seen();
  check('look-and-play');

  // 4. Taking it down needs a reason and hides everything at once; it can be put back.
  await page.locator('#reject').filter({ hasText: 'Take down' }).click();
  await page.locator('#confirm-reject').click();
  await page.locator('#sheet-error').filter({ hasText: 'Pick a reason' }).waitFor();
  assert.equal(await status(picture), 200, 'opening the sheet decides nothing');
  await page.getByLabel('Private information').check();
  await page.locator('#sheet-error').waitFor({ state: 'hidden' });
  await fits();
  await shot('5-take-down');
  await page.locator('#confirm-reject').click();
  await page.locator('#decided').filter({ hasText: 'Taken down' }).waitFor();
  assert.equal(await status(picture), 404);
  assert.equal(await status(`/v1/games/${pip}/package`), 404);
  await page.reload();
  await page.locator('#hidden').filter({ hasText: "Pip's Little Light" }).waitFor();
  await openPip();
  await seen();
  await page.locator('#approve').filter({ hasText: 'Put it back' }).click();
  await page.locator('#sheet-title').filter({ hasText: 'Make this public?' }).waitFor();
  await page.locator('#confirm-approve').click();
  await page.locator('#decided').filter({ hasText: 'Put back' }).waitFor();
  assert.equal(await status(picture), 200);
  assert.equal(await status(`/v1/games/${pip}/package`), 200);
  check('take-down-and-put-back');

  // 5. Only the comic: the game stays. The creator's next comic waits, and if
  // it changes again while it is being read, the decision does not count.
  await openPip();
  await seen();
  await page.locator('#reject').click();
  await page.getByLabel('Private information').check();
  await page.locator('#reject-comic-only').click();
  await page.locator('#decided').filter({ hasText: 'Comic taken down' }).waitFor();
  assert.equal(await status(picture), 404);
  assert.equal(await status(`/v1/games/${pip}/package`), 200);
  const change = text => call('PUT', `/v1/games/${pip}/comic`, { panels: [{ picture: 'asset_2', text }] }, ada);
  await change('The light is warm.');
  assert.equal(await status(`/v1/games/${pip}/comic/2/asset_2`), 404);
  await refresh();
  await page.locator('#waiting button').filter({ hasText: 'Comic waiting' }).click();
  await seen();
  await change('The light is very warm.');
  await page.locator('#approve').click();
  await page.locator('#confirm-approve').click();
  await page.locator('#toast').filter({ hasText: 'changed this comic' }).waitFor();
  assert.equal(await status(`/v1/games/${pip}/comic/3/asset_2`), 404);
  await page.locator('#waiting button').filter({ hasText: 'Comic waiting' }).click();
  await seen();
  await page.locator('#approve').click();
  await page.locator('#confirm-approve').click();
  await page.locator('#list').filter({ hasText: '1 waiting' }).waitFor();
  assert.equal(await status(`/v1/games/${pip}/comic/3/asset_2`), 200);
  await change('The light is the warmest.');
  assert.equal(await status(`/v1/games/${pip}/comic/4/asset_2`), 200, 'after an approval a change is public at once again');
  check('only-the-comic');

  // 6. The post that waits; the creator's text is shown as text.
  await page.locator('#waiting button').first().click();
  await page.locator('.facts').filter({ hasText: sneaky }).waitFor();
  assert.notEqual(await page.title(), '1');
  await page.locator('.note').filter({ hasText: 'The word check matched' }).waitFor();
  await fits();
  await shot('6-waiting-game');
  await page.locator('#reject').filter({ hasText: 'Reject' }).click();
  await page.getByLabel('Unkind or unsafe for children').check();
  await page.locator('#confirm-reject').click();
  await page.locator('#empty').waitFor();
  assert.equal(await status(`/v1/games/${fish}/package`), 404);
  await shot('7-decided');
  check('reject');

  // 7. A player's report puts the game on top until it is answered.
  await call('POST', `/v1/games/${pip}/report`, { reason: 'I think this is a photo of <b>me</b>' }, rae);
  await page.reload();
  await page.locator('#list').filter({ hasText: '1 to look at' }).waitFor();
  await page.locator('#public button').first().filter({ hasText: 'Reported' }).click();
  await page.locator('.report').filter({ hasText: 'I think this is a photo of <b>me</b>' }).waitFor();
  await fits();
  await shot('8-reported');
  await page.locator('#keep').filter({ hasText: 'Keep it up' }).click();
  await page.locator('#empty').waitFor();
  assert.equal(await status(`/v1/games/${pip}/package`), 200);
  check('report');

  // 8. Signing out shuts it, also for the Back button.
  await page.locator('#sign-out').click();
  await page.locator('#password').waitFor();
  assert.equal(await page.evaluate(() => fetch('/v1/moderation/queue').then(r => r.status)), 403);
  check('sign-out');

  assert.deepEqual(pageErrors, []);
  console.log(JSON.stringify({ browser: engineName, passed: checks }));
} finally {
  await browser.close();
}
