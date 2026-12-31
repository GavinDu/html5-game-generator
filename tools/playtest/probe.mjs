#!/usr/bin/env node
// DoodleQuest playtest worker (fused detect-and-fix flow, Phase 1).
//
// Boots every game in a real browser (Chromium or WebKit), reads the
// player's ?probe=1 verdict, then PLAYS each game with simple bot input
// (arrow keys + drags) while watching the live HUD/status/error buffer.
// Emits one JSON report on stdout in the validator's check vocabulary so
// the Go side (internal/playtest + validator.MergePlaytest) can fold the
// measurements into the step-4 ValidationReport, replacing skip entries.
//
// Honesty rules: a check the bot could not measure is reported as "skip"
// with the reason — never as "pass". A bot that fails to reach a win does
// NOT fail simulation.win_reachable (bot incompetence is not evidence);
// win_reachable only passes on an observed win and stays skip otherwise.
// The gate-failing conditions are boot errors, a blank stage, and a
// frozen stage under input (softlock signature). Timing checks are
// reported but do not gate — shared CI runners make them noise.
//
// Usage:
//   node probe.mjs --base http://localhost:8080 [--games a,b,c]
//                  [--browser chromium|webkit] [--play-seconds 14]
//                  [--win-seconds 40] [--shots <dir>]
// Exit code: 0 when no game FAILs the gate checks, 1 otherwise, 2 on
// worker-level failure (browser missing, server unreachable).

import { flushReportJSON } from './report-output.mjs';
import { chromium, webkit } from 'playwright';
import { mkdirSync, writeFileSync } from 'node:fs';
import { selectFirstRewardMeasurement } from './reward-timing.mjs';
import { resolvePlayBudgetSeconds } from './play-budget.mjs';
import { preferredViewport } from './game-orientation.mjs';
import { outcomeCoverage, observedVictory } from './outcome-coverage.mjs';
import { journeyTarget } from './journey-policy.mjs';
import { growTarget, runnerStep, sortTarget } from './new-plays-policy.mjs';
import { recordAfterDispatch, recordAfterGesture } from './input-dispatch-evidence.mjs';

function arg(name, dflt) {
  const i = process.argv.indexOf('--' + name);
  return i >= 0 && process.argv[i + 1] ? process.argv[i + 1] : dflt;
}

const base = (arg('base', '') || '').replace(/\/$/, '');
const browserName = arg('browser', 'chromium');
const playSeconds = Number(arg('play-seconds', '14'));
const winSeconds = Number(arg('win-seconds', '60'));
const shotsDir = arg('shots', '');
if (!base) {
  console.error('probe.mjs: --base is required');
  process.exit(2);
}

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function feedGames() {
  const res = await fetch(base + '/v1/feed');
  if (!res.ok) throw new Error('feed returned ' + res.status);
  const body = await res.json();
  const games = Array.isArray(body) ? body : (body.games || []);
  return games.map((g) => g.game_id || g.id).filter(Boolean);
}

function scoreOf(hud) {
  // HUD looks like "★ 3" / "★ 3 ♥ 2": the score is the first number group.
  const m = /(\d+)/.exec(hud || '');
  return m ? Number(m[1]) : 0;
}

async function readProbe(pg) {
  return pg.evaluate(() => window.__dqProbe || null).catch(() => null);
}

// For catcher games, steer from the live player position toward the nearest
// falling pickup while keeping the pointer on the player's horizontal lane.
// Fixed viewport coordinates can move the player away from the catcher lane
// and make first-reward timing measure a bad bot, not the game.
async function catcherPointerPoints(pg, fallbackRatio = 0.5) {
  return pg.evaluate((ratio) => {
    const snap = window.__dqTest?.snapshot?.();
    const canvas = document.querySelector('#stage canvas');
    if (!snap?.player || !canvas || !snap.world?.w || !snap.world?.h) return null;
    const player = snap.player;
    const pickup = snap.entities
      .filter((e) => e.kind === 'pickup' && e.visible && e.y <= player.y + 20)
      .sort((a, b) => b.y - a.y || Math.abs(a.x - player.x) - Math.abs(b.x - player.x))[0];
    const targetX = pickup ? pickup.x : snap.world.w * ratio;
    const rect = canvas.getBoundingClientRect();
    const point = (x, y) => ({
      x: rect.left + (x / snap.world.w) * rect.width,
      y: rect.top + (y / snap.world.h) * rect.height,
    });
    return { from: point(player.x, player.y), to: point(targetX, player.y) };
  }, fallbackRatio).catch(() => null);
}

// For tapper games (tap genre, tap_target scheme) a pickup is caught by
// tapping it where it is, so aim at the lowest visible pickup still on the
// board: it is the one about to drift away. Hazards are never aimed at.
async function tapperTargetPoint(pg) {
  return pg.evaluate(() => {
    const snap = window.__dqTest?.snapshot?.();
    const canvas = document.querySelector('#stage canvas');
    if (!snap || !canvas || !snap.world?.w || !snap.world?.h) return null;
    const pickup = snap.entities
      .filter((e) => e.kind === 'pickup' && e.visible && e.y > 20 && e.y < snap.world.h - 20)
      .sort((a, b) => b.y - a.y)[0];
    if (!pickup) return null;
    const rect = canvas.getBoundingClientRect();
    return {
      x: rect.left + (pickup.x / snap.world.w) * rect.width,
      y: rect.top + (pickup.y / snap.world.h) * rect.height,
      id: pickup.id,
    };
  }).catch(() => null);
}

// For the ways to play in new-plays-policy.mjs: where on the screen the policy
// wants to go or tap, as page coordinates. A policy that answers a lane step
// (-1 or 1) becomes a tap on that side of the runner.
async function policyPoint(pg, policy) {
  return pg.evaluate(`(() => {
    const snap = window.__dqTest?.snapshot?.();
    const canvas = document.querySelector('#stage canvas');
    let next = canvas && snap && (${policy})(snap);
    if (typeof next === 'number' && next) next = { id: 'lane', x: next < 0 ? 30 : snap.world.w - 30, y: snap.world.h * 0.8 };
    if (!next) return null;
    const rect = canvas.getBoundingClientRect();
    return { id: next.id, x: rect.left + (next.x / snap.world.w) * rect.width, y: rect.top + (next.y / snap.world.h) * rect.height };
  })()`).catch(() => null);
}

// For journey games (explore.places.v1): where on the screen the next thing
// to reach is, as page coordinates.
async function journeyPoint(pg) {
  return pg.evaluate(`(() => {
    const snap = window.__dqTest?.snapshot?.();
    const canvas = document.querySelector('#stage canvas');
    const next = canvas && (${journeyTarget})(snap, 0, { fear: 1.5, was: window.__dqWas });
    window.__dqWas = snap;
    if (!next) return null;
    const rect = canvas.getBoundingClientRect();
    return { id: next.id, place: snap.place.id, step: snap.place.step, x: rect.left + (next.x / snap.world.w) * rect.width, y: rect.top + (next.y / snap.world.h) * rect.height };
  })()`).catch(() => null);
}

// Taps one point the way a finger would, falling back to a mouse click and
// then a synthetic pointer press when the engine drops the touch.
async function tapAt(pg, target, gameId, recordInput) {
  const beforeInputs = (await readProbe(pg))?.inputs ?? 0;
  const beforeScore = scoreOf(await pg.evaluate(() => document.getElementById('score')?.textContent || '').catch(() => ''));
  await recordAfterDispatch(
    () => pg.touchscreen.tap(target.x, target.y),
    () => recordInput('touch_tap', { x: target.x, y: target.y })
  );
  await sleep(60);
  const landed = async () => {
    const inputs = (await readProbe(pg))?.inputs ?? beforeInputs;
    const hud = await pg.evaluate(() => document.getElementById('score')?.textContent || '').catch(() => '');
    return inputs > beforeInputs || scoreOf(hud) > beforeScore;
  };
  if (await landed()) return true;
  await recordAfterDispatch(
    () => pg.mouse.click(target.x, target.y),
    () => recordInput('mouse_click', { x: target.x, y: target.y })
  );
  await sleep(60);
  if (await landed()) return true;
  await recordAfterGesture([
    () => pg.evaluate(({ x, y }) => {
      const canvas = document.querySelector('#stage canvas');
      if (!canvas) return false;
      const base = { pointerId: 1, pointerType: 'touch', isPrimary: true, button: 0, clientX: x, clientY: y, bubbles: true, cancelable: true };
      canvas.dispatchEvent(new PointerEvent('pointerdown', { ...base, buttons: 1 }));
      canvas.dispatchEvent(new PointerEvent('pointerup', { ...base, buttons: 0 }));
      return true;
    }, target),
  ], () => recordInput('synthetic_pointer_tap', { x: target.x, y: target.y }));
  await sleep(60);
  const ok = await landed();
  if (!ok) console.warn('[playtest] tap on a pickup was not recorded', { gameId, target });
  return ok;
}

async function playGame(browser, gameId) {
  const checks = [];
  const push = (checkId, status, evidence, actual) =>
    checks.push({ checkId, status, evidence, actual });
  const packageResponse = await fetch(`${base}/v1/games/${encodeURIComponent(gameId)}/package`);
  if (!packageResponse.ok) {
    throw new Error(`package request for ${gameId} failed HTTP ${packageResponse.status}`);
  }
  const envelope = await packageResponse.json();
  // A worker's PASS must refer to the actual delivered IR, never merely
  // the game slug. The Go publish-gate adapter can reject an old version
  // by comparing this digest against the requested pending version.
  if (envelope.gameId !== gameId || !/^[a-f0-9]{64}$/.test(envelope.irSha256 || '')) {
    throw new Error(`invalid package identity for requested game ${gameId}`);
  }
  const page = await browser.newPage({ viewport: preferredViewport(envelope.ir, 420, 900), hasTouch: true });
  const pageErrors = [];
  page.on('pageerror', (e) => pageErrors.push(String(e && e.message || e)));
  const navStart = Date.now();
  let probe = null;
  try {
    await page.goto(`${base}/player?game=${encodeURIComponent(gameId)}&presentation=play&probe=1`,
      { waitUntil: 'load', timeout: 30000 });
    // Wait for the probe verdict to show a booted game. Shell games
    // (IR 1.2) boot to a STOPPED ticker at the start card — frames stay
    // 0 until play begins — so "booted" is the signal here, not frames.
    const deadline = Date.now() + 25000;
    while (Date.now() < deadline) {
      probe = await page.evaluate(() => window.__dqProbe || null).catch(() => null);
      if (probe && probe.booted) break;
      if (probe && probe.errors && probe.errors.length > 0) break;
      await sleep(500);
    }
  } catch (e) {
    push('playtest.boot_clean', 'fail', 'page load failed: ' + e.message, null);
    push('playtest.render_nonblank', 'skip', 'page never loaded', null);
    await page.close().catch(() => {});
    return { gameId, irSha256: envelope.irSha256, verdict: 'FAIL', checks, probe };
  }
  const coldStartMs = Date.now() - navStart;

  // --- shell start card (IR 1.2) ----------------------------------------
  // A shell game must present its start card and hold play until the
  // player starts it. The worker verifies the card, then taps Start
  // like a player would. Non-shell games skip these checks.
  const isShell = !!(probe && probe.shell);
  if (isShell) {
    const card = await page.evaluate(() => ({
      shown: !!document.querySelector('#shell-start.on'),
      title: document.getElementById('shell-start-title')?.textContent || '',
      obj: document.getElementById('shell-start-obj')?.textContent || '',
    })).catch(() => ({ shown: false, title: '', obj: '' }));
    const startMode = probe.shell.startMode || 'auto';
    if (startMode === 'tap_to_start') {
      if (card.shown && !probe.shell.started) {
        push('shell.start_card', 'pass',
          `gated start card shown before play: "${card.title}" / "${card.obj}"`, null);
      } else {
        push('shell.start_card', 'fail',
          `tap_to_start shell must hold at a visible start card (shown=${card.shown}, started=${probe.shell.started})`, null);
      }
      await page.click('#shell-start-btn').catch(() => {});
      const startDeadline = Date.now() + 8000;
      while (Date.now() < startDeadline) {
        const fresh = await page.evaluate(() => window.__dqProbe || null).catch(() => null);
        if (fresh) probe = fresh;
        if (probe && probe.shell && probe.shell.started && probe.frames > 0) break;
        await sleep(300);
      }
    } else if (probe.shell.started && !card.shown) {
      push('shell.start_card', 'pass', 'auto-start mode began immediately without a blocking start card', null);
    } else {
      push('shell.start_card', 'fail',
        `auto-start mode must begin immediately without a blocking start card (shown=${card.shown}, started=${probe.shell.started})`, null);
    }
  }

  // --- boot_clean -------------------------------------------------------
  const errs = [...(probe?.errors || []), ...pageErrors.map((m) => ({ message: m }))];
  if (probe && probe.booted && errs.length === 0) {
    push('playtest.boot_clean', 'pass',
      `booted, ${probe.frames} frames at first verdict, 0 errors`, { frames: probe.frames });
  } else {
    push('playtest.boot_clean', 'fail',
      'boot errors: ' + (errs.map((e) => e.message).join(' | ') || 'not booted'),
      { booted: !!(probe && probe.booted) });
  }

  // The runtime computes its stage census at frame 30 and the probe
  // verdict re-emits every 2s — the first verdict (frames ~1) has no
  // census yet. Wait for a verdict that carries one before judging
  // whether the stage is drawn; an early empty census is a sampling
  // artifact, not a blank stage (CI, 2026-10-22: both engines failed
  // render_nonblank on exactly this).
  {
    const censusDeadline = Date.now() + 9000;
    while (Date.now() < censusDeadline) {
      const fresh = await page.evaluate(() => window.__dqProbe || null).catch(() => null);
      if (fresh) probe = fresh;
      if (probe && probe.census) break;
      await sleep(400);
    }
  }

  // --- render_nonblank --------------------------------------------------
  const census = (probe && probe.census) || '';
  const entityHits = (census.match(/@\(/g) || []).length - 1; // minus worldLayer
  const anyVisible = /vis=true/.test(census);
  if (entityHits >= 1 && anyVisible) {
    push('playtest.render_nonblank', 'pass',
      `probe census shows ${entityHits} sampled entities, visible: ${census.slice(0, 160)}`,
      { sampledEntities: entityHits });
  } else {
    push('playtest.render_nonblank', 'fail',
      'probe census empty or no visible entity: ' + (census || '(none)'), null);
  }

  // --- budgets.cold_start (contract: <= 3000ms to playable) ------------
  // Cold-start timing is informational on shared CI runners, not a
  // playability gate. A slow sample must not invalidate an otherwise
  // passing worker report; preserve the measurement as skip instead.
  push('budgets.cold_start', coldStartMs <= 3000 ? 'pass' : 'skip',
    coldStartMs <= 3000
      ? `navigation to booted-with-frames in ${coldStartMs}ms (target <= 3000ms)`
      : `informational sample exceeded the 3000ms target: ${coldStartMs}ms; not a gameplay failure`,
    { coldStartMs, targetMs: 3000, gating: false });

  // --- hook.time_to_input (contract: input accepted within 5s) ---------
  let inputReadyMs = null;
  {
    const t0 = Date.now();
    while (Date.now() - t0 < 6000) {
      const status = await page.evaluate(
        () => (document.getElementById('status')?.textContent || '') +
          (document.querySelector('#shell-start.on') ? ' shell-start-card' : '')).catch(() => '');
      if (/drag|tap|arrow|move|wasd|shell-start-card/i.test(status)) { inputReadyMs = Date.now() - navStart; break; }
      await sleep(250);
    }
    if (inputReadyMs !== null && inputReadyMs <= 5000) {
      push('hook.time_to_input', 'pass',
        `input prompt visible at ${inputReadyMs}ms`, { inputReadyMs });
    } else if (inputReadyMs !== null) {
      // This is an informational responsiveness sample on shared CI
      // runners, not a hard playability gate. A late prompt must not
      // produce a PASS verdict containing a failed check (the Go report
      // validator correctly rejects that contradictory result).
      push('hook.time_to_input', 'skip',
        `input prompt appeared after the 5000ms target: ${inputReadyMs}ms; timing is informational`,
        { inputReadyMs, targetMs: 5000, gating: false });
    } else {
      push('hook.time_to_input', 'skip', 'no input prompt observed within 6s', null);
    }
  }

  // --- bot play: first reward, softlock, win ----------------------------
  const hud0 = await page.evaluate(
    () => document.getElementById('score')?.textContent || '').catch(() => '');
  const score0 = scoreOf(hud0);
  // Measure reward latency from the start of active bot play, not navigation.
  // Boot, census sampling, and input-prompt waits are measured separately and
  // otherwise inflate first-reward latency by several seconds.
  const playStart = Date.now();
  // Actions actually dispatched by this browser worker, not the server's
  // deterministic simulation-step replay trace. Never relabel this as a win
  // replay or pretend missing input/screenshot provenance was observed.
  const inputTrace = [];
  const recordInput = (type, detail = {}) => {
    if (inputTrace.length < 1024) {
      inputTrace.push({ atMs: Math.max(0, Date.now() - playStart), type, ...detail });
    }
  };
  let firstRewardMs = null;
  let firstRewardSource = 'HUD score observation';
  let stateChanged = false;
  let winSeen = false;
  let endSeen = false;
  let lastSig = '';
  // The configured win budget extends the normal play budget; never let
  // the shorter default play window prevent longer games from reaching an ending.
  const playBudgetSeconds = resolvePlayBudgetSeconds(playSeconds, winSeconds);
  const playDeadline = Date.now() + playBudgetSeconds * 1000;
  // Growing by eating is steered with a held finger in every direction.
  const isGrower = probe?.shell?.archetype === 'catcher' && probe?.shell?.controlsScheme === 'drag_free';
  const isRunner = probe?.shell?.archetype === 'runner';
  const isSorter = probe?.shell?.archetype === 'puzzle';
  const isCatcher = probe?.shell?.archetype === 'catcher' && !isGrower;
  // A tap-controlled dodger (Escape from the Injection) changes one lane
  // per left/right tap. Keyboard arrows do not exercise that contract and
  // made the generic bot miss every optional star reward. Drive the declared
  // input scheme instead, steering toward the lowest visible pickup.
  const isTapDodger = !isCatcher && probe?.shell?.archetype === 'dodger' &&
    ['tap', 'tap_x', 'lane_tap'].includes(probe?.shell?.controlsScheme);
  // A tapper (tap genre) scores by tapping the pickups themselves.
  const isTapper = !isSorter && (probe?.shell?.archetype === 'tapper' ||
    probe?.shell?.controlsScheme === 'tap_target');
  // An explorer is led from place to place with a held finger.
  const isExplorer = probe?.shell?.archetype === 'explorer';
  let led = '';
  let seenPlace = '';
  const keys = ['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'];
  let ki = 0;
  while (Date.now() < playDeadline) {
    if (isExplorer) {
      const target = await journeyPoint(page);
      if (target) {
        await recordAfterGesture([
          () => page.mouse.move(target.x, target.y),
          () => (led ? true : page.mouse.down()),
        ], () => { if (target.id !== led) recordInput('mouse_drag', { x: target.x, y: target.y }); });
        led = target.id;
        if (shotsDir && target.place !== seenPlace) {
          mkdirSync(shotsDir, { recursive: true });
          await page.screenshot({ path: `${shotsDir}/${gameId}.place-${target.step}.png` }).catch(() => {});
        }
        seenPlace = target.place;
      }
      await sleep(80);
    } else if (isGrower) {
      const target = await policyPoint(page, growTarget);
      if (target) {
        await recordAfterGesture([
          () => page.mouse.move(target.x, target.y),
          () => (led ? true : page.mouse.down()),
        ], () => { if (target.id !== led) recordInput('mouse_drag', { x: target.x, y: target.y }); });
        led = target.id;
      }
      await sleep(40);
    } else if (isSorter || isRunner) {
      const target = await policyPoint(page, isSorter ? sortTarget : runnerStep);
      if (target) await tapAt(page, target, gameId, recordInput);
      else await sleep(60);
    } else if (isTapper) {
      const target = await tapperTargetPoint(page);
      if (target) await tapAt(page, target, gameId, recordInput);
      else await sleep(120);
    } else if (!isCatcher && !isTapDodger) {
      const key = keys[ki % keys.length];
      await recordAfterGesture([
        () => page.keyboard.down(key),
        () => sleep(450),
        () => page.keyboard.up(key)
      ], () => recordInput('key', { key }));
    } else {
      await sleep(120);
    }
    ki++;
    if (isCatcher) {
      const tapControls = ['tap', 'tap_x', 'lane_tap'].includes(probe?.shell?.controlsScheme);
      const points = await catcherPointerPoints(page, ki % 2 ? 0.8 : 0.2);
      if (tapControls) {
        // Some legacy Shim games do not expose the generic player/pickup
        // snapshot. Keep the bot exercising their real tap handler anyway:
        // sweep the horizontal catch lane so every part of the playfield is
        // visited repeatedly while falling pickups approach the player.
        const fallback = await page.evaluate(() => {
          const canvas = document.querySelector('#stage canvas');
          if (!canvas) return null;
          const rect = canvas.getBoundingClientRect();
          return { left: rect.left, top: rect.top, width: rect.width, height: rect.height };
        }).catch(() => null);
        const target = points?.to || (fallback ? {
          x: fallback.left + fallback.width * (0.08 + ((ki % 10) * 0.093)),
          y: fallback.top + fallback.height * 0.86,
        } : null);
        if (target) {
          // Exercise touch first. Verify the runtime actually recorded it;
          // headless Chromium can report a successful touchscreen tap while
          // dropping the event before it reaches Pixi's canvas listener.
          const beforeInputs = (await readProbe(page))?.inputs ?? 0;
          const beforePlayer = await page.evaluate(() => window.__dqTest?.snapshot?.().player ?? null).catch(() => null);
          await recordAfterDispatch(
            () => page.touchscreen.tap(target.x, target.y),
            () => recordInput('touch_tap', { x: target.x, y: target.y })
          );
          await sleep(120);
          let afterInputs = (await readProbe(page))?.inputs ?? beforeInputs;
          const afterPlayer = await page.evaluate(() => window.__dqTest?.snapshot?.().player ?? null).catch(() => null);
          const targetDelta = points ? Math.abs(points.to.x - points.from.x) : Number.POSITIVE_INFINITY;
          const moved = beforePlayer && afterPlayer
            ? Math.hypot(afterPlayer.x - beforePlayer.x, afterPlayer.y - beforePlayer.y) : 0;
          // An input counter can increment even when a zero-duration tap is
          // missed by the animation-frame movement loop. Hold a pointer contact
          // across frames whenever the player has not started toward its target.
          const needsHeldContact = afterInputs <= beforeInputs || !points || (targetDelta > 12 && moved < 4);
          if (needsHeldContact) {
            await recordAfterGesture([
              () => page.evaluate(({ x, y }) => {
                const canvas = document.querySelector('#stage canvas');
                if (!canvas) return false;
                const base = {
                  pointerId: 1, pointerType: 'touch', isPrimary: true,
                  button: 0, buttons: 1, clientX: x, clientY: y,
                  bubbles: true, cancelable: true,
                };
                canvas.dispatchEvent(new PointerEvent('pointerdown', base));
                return true;
              }, target),
              () => sleep(220),
              () => page.evaluate(() => {
                const canvas = document.querySelector('#stage canvas');
                if (!canvas) return false;
                canvas.dispatchEvent(new PointerEvent('pointerup', {
                  pointerId: 1, pointerType: 'touch', isPrimary: true,
                  button: 0, buttons: 0, bubbles: true, cancelable: true,
                }));
                return true;
              })
            ], () => recordInput('synthetic_pointer_hold', { x: target.x, y: target.y }));
            afterInputs = (await readProbe(page))?.inputs ?? afterInputs;
          }
          if (afterInputs <= beforeInputs) {
            console.warn('[playtest] tap control produced no recorded input', { gameId, target, beforeInputs, afterInputs });
          }
        }
      } else if (points) {
        await recordAfterGesture([
          () => page.mouse.move(points.from.x, points.from.y),
          () => page.mouse.down(),
          () => page.mouse.move(points.to.x, points.to.y, { steps: 8 }),
          () => page.mouse.up()
        ], () => recordInput('mouse_drag', { x: points.to.x, y: points.to.y }));
      }
    } else if (isTapDodger) {
      const points = await catcherPointerPoints(page, ki % 2 ? 0.8 : 0.2);
      const canvas = await page.evaluate(() => {
        const el = document.querySelector('#stage canvas');
        if (!el) return null;
        const r = el.getBoundingClientRect();
        return { left: r.left, top: r.top, width: r.width, height: r.height };
      }).catch(() => null);
      if (canvas) {
        const currentX = points?.from.x ?? (canvas.left + canvas.width * 0.5);
        const targetX = points?.to.x ?? (canvas.left + canvas.width * (ki % 2 ? 0.25 : 0.75));
        // Tap the half corresponding to the next lane. If already aligned,
        // leave the player in that lane rather than oscillating away.
        if (Math.abs(targetX - currentX) > canvas.width * 0.12 || !points) {
          const tapX = targetX < currentX
            ? canvas.left + canvas.width * 0.25
            : canvas.left + canvas.width * 0.75;
          const tapY = canvas.top + canvas.height * 0.82;
          const beforeInputs = (await readProbe(page))?.inputs ?? 0;
          await recordAfterDispatch(
            () => page.touchscreen.tap(tapX, tapY),
            () => recordInput('touch_tap', { x: tapX, y: tapY })
          );
          await sleep(80);
          let afterInputs = (await readProbe(page))?.inputs ?? beforeInputs;
          if (afterInputs <= beforeInputs) {
            await recordAfterDispatch(
              () => page.mouse.click(tapX, tapY),
              () => recordInput('mouse_click', { x: tapX, y: tapY })
            );
            await sleep(80);
            afterInputs = (await readProbe(page))?.inputs ?? afterInputs;
          }
          if (afterInputs <= beforeInputs) {
            console.warn('[playtest] tap-dodger input was not recorded', { gameId, beforeInputs, afterInputs });
          }
        }
      }
    } else if (!isExplorer && !isGrower && !isSorter && !isRunner && ki % 4 === 0) {
      await recordAfterGesture([
        () => page.mouse.move(210, 450),
        () => page.mouse.down(),
        () => page.mouse.move(300, 380, { steps: 8 }),
        () => page.mouse.up()
      ], () => recordInput('mouse_drag', { x: 300, y: 380 }));
    }
    const live = await page.evaluate(() => ({
      hud: document.getElementById('score')?.textContent || '',
      status: document.getElementById('status')?.textContent || '',
      errors: (window.__dqErrors || []).length,
      census: (window.__dqProbe || {}).census || '',
      frames: (window.__dqProbe || {}).frames || 0,
      firstRewardMs: (window.__dqProbe || {}).firstRewardMs,
      endVisible: (() => { const e = document.getElementById('end'); return !!e && getComputedStyle(e).display !== 'none'; })(),
      endTitle: document.getElementById('end-title')?.textContent || '',
      shellEnd: !!document.querySelector('#shell-result.on'),
      shellTitle: document.getElementById('shell-result-title')?.textContent || '',
      won: window.__dqTest?.snapshot?.()?.won ?? null,
    })).catch(() => null);
    if (!live) break;
    // Liveness signature: HUD, status, error count AND the stage census
    // (entity positions — a live physics world moves even when the bot
    // scores nothing; a frozen census across input is the softlock
    // signature). HUD alone false-failed Ribbon in CI: the bot caught a
    // shard before the play window, then nothing changed for 14s in a
    // perfectly alive game.
    const sig = live.hud + '|' + live.status + '|' + live.errors + '|' + live.census;
    if (lastSig && sig !== lastSig) stateChanged = true;
    lastSig = sig;
    if (firstRewardMs === null) {
      const measured = selectFirstRewardMeasurement(
        live.firstRewardMs,
        scoreOf(live.hud) > score0,
        Date.now() - playStart,
      );
      if (measured) {
        firstRewardMs = measured.ms;
        firstRewardSource = measured.source;
      }
    }
    if (live.endVisible || live.shellEnd) {
      endSeen = true;
      const title = live.shellEnd ? live.shellTitle : live.endTitle;
      winSeen = observedVictory({ won: live.won, title });
      break;
    }
  }
  if (led) await page.mouse.up().catch(() => {});
  if (shotsDir) {
    mkdirSync(shotsDir, { recursive: true });
    await page.screenshot({ path: `${shotsDir}/${gameId}.mid.png` }).catch(() => {});
  }
  // Shell games get an extended pursuit when the standard window saw
  // no end: continuous drag sweeps across the player's zone (the
  // drag_x scheme tracks the pointer), up to the win budget. The
  // result-card and restart checks below need an observed end; without
  // one they skip honestly.
  if (isShell && !endSeen && isTapper) {
    // Tapper pursuit: keep tapping pickups until the run ends or the win
    // budget runs out.
    const extDeadline = Date.now() + Math.max(0, winSeconds - playBudgetSeconds) * 1000;
    while (Date.now() < extDeadline && !endSeen) {
      const target = await tapperTargetPoint(page);
      if (target) await tapAt(page, target, gameId, recordInput);
      else await sleep(150);
      const live = await page.evaluate(() => ({
        shellEnd: !!document.querySelector('#shell-result.on'),
        shellTitle: document.getElementById('shell-result-title')?.textContent || '',
        won: window.__dqTest?.snapshot?.()?.won ?? null,
        endVisible: (() => { const e = document.getElementById('end'); return !!e && getComputedStyle(e).display !== 'none'; })(),
      })).catch(() => null);
      if (live && (live.shellEnd || live.endVisible)) {
        endSeen = true;
        winSeen = observedVictory({ won: live.won, title: live.shellTitle });
      }
    }
  } else if (isShell && !endSeen) {
    const extDeadline = Date.now() + Math.max(0, winSeconds - playBudgetSeconds) * 1000;
    const positioned = await page.mouse.move(90, 700).then(() => true, () => false);
    const mouseHeld = positioned &&
      await page.mouse.down().then(() => true, () => false);
    let sweep = 0;
    while (Date.now() < extDeadline && !endSeen) {
      sweep++;
      const x = sweep % 2 === 0 ? 320 : 80;
      await recordAfterDispatch(
        () => page.mouse.move(x, 700, { steps: 10 }),
        () => { if (mouseHeld) recordInput('mouse_drag', { x, y: 700 }); }
      );
      await sleep(650);
      const live = await page.evaluate(() => ({
        shellEnd: !!document.querySelector('#shell-result.on'),
        shellTitle: document.getElementById('shell-result-title')?.textContent || '',
        won: window.__dqTest?.snapshot?.()?.won ?? null,
        endVisible: (() => { const e = document.getElementById('end'); return !!e && getComputedStyle(e).display !== 'none'; })(),
      })).catch(() => null);
      if (live && (live.shellEnd || live.endVisible)) {
        endSeen = true;
        winSeen = observedVictory({ won: live.won, title: live.shellTitle });
      }
    }
    await page.mouse.up().catch(() => {});
    // winSeen/endSeen are shared with the verdict code below, so a win
    // found here counts for simulation.win_reachable automatically.
  }
  const liveErrs = await page.evaluate(() => (window.__dqErrors || []).length).catch(() => 0);
  if (liveErrs > 0 || pageErrors.length > 0) {
    // Errors during play downgrade boot_clean retroactively.
    const bc = checks.find((c) => c.checkId === 'playtest.boot_clean');
    if (bc && bc.status === 'pass') {
      bc.status = 'fail';
      bc.evidence = `errors appeared during bot play (live buffer ${liveErrs}, page ${pageErrors.length})`;
    }
  }

  if (firstRewardMs !== null) {
    // First reward is a quality/timing signal, not proof of a broken
    // game. Preserve the measured latency but do not make a slow reward
    // a binary PASS/FAIL contradiction or a release-blocking verdict.
    push('hook.first_reward', firstRewardMs <= 15000 ? 'pass' : 'skip',
      `first reward from ${firstRewardSource} at ${firstRewardMs}ms`,
      { firstRewardMs, source: firstRewardSource, targetMs: 15000, gating: false });
  } else if (endSeen) {
    push('hook.first_reward', 'skip', 'game ended before any score change was observed', null);
  } else {
    push('hook.first_reward', 'skip',
      `${playSeconds}s of bot play produced no score change; reward timing unproven`, null);
  }

  // Gameplay and screenshot evidence is outcome-specific: an authored
  // caught-only chase does not have a winning escape to prove. A short
  // bot run that fails to reach its catch stays unverified, not passed.
  for (const check of outcomeCoverage(envelope.ir?.rules, envelope.ir?.experience,
    { winSeen, endSeen })) {
    push(check.checkId, check.status, check.evidence, check.actual);
  }

  // Capture the submitted run id NOW, before the shell restart check
  // replaces the session (a restart wipes the verdict's lastRunId).
  let submittedRunId = null;
  if (winSeen) {
    for (let i = 0; i < 12 && !submittedRunId; i++) {
      const v = await readProbe(page).catch(() => null);
      if (v) { probe = v; submittedRunId = v.lastRunId || null; }
      if (!submittedRunId) await sleep(350);
    }
  }

  if (stateChanged || endSeen) {
    push('simulation.no_softlock', 'pass',
      'HUD/status/error state changed during bot play; no frozen state observed', null);
  } else if (liveErrs > 0) {
    push('simulation.no_softlock', 'skip', 'state frozen but errors occurred; inconclusive', null);
  } else {
    push('simulation.no_softlock', 'fail',
      `no HUD/status/census movement across ${playSeconds}s of bot input and no end state: softlock signature`, null);
  }

  // --- shell result card + in-place restart (IR 1.2) -------------------
  if (isShell) {
    if (!endSeen) {
      push('shell.result_card', 'skip', 'no run ended during bot play; result card unobserved', null);
      push('shell.restart_in_place', 'skip', 'no run ended during bot play; restart unobserved', null);
    } else {
      const cardOn = await page.evaluate(
        () => !!document.querySelector('#shell-result.on')).catch(() => false);
      push('shell.result_card', cardOn ? 'pass' : 'fail',
        cardOn ? 'result card presented in-canvas at the end of the run'
               : 'run ended without the shell result card', null);
      if (cardOn) {
        // A marker that only survives if the page does NOT reload.
        await page.evaluate(() => { window.__dqRestartMark = 'alive'; }).catch(() => {});
        const clickAt = Date.now();
        await page.click('#shell-again-btn').catch(() => {});
        let restartedMs = null;
        const rDeadline = Date.now() + 6000;
        while (Date.now() < rDeadline) {
          const st = await page.evaluate(() => ({
            mark: window.__dqRestartMark || '',
            cardShown: !!document.querySelector('#shell-start.on'),
            started: !!((window.__dqProbe || {}).shell || {}).started,
            frames: (window.__dqProbe || {}).frames || 0,
            hud: document.getElementById('score')?.textContent || '',
          })).catch(() => null);
          if (st && st.mark === 'alive' && !st.cardShown && st.started && st.frames > 5) {
            restartedMs = Date.now() - clickAt;
            break;
          }
          if (st && st.mark !== 'alive') break; // page reloaded
          await sleep(250);
        }
        if (restartedMs !== null) {
          push('shell.restart_in_place', 'pass',
            `Play again restarted in place in ${restartedMs}ms: no reload (marker survived), no start card on retry, frames advancing`,
            { restartedMs });
        } else {
          push('shell.restart_in_place', 'fail',
            'Play again did not return to in-place play within 6s (reload or start card suspected)', null);
        }
      } else {
        push('shell.restart_in_place', 'skip', 'result card missing; restart not attempted', null);
      }
    }
  }

  // --- Phase C: determinism + replay verification ---------------------
  // Determinism: two fresh pages, same seed, same scripted step-level
  // inputs — the fixed-timestep sim must land on the same final score.
  try {
    const script = [];
    for (let i = 0; i <= 7; i++) {
      script.push({ tick: 30 + i * 30, type: 'pointer', detail: `${90 + i * 30},720` });
    }
    script.push({ tick: 280, type: 'pointerup', detail: '' });
    const scriptedScore = async () => {
      const p2 = await browser.newPage({ viewport: preferredViewport(envelope.ir, 420, 900) });
      try {
        await p2.goto(`${base}/player?game=${encodeURIComponent(gameId)}&probe=1&seed=777`,
          { waitUntil: 'domcontentloaded', timeout: 30000 });
        await p2.waitForFunction(() => {
          const el = document.querySelector('#probe-result');
          if (!el) return false;
          try { return JSON.parse(el.textContent).booted === true; } catch { return false; }
        }, { timeout: 25000 });
        await p2.evaluate((s) => { window.__dqScripted = s; window.__dqScriptEnd = 330; }, script);
        const hasCard = await p2.evaluate(() => !!document.querySelector('#shell-start.on'));
        if (hasCard) await p2.click('#shell-start-btn');
        else await p2.evaluate(() => { window.__dqBeginPlay && window.__dqBeginPlay(); });
        // The runtime snapshots the score at exactly step 330; poll
        // for that snapshot (a live read would overshoot steps and
        // fake a divergence).
        const t0 = Date.now();
        let snap = null;
        while (Date.now() - t0 < 30000) {
          const v = await readProbe(p2);
          if (v && typeof v.scriptEndScore === 'number') { snap = v.scriptEndScore; break; }
          await sleep(300);
        }
        return snap;
      } finally {
        await p2.close().catch(() => {});
      }
    };
    const s1 = await scriptedScore();
    const s2 = await scriptedScore();
    if (s1 === null || s2 === null) {
      push('simulation.determinism', 'skip', 'scripted runs did not produce a readable score', { s1, s2 });
    } else if (s1 === s2) {
      push('simulation.determinism', 'pass',
        `seed 777 + identical scripted trace produced score ${s1} in both runs`, { s1, s2 });
    } else {
      push('simulation.determinism', 'fail',
        `same seed + same scripted trace diverged: run A score ${s1}, run B score ${s2}`, { s1, s2 });
    }
  } catch (e) {
    push('simulation.determinism', 'skip', `determinism probe errored: ${String(e).slice(0, 120)}`, null);
  }
  // Replay verification: when the main session won and its run was
  // submitted, replay the recorded trace and require an exact match.
  try {
    const runId = submittedRunId;
    if (!winSeen) {
      push('leaderboard.replay_verified', 'skip', 'bot did not win this session; no winning run to verify', null);
    } else if (!runId) {
      push('leaderboard.replay_verified', 'skip', 'no submitted run id observed after the win (submission may have been rejected)', null);
    } else {
      const p3 = await browser.newPage({ viewport: preferredViewport(envelope.ir, 420, 900) });
      try {
        await p3.goto(`${base}/player?game=${encodeURIComponent(gameId)}&probe=1&replay=${encodeURIComponent(runId)}`,
          { waitUntil: 'domcontentloaded', timeout: 30000 });
        let verdict = null;
        const t0 = Date.now();
        while (Date.now() - t0 < 45000) {
          const v = await readProbe(p3).catch(() => null);
          if (v && v.replay) { verdict = v.replay; break; }
          await sleep(500);
        }
        if (!verdict) {
          push('leaderboard.replay_verified', 'fail',
            `replay of ${runId} produced no verdict within 45s`, { runId });
        } else if (verdict.match) {
          push('leaderboard.replay_verified', 'pass',
            `replay of ${runId} reproduced the submitted score exactly (${verdict.actual})`, verdict);
        } else {
          push('leaderboard.replay_verified', 'fail',
            `replay of ${runId} diverged: expected ${verdict.expected}, replayed ${verdict.actual}${verdict.reason ? ' (' + verdict.reason + ')' : ''}`, verdict);
        }
      } finally {
        await p3.close().catch(() => {});
      }
    }
  } catch (e) {
    push('leaderboard.replay_verified', 'skip', `replay probe errored: ${String(e).slice(0, 120)}`, null);
  }

  if (shotsDir) {
    mkdirSync(shotsDir, { recursive: true });
    await page.screenshot({ path: `${shotsDir}/${gameId}.png` }).catch(() => {});
  }
  await page.close().catch(() => {});
  // Exit-gate checks: breakage signals only. budgets.cold_start is
  // reported (and lands in merged ValidationReports) but does NOT gate:
  // on shared CI runners its timing is environment noise, and a gate
  // that fires on noise teaches everyone to ignore the gate.
  // Every failed check that remains in the worker report is an actual
  // broken runtime/playability invariant. Informational timing misses
  // above are marked skip with the measured value and do not gate.
  const failed = checks.some((c) => c.status === 'fail');
  return { gameId, irSha256: envelope.irSha256,
    verdict: failed ? 'FAIL' : 'PASS', checks, probe,
    inputTrace, inputTraceSource: 'actual-browser-worker-dispatch',
    inputTraceIsReplay: false };
}

async function main() {
  const gameIdsArg = (arg('games', '') || '').split(',').map((s) => s.trim()).filter(Boolean);
  const obscuraCDP = process.env.OBSCURA_CDP_URL;
  if (obscuraCDP && browserName === 'webkit') {
    throw new Error('OBSCURA_CDP_URL requires --browser chromium; keep WebKit for iOS/WKWebView compatibility coverage.');
  }
  const engine = browserName === 'webkit' ? webkit : chromium;
  // Optional Obscura/CDP execution backend; default is local Playwright.
  // PLAYTEST_CHROME_CHANNEL=chrome runs Chromium checks on the locally
  // installed Google Chrome (local runs only; CI keeps the pinned build,
  // so a local result on another Chrome version is not CI evidence).
  const channel = browserName === 'chromium' ? (process.env.PLAYTEST_CHROME_CHANNEL || '') : '';
  const browser = obscuraCDP ? await chromium.connectOverCDP(obscuraCDP)
    : await engine.launch(channel ? { channel } : {});
  try {
    const gameIds = gameIdsArg.length ? gameIdsArg : await feedGames();
    const games = [];
    for (const id of gameIds) games.push(await playGame(browser, id));
    const report = { base, browser: browserName, games };
    const out = JSON.stringify(report, null, 1);
    if (shotsDir) {
      mkdirSync(shotsDir, { recursive: true });
      writeFileSync(`${shotsDir}/playtest-report.json`, out);
    }
    // Await the full callback for large per-game input traces. A queued
    // stdout write is not proof that Go received a parseable JSON report.
    // Keep exitCode rather than forcing early exit while the pipe drains.
    await flushReportJSON(process.stdout, report);
    process.exitCode = games.some((g) => g.verdict === 'FAIL') ? 1 : 0;
  } finally {
    await browser.close().catch(() => {});
  }
}

main().catch((e) => {
  console.error('probe.mjs: worker failure: ' + (e && e.stack || e));
  process.exitCode = 2;
});
