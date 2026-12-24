import { webkit } from 'playwright';
import { createServer } from 'node:http';
import { readFileSync } from 'node:fs';
const html = readFileSync(new URL('./page.html', import.meta.url), 'utf8');
const swap = (to) => (h) => { const a = 'g2.setTransform(resolution, 0, 0, resolution, 0, 0);'; if (!h.includes(a)) throw new Error('no line'); return h.replace(a, to[0]).replace('stage.paint(g2);', 'stage.paint(g2);' + (to[1] || '')); };
const variants = {
  save: swap(['g2.save(); g2.scale(resolution, resolution);', 'g2.restore();']),
  reset: swap(['g2.setTransform(1, 0, 0, 1, 0, 0); g2.scale(resolution, resolution);']),
  back: swap(['g2.setTransform(resolution, 0, 0, resolution, 0, 0);', 'g2.setTransform(1, 0, 0, 1, 0, 0);']),
};
const srv = createServer((q, r) => { const v = new URL(q.url, 'http://x').searchParams.get('v'); r.setHeader('content-type', 'text/html; charset=utf-8'); r.end(variants[v](html)); }).listen(18200);
const b = await webkit.launch();
const put = (name, buf) => { const s = buf.toString('base64'); for (let i = 0; i < s.length; i += 4000) console.log(`REVIEW-IMG zoom-${name} ${i / 4000} ${s.slice(i, i + 4000)}`); };
await Promise.all(Object.keys(variants).flatMap((v) => [2, 3].map(async (d) => {
  const p = await b.newPage({ viewport: { width: 390, height: 844 }, deviceScaleFactor: d });
  await p.goto('http://localhost:18200/?v=' + v); await p.waitForSelector('#shell-start.on', { timeout: 60000 });
  await p.click('#shell-start-btn'); await p.waitForTimeout(2500);
  put(`${v}-${d}`, await p.screenshot({ type: 'jpeg', quality: 60, scale: 'css' }));
  const i = await p.evaluate(() => { const c = document.querySelector('#stage canvas'), r = c.getBoundingClientRect(), s = getComputedStyle(c); return { w: c.width, h: c.height, r: [r.x, r.y, r.width, r.height], fit: s.objectFit, wc: s.willChange, tr: s.transform, url: c.toDataURL('image/jpeg', 0.5) }; });
  put(`${v}-${d}-own`, Buffer.from(i.url.split(',')[1], 'base64')); delete i.url; console.log('REVIEW', v, d, JSON.stringify(i));
})));
await b.close(); process.exit(0);
