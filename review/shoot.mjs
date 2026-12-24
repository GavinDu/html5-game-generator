import { chromium, webkit } from 'playwright';
import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
import { journeyTarget } from '../tools/playtest/journey-policy.mjs';
const [,, which, engine, wayArg] = process.argv; const way = Number(wayArg);
const CSP = "default-src 'none'; script-src 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:";
const html = readFileSync(new URL('./page.html', import.meta.url));
const srv = createServer((q, r) => {
  if (q.url === '/') { r.setHeader('content-type', 'text/html'); r.end('<body style="margin:0"><iframe sandbox="allow-scripts" src="/game" style="border:0;width:100vw;height:100vh"></iframe>'); return; }
  r.setHeader('content-type', 'text/html; charset=utf-8'); r.setHeader('content-security-policy', CSP); r.end(html);
}).listen(18200);
const browser = await (engine === 'webkit' ? webkit : chromium).launch(engine === 'webkit' ? {} : { args: ['--use-gl=swiftshader', '--enable-unsafe-swiftshader'] });
const page = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true, deviceScaleFactor: 2 });
const errs = [];
page.on('pageerror', (e) => errs.push(String(e))); page.on('console', (m) => { if (/ERROR|Refused|violat/i.test(m.text())) errs.push(m.text()); });
await page.goto(which === 'page' ? 'http://localhost:18200/' : `http://localhost:18098/player?game=${process.env.GAME}&presentation=play&probe=1`);
let f = page.mainFrame();
const tag = `${which}-${engine}-${way}`;
const put = (name, buf) => { const b = buf.toString('base64'); for (let i = 0; i < b.length; i += 4000) console.log(`REVIEW-IMG ${tag}-${name} ${i / 4000} ${b.slice(i, i + 4000)}`); };
const shot = async (name) => put(name, await page.screenshot({ type: 'jpeg', quality: 78, scale: 'css' }));
try {
  if (which === 'page') { for (let i = 0; i < 50 && page.frames().length < 2; i++) await page.waitForTimeout(100); f = page.frames()[1]; }
  await f.waitForSelector('#shell-start.on', { timeout: 30000 });
  await page.waitForTimeout(400); await shot('0-start');
  await f.locator('#shell-start-btn').click();
  let down = false, last = '', shots = new Set(), n = 0; const t0 = Date.now();
  while (Date.now() - t0 < 90000) {
    const s = await f.evaluate(() => { const s = window.__dqTest.snapshot(); delete s.audioDiagnosticEvents; return s; });
    if (s.ended) { await page.waitForTimeout(300); await shot('8-end'); await page.waitForTimeout(1500); await shot('9-card'); console.log('REVIEW', tag, 'ended won=' + s.won, 'score', s.score, 'health', s.health, 't', s.t.toFixed(1), 'wall', ((Date.now() - t0) / 1000).toFixed(1)); break; }
    const next = journeyTarget(s, way);
    if (next) { const k = 390 / 390; const box = await f.evaluate(() => { const r = document.querySelector('#stage canvas').getBoundingClientRect(); return { x: r.left, y: r.top, w: r.width, h: r.height }; });
      const x = box.x + next.x / 390 * box.w, y = box.y + next.y / 844 * box.h; await page.mouse.move(x, y); if (!down) { await page.mouse.down(); down = true; } }
    const key = s.place.step + s.place.id;
    if (!s.place.travelling && key !== last) { last = key; await page.waitForTimeout(700); await shot(`${s.place.step}a`); }
    const found = s.entities.filter((e) => e.def.startsWith(s.place.id + '-way') && e.y > 0).length;
    if (found && !shots.has(key)) { shots.add(key); await shot(`${s.place.step}b`); }
    if (process.env.FILM && n++ % 2 === 0) put('film' + String(n).padStart(4, '0'), await page.screenshot({ type: 'jpeg', quality: 45, scale: 'css' }));
    await page.waitForTimeout(40);
  }
} catch (e) { console.log('REVIEW', tag, 'FAILED', String(e).slice(0, 600)); await shot('failed'); }
console.log('REVIEW', tag, 'errors', JSON.stringify(errs.slice(0, 6)));
await browser.close(); srv.close(); process.exit(0);
