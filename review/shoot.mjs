import { chromium, webkit } from 'playwright';
import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { growTarget, runnerStep, sortTarget } from '../tools/playtest/new-plays-policy.mjs';
const engine = process.argv[2];
const CSP = "default-src 'none'; script-src 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'unsafe-inline' https://fonts.googleapis.com; font-src https://fonts.gstatic.com; img-src data: blob:; media-src data: blob:; connect-src 'none'";
const types = { html: 'text/html; charset=utf-8', js: 'text/javascript', mjs: 'text/javascript', json: 'application/json', jpg: 'image/jpeg' };
createServer(async (q, r) => {
  const p = new URL(q.url, 'http://x').pathname;
  if (p === '/') { r.writeHead(200, { 'content-type': types.html }); r.end('<body style="margin:0"><iframe sandbox="allow-scripts" src="/one" style="border:0;width:100vw;height:100vh"></iframe>'); return; }
  if (p === '/one') { r.writeHead(200, { 'content-type': types.html, 'content-security-policy': CSP }); r.end(await readFile(new URL('./one.html', import.meta.url))); return; }
  try { const b = await readFile(new URL('./site' + (p === '/' ? '/index.html' : p), import.meta.url));
    r.writeHead(200, { 'content-type': types[p.split('.').pop()] || types.html, 'content-security-policy': CSP }); r.end(b); } catch { r.writeHead(404); r.end(); }
}).listen(18200);
const browser = await (engine === 'webkit' ? webkit : chromium).launch();
const put = (name, buf) => { const b = buf.toString('base64'); for (let i = 0; i < b.length; i += 4000) console.log(`REVIEW-IMG ${engine}-${name} ${i / 4000} ${b.slice(i, i + 4000)}`); };
for (const [name, policy] of [['sort', sortTarget], ['grow', growTarget], ['run', runnerStep]]) {
  const page = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, deviceScaleFactor: 2 });
  const errs = [];
  page.on('pageerror', (e) => errs.push(String(e))); page.on('console', (m) => { if (/ERROR|Refused|violat/i.test(m.text())) errs.push(m.text()); });
  const shot = async (n) => put(`${name}-${n}`, await page.screenshot({ type: 'jpeg', quality: 80, scale: 'css' }));
  try {
    await page.goto('http://localhost:18200/');
    await page.waitForTimeout(500);
    const outer = page.frames()[1];
    await outer.click('#pick-' + name);
    await page.waitForTimeout(800);
    const f = outer.childFrames()[0];
    await f.waitForSelector('#shell-start.on', { timeout: 30000 });
    const off = await (await outer.$('#game')).boundingBox();
    await page.waitForTimeout(400); await shot('start');
    await f.click('#shell-start-btn');
    const t0 = Date.now(); let down = false, mid = 0;
    while (Date.now() - t0 < 100000) {
      const s = await f.evaluate(() => { const s = window.__dqTest.snapshot(); return { ended: s.ended, won: s.won, score: s.score, health: s.health, t: s.t, objectiveProgress: s.objectiveProgress, player: s.player, world: s.world, entities: s.entities }; });
      if (s.ended) { await page.waitForTimeout(1800); await shot('end'); console.log('REVIEW', engine, name, 'won=' + s.won, 'score', s.score, 'health', s.health, 't', s.t.toFixed(1)); break; }
      const box = await f.evaluate(() => { const r = document.querySelector('#stage canvas').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height }; });
      // Like a person: things are dealt with once they are well on the screen.
      const low = { ...s, entities: s.entities.filter((e) => !(e.kind === 'pickup' || /^item/.test(e.def)) || e.y > (name === 'sort' ? 40 : name === 'grow' ? 260 : 0)) };
      if (s.t > [1.6, 6, 10, 14, 18, 22][mid]) { mid++; await shot('mid' + mid); }
      let next = policy(low);
      if (typeof next === 'number') next = next ? { x: next < 0 ? 40 : 350, y: 700 } : null;
      if (next) {
        const x = off.x + box.x + next.x / 390 * box.w, y = off.y + box.y + next.y / 844 * box.h;
        if (name === 'grow') { await page.mouse.move(x, y); if (!down) { await page.mouse.down(); down = true; } }
        else { await page.mouse.click(x, y); await page.waitForTimeout(name === 'sort' ? 350 : 120); }
      }

      await page.waitForTimeout(30);
    }
  } catch (e) { console.log('REVIEW', engine, name, 'FAILED', String(e).slice(0, 500)); await shot('failed'); }
  console.log('REVIEW', engine, name, 'errors', JSON.stringify(errs.slice(0, 6)));
  await page.close();
}
for (const [n, width, height] of [['phone', 390, 844], ['wide', 1200, 800]]) {
  const page = await browser.newPage({ viewport: { width, height } });
  await page.goto('http://localhost:18200/'); await page.waitForTimeout(3000);
  put('page-' + n, await page.screenshot({ type: 'jpeg', quality: 75 })); await page.close();
}
await browser.close(); process.exit(0);
