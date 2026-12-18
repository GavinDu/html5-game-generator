#!/usr/bin/env node
// iPhone Simulator playtest: plays every game in Mobile Safari on a booted
// iOS Simulator (macOS only), the same WebKit the Hephaestus app embeds,
// and scores each game against its own quality-rules.json.
//
// Two drivers make the same moves (ios-sim-strategy.mjs):
//   webdriver  Safari's own WebDriver (safaridriver) with real touch
//              actions. Preferred: taps go through the simulator's touch
//              pipeline.
//   injected   fallback when safaridriver cannot drive the simulator. A
//              local proxy adds a small command channel to the player
//              page; taps are synthetic PointerEvents on the canvas.
// The report records which driver ran, so evidence is never overstated.
//
// Every game gets simctl screenshots (whole device, Safari included) and
// a screen recording, plus page screenshots when WebDriver is available.
//
//   node ios-sim-probe.mjs --base http://localhost:18098 --udid <UDID>
//        --inventory /tmp/regen --out /tmp/ios-sim [--driver auto|webdriver|injected]
//        [--games a,b] [--play-seconds 75] [--device "iPhone 16"]
// Exit code 0 when every game passes its hard gates, 1 otherwise, 2 on a
// harness failure (no simulator, no server).

import { spawn, execFileSync } from 'node:child_process';
import { createServer, request as httpRequest } from 'node:http';
import { mkdirSync, readFileSync, readdirSync, existsSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { scoreGame } from '../../packages/game-quality-score/index.mjs';
import { outcomeContract } from '../playability-kit/outcome-contract.mjs';
import { observedVictory } from './outcome-coverage.mjs';
import { SPEED_MARKS, judgeSpeed, nextMove, playStyle, scoreOf, summarizeChecks } from './ios-sim-strategy.mjs';

function arg(name, dflt) {
  const i = process.argv.indexOf('--' + name);
  return i >= 0 && process.argv[i + 1] ? process.argv[i + 1] : dflt;
}
const base = arg('base', 'http://localhost:18098').replace(/\/$/, '');
const udid = arg('udid', '');
const inventory = arg('inventory', '');
const outDir = arg('out', '/tmp/ios-sim');
const driverName = arg('driver', 'auto');
const playSeconds = Number(arg('play-seconds', '75'));
const deviceLabel = arg('device', 'iPhone Simulator');
const wdPort = Number(arg('webdriver-port', '4444'));
const proxyPort = Number(arg('proxy-port', '18099'));
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const log = (...a) => console.error('[ios-sim]', ...a);

if (!udid) {
  console.error('ios-sim-probe: --udid is required');
  process.exit(2);
}
mkdirSync(outDir, { recursive: true });

// ---------------------------------------------------------------- simctl
// A simulator under load can hang `simctl io screenshot`; each hang blocks
// play for its whole timeout. After two hangs, device shots stop and the
// WebDriver page shots carry the evidence.
let simShotHangs = 0;
function simScreenshot(path) {
  if (simShotHangs >= 2) return null;
  try {
    execFileSync('xcrun', ['simctl', 'io', udid, 'screenshot', '--type=png', path], { stdio: 'ignore', timeout: 8000 });
    return path;
  } catch (e) {
    if (/ETIMEDOUT/.test(e.message) && ++simShotHangs >= 2) log('simctl screenshot hung twice; device shots off for this run');
    log('simctl screenshot failed', e.message);
    return null;
  }
}
function startRecording(path) {
  try {
    const p = spawn('xcrun', ['simctl', 'io', udid, 'recordVideo', '--codec=h264', '--force', path], { stdio: 'ignore' });
    return { path, stop: async () => { p.kill('SIGINT'); await new Promise((r) => { p.on('exit', r); setTimeout(r, 8000); }); } };
  } catch (e) {
    log('recordVideo failed', e.message);
    return { path: null, stop: async () => {} };
  }
}

// ---------------------------------------------------------------- page reads
// Run inside the page. Self-contained: serialized with toString().
function readState() {
  const probe = window.__dqProbe || null;
  let snap = null;
  try { snap = window.__dqTest?.snapshot?.() || null; } catch { snap = null; }
  const canvas = document.querySelector('#stage canvas');
  const r = canvas ? canvas.getBoundingClientRect() : null;
  const rectOf = (sel) => {
    const el = document.querySelector(sel);
    if (!el) return null;
    const b = el.getBoundingClientRect();
    return { x: b.left + b.width / 2, y: b.top + b.height / 2, w: b.width, h: b.height };
  };
  const endEl = document.getElementById('end');
  return {
    probe: probe && {
      booted: probe.booted, frames: probe.frames, errors: (probe.errors || []).map((e) => String(e.message || e)).slice(0, 5),
      census: probe.census || '', inputs: probe.inputs, shell: probe.shell, jankRate: probe.jankRate, p95FrameMs: probe.p95FrameMs,
      firstInputMs: probe.firstInputMs, firstRewardMs: probe.firstRewardMs, deadInputRate: probe.deadInputRate,
      warnCount: probe.warnCount, fps: probe.fps, score: probe.score, quality: probe.quality,
    },
    snap: snap && {
      player: snap.player, world: snap.world, won: snap.won, ended: snap.ended, failed: snap.failed,
      score: snap.score, health: snap.health, objectiveProgress: snap.objectiveProgress, started: snap.started,
      entities: (snap.entities || []).map((e) => ({ id: e.id, kind: e.kind, x: e.x, y: e.y, w: e.w, h: e.h, visible: e.visible })),
    },
    rect: r && { left: r.left, top: r.top, width: r.width, height: r.height },
    viewport: { w: window.innerWidth, h: window.innerHeight, dpr: window.devicePixelRatio },
    hud: document.getElementById('score')?.textContent || '',
    status: document.getElementById('status')?.textContent || '',
    liveErrors: (window.__dqErrors || []).length,
    startCard: { shown: !!document.querySelector('#shell-start.on'), btn: rectOf('#shell-start-btn'), title: document.getElementById('shell-start-title')?.textContent || '' },
    result: { shown: !!document.querySelector('#shell-result.on'), title: document.getElementById('shell-result-title')?.textContent || '', again: rectOf('#shell-again-btn') },
    endVisible: !!endEl && getComputedStyle(endEl).display !== 'none',
    endTitle: document.getElementById('end-title')?.textContent || '',
    mark: window.__iosRestartMark || '',
  };
}
// readPlay is the lean read taken after every move: only what steering and
// end detection need, so the loop can react several times a second.
function readPlay() {
  let snap = null;
  try { snap = window.__dqTest?.snapshot?.() || null; } catch { snap = null; }
  const canvas = document.querySelector('#stage canvas');
  const r = canvas ? canvas.getBoundingClientRect() : null;
  const endEl = document.getElementById('end');
  return {
    snap: snap && {
      player: snap.player, world: snap.world, won: snap.won, ended: snap.ended, failed: snap.failed,
      score: snap.score, health: snap.health, objectiveProgress: snap.objectiveProgress, started: snap.started,
      entities: (snap.entities || []).filter((e) => e.visible !== false).map((e) => ({ id: e.id, kind: e.kind, x: e.x, y: e.y, w: e.w, h: e.h })),
    },
    rect: r && { left: r.left, top: r.top, width: r.width, height: r.height },
    hud: document.getElementById('score')?.textContent || '',
    resultShown: !!document.querySelector('#shell-result.on'),
    endVisible: !!endEl && endEl.style.display !== 'none' && getComputedStyle(endEl).display !== 'none',
  };
}
// A quiet frame meter: the page's own frame times while no WebDriver call
// runs, so the test player's fast polling does not count against the game.
function startQuietMeter() {
  const q = { d: [], last: 0, stop: false };
  window.__iosQuiet = q;
  const f = (t) => { if (q.last) q.d.push(t - q.last); q.last = t; if (!q.stop && q.d.length < 3000) requestAnimationFrame(f); };
  requestAnimationFrame(f);
  return true;
}
function readQuietMeter() {
  const q = window.__iosQuiet;
  if (!q) return null;
  q.stop = true;
  const d = q.d.slice(1);
  if (d.length < 30) return { frames: d.length };
  const s = [...d].sort((a, b) => a - b);
  const total = d.reduce((a, b) => a + b, 0);
  return { frames: d.length, fps: Math.round((1000 * d.length) / total), p95FrameMs: Math.round(s[Math.floor(s.length * 0.95)]),
    jankRate: Math.round((1000 * d.filter((x) => x > 33).length) / d.length) / 1000 };
}
function setMark() { window.__iosRestartMark = 'alive'; return true; }
function clickSelector(sel) { const el = document.querySelector(sel); if (!el) return false; el.click(); return true; }
// Synthetic touch for the injected driver: pointer events on whatever is
// under the point, held for holdMs.
function syntheticTap(x, y, holdMs) {
  const target = document.elementFromPoint(x, y) || document.querySelector('#stage canvas');
  if (!target) return false;
  const base = { pointerId: 7, pointerType: 'touch', isPrimary: true, button: 0, clientX: x, clientY: y, bubbles: true, cancelable: true };
  target.dispatchEvent(new PointerEvent('pointerdown', { ...base, buttons: 1 }));
  return new Promise((resolve) => setTimeout(() => {
    target.dispatchEvent(new PointerEvent('pointerup', { ...base, buttons: 0 }));
    resolve(true);
  }, holdMs));
}

// ---------------------------------------------------------------- WebDriver driver
async function wd(method, path, body) {
  const res = await fetch(`http://127.0.0.1:${wdPort}${path}`, {
    method, headers: { 'content-type': 'application/json' }, body: body === undefined ? undefined : JSON.stringify(body),
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(`webdriver ${method} ${path}: HTTP ${res.status} ${JSON.stringify(json.value || json).slice(0, 400)}`);
  return json.value;
}
async function webDriver() {
  const caps = {
    capabilities: {
      alwaysMatch: { browserName: 'safari', platformName: 'iOS', 'safari:useSimulator': true, 'safari:deviceUDID': udid },
    },
  };
  const created = await wd('POST', '/session', caps);
  const sid = created.sessionId;
  log('webdriver session', sid, JSON.stringify(created.capabilities || {}).slice(0, 300));
  const s = `/session/${sid}`;
  return {
    name: 'webdriver',
    input: 'Safari WebDriver touch actions (pointerType touch) on the iOS Simulator',
    navigate: (url) => wd('POST', `${s}/url`, { url }),
    exec: (fn, ...args) => wd('POST', `${s}/execute/sync`, { script: `return (${fn.toString()}).apply(null, arguments);`, args }),
    async tap(x, y, holdMs = 120, release = true) {
      await wd('POST', `${s}/actions`, {
        actions: [{
          type: 'pointer', id: 'finger1', parameters: { pointerType: 'touch' },
          actions: [
            { type: 'pointerMove', duration: 0, origin: 'viewport', x: Math.round(x), y: Math.round(y) },
            { type: 'pointerDown', button: 0 },
            { type: 'pause', duration: holdMs },
            { type: 'pointerUp', button: 0 },
          ],
        }],
      });
      if (release) await wd('DELETE', `${s}/actions`).catch(() => {});
    },
    // drag slides one finger from (x0, y0) to (x, y) over moveMs, the way a
    // player steers a drag_x hero.
    async drag(x0, y0, x, y, moveMs = 140, release = true) {
      await wd('POST', `${s}/actions`, {
        actions: [{
          type: 'pointer', id: 'finger1', parameters: { pointerType: 'touch' },
          actions: [
            { type: 'pointerMove', duration: 0, origin: 'viewport', x: Math.round(x0), y: Math.round(y0) },
            { type: 'pointerDown', button: 0 },
            { type: 'pointerMove', duration: moveMs, origin: 'viewport', x: Math.round(x), y: Math.round(y) },
            { type: 'pause', duration: 16 },
            { type: 'pointerUp', button: 0 },
          ],
        }],
      });
      if (release) await wd('DELETE', `${s}/actions`).catch(() => {});
    },
    async tapButton(sel, rect) { if (rect) await this.tap(rect.x, rect.y, 80); else await this.exec(clickSelector, sel); },
    // WebDriver element click: Safari's own activation of the element, used
    // only when touch on a shell button did not register.
    async click(sel) {
      const el = await wd('POST', `${s}/element`, { using: 'css selector', value: sel });
      const id = el && (el['element-6066-11e4-a52e-4f735466cecf'] || el.ELEMENT);
      if (!id) throw new Error('element not found: ' + sel);
      await wd('POST', `${s}/element/${id}/click`, {});
    },
    async pageShot(path) {
      try {
        const b64 = await wd('GET', `${s}/screenshot`);
        writeFileSync(path, Buffer.from(b64, 'base64'));
        return path;
      } catch (e) { log('page screenshot failed', e.message); return null; }
    },
    close: () => wd('DELETE', s).catch(() => {}),
  };
}

// ---------------------------------------------------------------- injected driver
const BOT_JS = `(() => {
  const sid = Math.random().toString(36).slice(2);
  window.__iosBotSid = sid;
  async function loop() {
    for (;;) {
      try {
        const r = await fetch('/__ctl/next?sid=' + sid, { cache: 'no-store' });
        if (r.status !== 200) continue;
        const cmd = await r.json();
        let result = null, error = null;
        try { result = await (new Function('return (' + cmd.fn + ')'))().apply(null, cmd.args || []); }
        catch (e) { error = String((e && e.message) || e); }
        await fetch('/__ctl/result', { method: 'POST', body: JSON.stringify({ id: cmd.id, sid, result, error }) });
      } catch (e) { await new Promise((r) => setTimeout(r, 300)); }
    }
  }
  loop();
})();`;

async function injectedDriver() {
  const target = new URL(base);
  let current = null; // sid of the newest page
  let waiting = new Map(); // sid -> res waiting for a command
  const queue = []; // {id, fn, args}
  const pending = new Map(); // id -> {resolve, reject}
  let nextId = 1;
  const pump = () => {
    if (!current || !queue.length) return;
    const res = waiting.get(current);
    if (!res) return;
    waiting.delete(current);
    const cmd = queue.shift();
    res.writeHead(200, { 'content-type': 'application/json', 'cache-control': 'no-store' });
    res.end(JSON.stringify(cmd));
  };
  const server = createServer((req, res) => {
    const url = new URL(req.url, 'http://x');
    if (url.pathname === '/__iosbot.js') {
      res.writeHead(200, { 'content-type': 'text/javascript', 'cache-control': 'no-store' });
      return res.end(BOT_JS);
    }
    if (url.pathname === '/__ctl/next') {
      const sid = url.searchParams.get('sid');
      current = sid; // the page that polled last is the live one
      waiting.set(sid, res);
      setTimeout(() => { if (waiting.get(sid) === res) { waiting.delete(sid); res.writeHead(204); res.end(); } }, 10000);
      return pump();
    }
    if (url.pathname === '/__ctl/result') {
      let body = '';
      req.on('data', (c) => { body += c; });
      req.on('end', () => {
        res.writeHead(204); res.end();
        try {
          const m = JSON.parse(body);
          const p = pending.get(m.id);
          if (p) { pending.delete(m.id); m.error ? p.reject(new Error(m.error)) : p.resolve(m.result); }
        } catch { /* ignore */ }
      });
      return;
    }
    // Everything else goes to the game server; the player page gets the bot.
    const up = httpRequest({ host: target.hostname, port: target.port, path: req.url, method: req.method, headers: { ...req.headers, host: target.host, 'accept-encoding': 'identity' } }, (ur) => {
      const isPlayer = url.pathname === '/player' && /text\/html/.test(ur.headers['content-type'] || '');
      if (!isPlayer) { res.writeHead(ur.statusCode, ur.headers); return ur.pipe(res); }
      let html = '';
      ur.setEncoding('utf8');
      ur.on('data', (c) => { html += c; });
      ur.on('end', () => {
        html = html.replace('</head>', '<script src="/__iosbot.js"></script></head>');
        const headers = { ...ur.headers };
        delete headers['content-length'];
        res.writeHead(ur.statusCode, headers);
        res.end(html);
      });
    });
    up.on('error', (e) => { res.writeHead(502); res.end(String(e)); });
    req.pipe(up);
  });
  await new Promise((r) => server.listen(proxyPort, '127.0.0.1', r));
  const exec = (fn, ...args) => new Promise((resolve, reject) => {
    const id = nextId++;
    const timer = setTimeout(() => { pending.delete(id); reject(new Error('page command timed out')); }, 15000);
    pending.set(id, { resolve: (v) => { clearTimeout(timer); resolve(v); }, reject: (e) => { clearTimeout(timer); reject(e); } });
    queue.push({ id, fn: fn.toString(), args });
    pump();
  });
  const proxied = (url) => url.replace(base, `http://localhost:${proxyPort}`);
  let opened = false;
  return {
    name: 'injected',
    input: 'synthetic touch PointerEvents dispatched in Mobile Safari on the iOS Simulator (Safari WebDriver unavailable)',
    async navigate(url) {
      const before = current;
      queue.length = 0;
      if (!opened) {
        execFileSync('xcrun', ['simctl', 'openurl', udid, proxied(url)], { timeout: 30000 });
        opened = true;
      } else {
        await exec(function go(u) { setTimeout(() => { location.href = u; }, 50); return true; }, proxied(url)).catch(() => {});
      }
      const deadline = Date.now() + 45000;
      while (Date.now() < deadline && (current === before || !current)) await sleep(250);
      if (current === before) throw new Error('player page never connected through the proxy');
    },
    exec,
    tap: (x, y, holdMs = 120) => exec(syntheticTap, x, y, holdMs),
    async tapButton(sel) { await exec(clickSelector, sel); },
    pageShot: async () => null,
    close: async () => { server.close(); },
  };
}

// ---------------------------------------------------------------- one game
function inventoryGames(dir) {
  const out = [];
  for (const name of readdirSync(dir).sort()) {
    const m = join(dir, name, 'manifest.json');
    if (!existsSync(m)) continue;
    const manifest = JSON.parse(readFileSync(m, 'utf8'));
    const rulesPath = join(dir, name, 'quality-rules.json');
    out.push({
      folder: name, gameId: manifest.game_id, title: manifest.title,
      rules: existsSync(rulesPath) ? JSON.parse(readFileSync(rulesPath, 'utf8')) : {},
      ir: JSON.parse(readFileSync(join(dir, name, 'game-ir.json'), 'utf8')),
    });
  }
  return out;
}

// pressShellButton presses a shell button by touch, retrying with a fresh
// rect, then by WebDriver element click, then by DOM click. It returns how
// the press registered (for the report) or null if nothing worked.
async function pressShellButton(drv, sel, rectOf, done, waitMs = 5000) {
  const waitDone = async () => {
    const d = Date.now() + waitMs;
    while (Date.now() < d) {
      const st = await drv.exec(readState).catch(() => null);
      if (st && done(st)) return st;
      await sleep(300);
    }
    return null;
  };
  for (let attempt = 1; attempt <= 3; attempt++) {
    const st = await drv.exec(readState).catch(() => null);
    if (st && done(st)) return { via: attempt === 1 ? 'touch' : `touch (attempt ${attempt - 1})`, state: st };
    const rect = st && rectOf(st);
    await drv.tapButton(sel, rect).catch((e) => log('button tap failed', e.message));
    const ok = await waitDone();
    if (ok) return { via: attempt === 1 ? 'touch' : `touch (attempt ${attempt})`, state: ok };
    log(`${sel}: touch attempt ${attempt} did not register`);
  }
  if (drv.click) {
    await drv.click(sel).catch((e) => log('webdriver click failed', e.message));
    const ok = await waitDone();
    if (ok) return { via: 'webdriver element click', state: ok };
  }
  await drv.exec(clickSelector, sel).catch(() => {});
  const ok = await waitDone();
  return ok ? { via: 'dom click', state: ok } : null;
}

async function playGame(drv, game) {
  const dir = join(outDir, game.folder);
  mkdirSync(dir, { recursive: true });
  const shots = [];
  const shot = async (label) => {
    const dev = simScreenshot(join(dir, `${label}.device.png`));
    if (dev) shots.push({ label, kind: 'device', path: dev });
    const pg = await drv.pageShot(join(dir, `${label}.page.png`));
    if (pg) shots.push({ label, kind: 'page', path: pg });
  };
  const rec = startRecording(join(dir, 'play.mp4'));
  const obs = { device: deviceLabel, errors: [], stateChanged: false, endSeen: false, winSeen: false };
  const timeline = [];
  const inputs = [];
  const url = `${base}/player?game=${encodeURIComponent(game.gameId)}&presentation=play&probe=1`;
  const navStart = Date.now();
  let state = null;
  try {
    await drv.navigate(url);
    const deadline = Date.now() + 30000;
    while (Date.now() < deadline) {
      state = await drv.exec(readState).catch(() => null);
      if (state?.probe?.booted || state?.probe?.errors?.length) break;
      await sleep(400);
    }
  } catch (e) {
    obs.bootFailure = e.message;
  }
  obs.coldStartMs = Date.now() - navStart;
  obs.booted = !!state?.probe?.booted;
  obs.bootFrames = state?.probe?.frames ?? 0;
  obs.isShell = !!state?.probe?.shell;
  obs.startMode = state?.probe?.shell?.startMode || 'auto';
  obs.startCardShown = !!state?.startCard?.shown;
  const style = playStyle(state?.probe?.shell);
  // A drag_x game is steered by sliding a finger, as a player would.
  const dragSteer = /^drag/.test(state?.probe?.shell?.controlsScheme || '');
  obs.steering = dragSteer ? 'drag' : 'tap';
  obs.style = style;
  await shot('01-boot');

  if (obs.booted && obs.isShell && obs.startMode === 'tap_to_start') {
    const pressed = await pressShellButton(drv, '#shell-start-btn', (st) => st.startCard.btn,
      (st) => st.probe?.shell?.started && !st.startCard.shown, 6000);
    inputs.push({ atMs: Date.now() - navStart, type: 'tap_start', via: pressed?.via || 'not registered' });
    obs.startPressedVia = pressed?.via || null;
    if (pressed) state = pressed.state;
    else obs.startFailure = 'the Start button did not start the game by touch, WebDriver click or DOM click';
  }
  // Census arrives after frame 30. Wait for it, but only until the game
  // reports its hero: the game is running by then, and every second spent
  // waiting is a second the hero stands still while hazards fall. A census
  // that lands later is read inside the play loop.
  const censusDeadline = Date.now() + 10000;
  while (obs.booted && Date.now() < censusDeadline && !state?.probe?.census && !state?.snap?.player) {
    await sleep(400);
    state = await drv.exec(readState).catch(() => state);
  }
  const readCensus = (st) => {
    const census = st?.probe?.census || '';
    if (!census && obs.censusRead) return;
    obs.censusRead = !!census;
    obs.sampledEntities = Math.max(0, (census.match(/@\(/g) || []).length - 1);
    obs.anyVisible = /vis=true/.test(census);
  };
  readCensus(state);
  obs.inputReadyMs = /drag|tap|arrow|move|swipe/i.test(state?.status || '') || obs.isShell ? Date.now() - navStart : null;
  await shot('02-start');

  const score0 = scoreOf(state?.hud);
  const playStart = Date.now();
  let lastSig = '';
  let tick = 0;
  let midShot = false;
  let rewardShot = false;
  const deadline = playStart + playSeconds * 1000;
  // The loop reacts as fast as the simulator lets it: one touch, then a lean
  // read (readPlay); the full read (readState) only every second or so.
  const loop = { ticks: 0, moves: 0, touchMs: [], readMs: [], tickMs: [] };
  let lastFull = Date.now();
  while (obs.booted && !obs.startFailure && Date.now() < deadline) {
    const t0 = Date.now();
    loop.ticks++;
    const move = nextMove(style, state, tick++, { drag: dragSteer });
    if (move.kind !== 'wait') loop.moves++;
    if (move.kind === 'drag' && drv.drag) {
      await drv.drag(move.fromX, move.fromY, move.x, move.y, move.holdMs, false).catch((e) => log('drag failed', e.message));
      if (inputs.length < 600) inputs.push({ atMs: Date.now() - playStart, type: 'drag', fromX: Math.round(move.fromX), x: Math.round(move.x), y: Math.round(move.y), why: move.why });
    } else if (move.kind === 'tap' || move.kind === 'drag') {
      await drv.tap(move.x, move.y, move.holdMs, false).catch((e) => log('tap failed', e.message));
      if (inputs.length < 600) inputs.push({ atMs: Date.now() - playStart, type: 'touch', x: Math.round(move.x), y: Math.round(move.y), why: move.why });
    } else {
      await sleep(30);
    }
    const t1 = Date.now();
    if (move.kind !== 'wait' && loop.touchMs.length < 2000) loop.touchMs.push(t1 - t0);
    if (drv.name === 'webdriver' && Date.now() - lastFull < 1000) {
      const lean = await drv.exec(readPlay).catch(() => null);
      if (!lean) { await sleep(300); continue; }
      state = { ...state, snap: lean.snap, rect: lean.rect || state?.rect, hud: lean.hud, endVisible: lean.endVisible,
        result: { ...(state?.result || {}), shown: lean.resultShown } };
    } else {
      state = await drv.exec(readState).catch(() => null);
      if (!state) { await sleep(300); continue; }
      lastFull = Date.now();
    }
    if (loop.readMs.length < 2000) loop.readMs.push(Date.now() - t1);
    if (loop.tickMs.length < 2000) loop.tickMs.push(Date.now() - t0);
    if (!obs.censusRead) readCensus(state);
    const sig = `${state.hud}|${state.status}|${state.liveErrors}|${state.probe?.census || ''}|${state.snap?.score}`;
    if (lastSig && sig !== lastSig) obs.stateChanged = true;
    lastSig = sig;
    const sc = state.snap?.score ?? scoreOf(state.hud);
    if (!timeline.length || timeline[timeline.length - 1].score !== sc || timeline[timeline.length - 1].progress !== state.snap?.objectiveProgress) {
      timeline.push({ atMs: Date.now() - playStart, score: sc, progress: state.snap?.objectiveProgress ?? null, health: state.snap?.health ?? null });
    }
    if (!Number.isFinite(obs.firstRewardMs) && (scoreOf(state.hud) > score0 || (state.snap?.score ?? 0) > 0)) {
      obs.firstRewardMs = Date.now() - playStart;
    }
    if (!rewardShot && Number.isFinite(obs.firstRewardMs)) { rewardShot = true; await shot('03-first-reward'); }
    if (!midShot && Date.now() - playStart > 12000) { midShot = true; await shot('04-mid-play'); }
    if (state.result.shown || state.endVisible || state.snap?.ended) {
      const full = await drv.exec(readState).catch(() => null);
      if (full) state = full;
      obs.endSeen = true;
      obs.endAtMs = Date.now() - playStart;
      obs.winSeen = observedVictory({ won: state.snap?.won ?? null, title: state.result.title || state.endTitle });
      break;
    }
  }
  const med = (a) => (a.length ? [...a].sort((x, y) => x - y)[Math.floor(a.length / 2)] : null);
  const playedMs = Math.max(1, (obs.endAtMs ?? (Date.now() - playStart)));
  obs.loop = { ticks: loop.ticks, moves: loop.moves, medianTouchMs: med(loop.touchMs), medianReadMs: med(loop.readMs),
    medianTickMs: med(loop.tickMs), reactionsPerSec: +(loop.ticks / (playedMs / 1000)).toFixed(2),
    movesPerSec: +(loop.moves / (playedMs / 1000)).toFixed(2) };
  log('play loop', JSON.stringify(obs.loop));
  if (obs.endSeen) {
    // Let the result card settle (it animates in after end_game).
    const d = Date.now() + 4000;
    while (Date.now() < d && !state?.result?.shown) { await sleep(300); state = await drv.exec(readState).catch(() => state); }
  }
  obs.resultCardShown = !!state?.result?.shown;
  obs.resultTitle = state?.result?.title || state?.endTitle || '';
  await shot(obs.endSeen ? '05-result' : '05-end-of-budget');
  obs.finalScore = state?.snap?.score ?? scoreOf(state?.hud);
  obs.finalProgress = state?.snap?.objectiveProgress ?? null;
  const p = state?.probe || {};
  obs.errors = [...(p.errors || [])];
  if (state?.liveErrors > (p.errors || []).length) obs.errors.push(`${state.liveErrors} runtime errors in the live buffer`);

  if (obs.resultCardShown) {
    await drv.exec(setMark).catch(() => {});
    const clickAt = Date.now();
    const again = await pressShellButton(drv, '#shell-again-btn', (st) => st.result.again,
      (st) => !st.result.shown || st.mark !== 'alive', 4000);
    obs.againPressedVia = again?.via || null;
    const d = Date.now() + 8000;
    let frames0 = null;
    while (Date.now() < d) {
      const st = await drv.exec(readState).catch(() => null);
      if (st && st.mark !== 'alive') { obs.restartFailure = 'the page reloaded instead of restarting in place'; break; }
      if (st && !st.result.shown && !st.startCard.shown && st.probe?.shell?.started) {
        if (frames0 === null) frames0 = st.probe.frames;
        else if (st.probe.frames > frames0 + 5) { obs.restartMs = Date.now() - clickAt; break; }
      }
      await sleep(250);
    }
    if (obs.restartMs !== undefined) await shot('06-restarted');
    if (obs.restartMs !== undefined && drv.name === 'webdriver') {
      // Let the restarted round play for 5 s with no WebDriver calls and
      // time its frames: the game's own speed, without the test player's load.
      await drv.exec(startQuietMeter).catch(() => {});
      await sleep(5000);
      obs.quietPerf = await drv.exec(readQuietMeter).catch(() => null);
      log('quiet frames', JSON.stringify(obs.quietPerf));
    }
    if (obs.restartMs === undefined && !obs.restartFailure) obs.restartFailure = 'Play again did not resume play within 8s';
  }
  await rec.stop();

  const contract = outcomeContract(game.ir.rules, game.ir.experience);
  obs.lossOnly = !!contract.lossOnlyChase;
  const checks = summarizeChecks(obs);
  const warnClasses = p.warnCount ? 1 : 0;
  const measurements = {
    errorCount: obs.errors.length, warnClasses,
    firstInputMs: p.firstInputMs ?? undefined, firstRewardMs: obs.firstRewardMs,
    firstRewardTargetSec: game.rules?.gameplayContract?.generated?.firstRewardWithinSec,
    deadInputRate: p.deadInputRate ?? undefined, jankRate: p.jankRate ?? undefined, p95FrameMs: p.p95FrameMs ?? undefined,
  };
  // Frame figures come from the quiet window when there is one: during play
  // the test player polls the page several times a second, which slows the
  // simulator's Safari by itself. The polled figures stay in the report.
  const quiet = obs.quietPerf && Number.isFinite(obs.quietPerf.fps) ? obs.quietPerf : null;
  obs.framesDuringPolledPlay = { fps: p.fps ?? null, jankRate: p.jankRate ?? null, p95FrameMs: p.p95FrameMs ?? null };
  if (quiet) { measurements.jankRate = quiet.jankRate; measurements.p95FrameMs = quiet.p95FrameMs; obs.framesFrom = 'quiet window after restart'; }
  const scored = scoreGame(checks, null, game.rules, measurements);
  const report = {
    folder: game.folder, gameId: game.gameId, title: game.title, regeneratedFrom: game.rules.regeneratedFrom || null,
    driver: drv.name, input: drv.input, device: deviceLabel, viewport: state?.viewport || null, quality: p.quality || null,
    style, verdict: scored.deliveryGate === 'pass' ? 'PASS' : scored.deliveryGate === 'fail' ? 'FAIL' : 'INCONCLUSIVE',
    observations: obs, checks, measurements: { ...measurements, fps: quiet ? quiet.fps : (p.fps ?? null), inputsRecordedByRuntime: p.inputs ?? null },
    timeline, inputs: inputs.slice(0, 200), screenshots: shots, video: rec.path && existsSync(rec.path) ? rec.path : null,
    measuredScore: scored.subscores.measured.score, objective: scored.dimensions.filter((d) => d.score !== null).map((d) => ({ id: d.id, score: d.score, evidence: d.evidence })),
    reviewRequests: scored.reviewRequests.map((r) => r.metricId),
  };
  writeFileSync(join(dir, 'report.json'), JSON.stringify(report, null, 2));
  log(`${game.gameId}: ${report.verdict} style=${style} end=${obs.endSeen} win=${obs.winSeen} score=${obs.finalScore} progress=${obs.finalProgress} firstReward=${obs.firstRewardMs} measured=${report.measuredScore}`);
  return report;
}

// ---------------------------------------------------------------- speed check
// The same game scores very differently on a fast and a slow hosted Mac, so
// before any game plays the probe measures the simulator itself: a fixed
// canvas load drawn every frame on a plain page, and how long one WebDriver
// call and one touch take. A run on a simulator below these marks is still
// played and reported, but marked unfit to score, so its numbers are not
// read as the games' own (marks in ios-sim-strategy.mjs).

function startSpeedLoad() {
  const cv = document.createElement('canvas');
  cv.width = 390; cv.height = 844;
  cv.style.cssText = 'position:fixed;left:0;top:0;width:100vw;height:100vh;z-index:99999';
  document.body.appendChild(cv);
  const g = cv.getContext('2d');
  const c = { n: 0, gaps: [], t0: performance.now(), last: performance.now() };
  window.__dqSpeed = c;
  function frame(t) {
    c.gaps.push(t - c.last); c.last = t; c.n++;
    g.clearRect(0, 0, 390, 844);
    for (let i = 0; i < 300; i++) {
      const a = (t / 900 + i * 0.37) % (Math.PI * 2);
      g.globalAlpha = 0.6;
      g.fillStyle = `hsl(${(i * 13) % 360},70%,55%)`;
      g.beginPath();
      g.arc(195 + Math.cos(a) * (40 + i % 150), 422 + Math.sin(a * 1.3) * (60 + i % 300), 14, 0, Math.PI * 2);
      g.fill();
    }
    if (performance.now() - c.t0 < 4000) requestAnimationFrame(frame);
  }
  requestAnimationFrame(frame);
  return true;
}

function readSpeedLoad() {
  const c = window.__dqSpeed;
  if (!c) return null;
  const gaps = c.gaps.slice(5).sort((a, b) => a - b);
  const secs = (c.last - c.t0) / 1000;
  return { frames: c.n, fps: secs > 0 ? Math.round(c.n / secs) : 0, p95FrameMs: gaps.length ? Math.round(gaps[Math.floor(gaps.length * 0.95)]) : null };
}

function noop() { return 1; }

const median = (xs) => { const a = [...xs].sort((x, y) => x - y); return a.length ? a[Math.floor(a.length / 2)] : null; };

async function measureSpeed(drv, url) {
  await drv.navigate(url);
  await sleep(1000);
  const execTimes = [];
  for (let i = 0; i < 7; i++) { const t = Date.now(); await drv.exec(noop); execTimes.push(Date.now() - t); }
  const tapTimes = [];
  for (let i = 0; i < 3; i++) { const t = Date.now(); await drv.tap(20, 300, 60); tapTimes.push(Date.now() - t); }
  await drv.exec(startSpeedLoad);
  await sleep(4500);
  const load = (await drv.exec(readSpeedLoad)) || { fps: 0, p95FrameMs: null, frames: 0 };
  return { ...load, execMs: median(execTimes), tapMs: median(tapTimes) };
}

// speedCheck measures up to three times, 20 s apart, because a freshly
// booted simulator is often slow for its first minute.
async function speedCheck(drv, url) {
  const tries = [];
  for (let attempt = 1; attempt <= 3; attempt++) {
    let m;
    try { m = await measureSpeed(drv, url); } catch (e) { m = { fps: 0, error: e.message }; }
    const j = judgeSpeed(m);
    tries.push({ ...m, ...j });
    log(`speed check ${attempt}: fps=${m.fps} p95=${m.p95FrameMs} exec=${m.execMs}ms tap=${m.tapMs}ms ${j.fit ? 'fit' : 'unfit: ' + j.reasons.join('; ')}`);
    if (j.fit) break;
    if (attempt < 3) await sleep(20000);
  }
  const last = tries[tries.length - 1];
  return { fit: last.fit, reasons: last.reasons, marks: SPEED_MARKS, tries };
}

// ---------------------------------------------------------------- main
async function main() {
  const health = await fetch(base + '/healthz').catch(() => null);
  if (!health || !health.ok) { console.error('ios-sim-probe: server not reachable at ' + base); process.exit(2); }
  let games = inventoryGames(inventory);
  const only = arg('games', '');
  if (only) games = games.filter((g) => only.split(',').includes(g.gameId) || only.split(',').includes(g.folder));
  if (!games.length) { console.error('ios-sim-probe: no games'); process.exit(2); }

  let drv = null;
  let webdriverError = null;
  if (driverName === 'auto' || driverName === 'webdriver') {
    // Session setup can time out while the simulator's Safari is still
    // starting; try three times before falling back.
    for (let attempt = 1; attempt <= 3 && !drv; attempt++) {
      try { drv = await webDriver(); webdriverError = null; } catch (e) {
        webdriverError = e.message;
        log(`webdriver unavailable (attempt ${attempt}):`, e.message);
        if (attempt < 3) await sleep(15000);
      }
    }
  }
  if (!drv) {
    if (driverName === 'webdriver') { console.error('ios-sim-probe: webdriver required: ' + webdriverError); process.exit(2); }
    drv = await injectedDriver();
  }
  // Warm Mobile Safari up once: the first page load after a cold simulator
  // boot can stall rendering for a long time.
  await drv.navigate(base + '/healthz').catch((e) => log('warm-up navigation failed', e.message));
  await sleep(5000);
  const simulator = drv.name === 'webdriver'
    ? await speedCheck(drv, base + '/healthz')
    : { fit: null, reasons: ['no speed check without WebDriver'], marks: SPEED_MARKS, tries: [] };
  console.error(`SIM-SPEED fit=${simulator.fit} ${simulator.reasons.join('; ')}`);
  const reports = [];
  for (const g of games) {
    try {
      let r = await playGame(drv, g);
      const o = r.observations || {};
      const ranToEnd = o.endSeen || Number.isFinite(o.firstRewardMs);
      if (o.startFailure || !o.booted || (!o.bootFrames && !o.stateChanged && !ranToEnd)) {
        // One fresh load when the page never ran a frame or never started:
        // that points at a stalled simulator, not at the game. A game that
        // paid out a reward or reached its result screen plainly ran, even
        // when the frame counter came back empty, so it keeps its first
        // run. Both runs stay in the report.
        log(`${g.gameId}: no boot, no frames or no start on the first load; loading it once more`);
        const first = r;
        r = await playGame(drv, g);
        r.firstAttempt = { verdict: first.verdict, observations: first.observations };
      }
      r.simulator = { fit: simulator.fit, reasons: simulator.reasons };
      reports.push(r);
    } catch (e) {
      log(`${g.gameId}: harness error`, e.stack || e.message);
      reports.push({ folder: g.folder, gameId: g.gameId, verdict: 'HARNESS_ERROR', error: e.message });
    }
  }
  await drv.close();
  const summary = { device: deviceLabel, udid, driver: drv.name, input: drv.input, webdriverError, simulator, games: reports };
  writeFileSync(join(outDir, 'ios-sim-report.json'), JSON.stringify(summary, null, 2));
  console.log(JSON.stringify(summary, null, 2));
  process.exit(reports.every((r) => r.verdict === 'PASS') ? 0 : 1);
}

main().catch((e) => { console.error(e.stack || e.message); process.exit(2); });
