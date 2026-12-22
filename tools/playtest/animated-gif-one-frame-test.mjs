#!/usr/bin/env node
// An animated GIF sprite must load as one decoded frame. The real
// package and Pixi runtime are used; only one image asset's bytes (and
// its declared SHA-256 in the package) are replaced with a small
// three-frame GIF. The game must still boot, and the probe must report
// that the loader copied the GIF's default frame instead of handing the
// animating element to the GPU.
import assert from 'node:assert/strict';
import { createHash } from 'node:crypto';
import { mkdirSync, writeFileSync } from 'node:fs';
import { chromium, webkit } from 'playwright';

const arg = (name, fallback) => {
  const i = process.argv.indexOf('--' + name);
  return i >= 0 ? process.argv[i + 1] : fallback;
};
const base = arg('base', 'http://localhost:18099').replace(/\/$/, '');
const browserName = arg('browser', 'chromium');
const output = arg('shots', '/tmp/animated-gif-one-frame');
const id = arg('game', 'penguin-heartlight-rescue');
mkdirSync(output, { recursive: true });

// 64x64, three full frames (red, blue, green), 100 ms apart, looping.
const gif = Buffer.from(
  'R0lGODlhQABAAIEAAP8AAAAA/wD/AAAAACH/C05FVFNDQVBFMi4wAwEAAAAh+QQACgAAACwAAAAAQABAAAACRYSPqcvtD6OctNqLs968+w+G4kiW5omm6sq27gvH8kzX9o3n+s73/g8MCofEovGITCqXzKbzCY1Kp9Sq9YrNarfcrhdQAAAh+QQACgAAACwAAAAAQABAAAACRYyPqcvtD6OctNqLs968+w+G4kiW5omm6sq27gvH8kzX9o3n+s73/g8MCofEovGITCqXzKbzCY1Kp9Sq9YrNarfcrjdQAAAh+QQACgAAACwAAAAAQABAAAACRZSPqcvtD6OctNqLs968+w+G4kiW5omm6sq27gvH8kzX9o3n+s73/g8MCofEovGITCqXzKbzCY1Kp9Sq9YrNarfcrldQAAA7',
  'base64');
const gifSha = createHash('sha256').update(gif).digest('hex');

const packageURL = base + '/v1/games/' + id + '/package';
const packageResponse = await fetch(packageURL);
assert.equal(packageResponse.status, 200, 'real public Game Package must be deliverable');
const pkg = await packageResponse.json();
const imageAsset = pkg.assets.find((a) => a.kind === 'image' && a.url);
assert.ok(imageAsset, 'inventory fixture has no image asset');
const assetURL = new URL(imageAsset.url, base).href;
const patched = { ...pkg, assets: pkg.assets.map((a) => (a.id === imageAsset.id ? { ...a, sha256: gifSha, ...(a.bytes ? { bytes: gif.length } : {}) } : a)) };

const result = { browser: browserName, game: id, asset: imageAsset.id };
const browser = await (browserName === 'webkit' ? webkit : chromium).launch({ headless: true });
const page = await browser.newPage({ viewport: { width: 390, height: 844 }, hasTouch: true });
try {
  await page.route((url) => url.href.split('?')[0] === packageURL, (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', headers: { 'cache-control': 'no-store' }, body: JSON.stringify(patched) }));
  await page.route((url) => url.href.split('?')[0] === assetURL, (route) =>
    route.fulfill({ status: 200, contentType: 'image/gif', headers: { 'cache-control': 'no-store' }, body: gif }));
  await page.goto(base + '/player?game=' + id + '&presentation=play&probe=1', { waitUntil: 'load', timeout: 30000 });
  const probe = await page.waitForFunction(() => {
    const p = window.__dqProbe;
    if (!p) return null;
    if (p.booted || (p.errors && p.errors.length) || /Failed to load/.test(p.status || '')) return p;
    return null;
  }, null, { timeout: 30000, polling: 250 }).then((h) => h.jsonValue());
  result.booted = probe.booted;
  result.flattenedGIFs = probe.flattenedGIFs;
  result.status = probe.status;
  result.errors = probe.errors;
  const screenshot = output + '/' + browserName + '-animated-gif-one-frame.png';
  await page.screenshot({ path: screenshot, fullPage: true });
  result.screenshot = screenshot;
  assert.equal(probe.booted, true, 'a game with an animated GIF sprite must boot: ' + probe.status);
  assert.deepEqual(probe.errors, [], 'no runtime errors');
  assert.ok(probe.flattenedGIFs >= 1, 'the animated GIF must load as one copied frame');
  console.log(JSON.stringify(result));
} finally {
  writeFileSync(output + '/report.json', JSON.stringify(result, null, 2));
  await page.close();
  await browser.close();
}
