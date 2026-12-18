import test from 'node:test';
import assert from 'node:assert/strict';
import { judgeSpeed, nextMove, playStyle, scoreOf, summarizeChecks } from './ios-sim-strategy.mjs';

const rect = { left: 0, top: 50, width: 390, height: 844 };
const world = { w: 390, h: 844 };

test('playStyle follows the shell verdict', () => {
  assert.equal(playStyle({ archetype: 'catcher', controlsScheme: 'tap_x' }), 'catcher');
  assert.equal(playStyle({ archetype: 'dodger' }), 'dodger');
  assert.equal(playStyle({ archetype: 'x', controlsScheme: 'tap_target' }), 'tapper');
  assert.equal(playStyle(null), 'sweeper');
});

test('scoreOf reads the first HUD number', () => {
  assert.equal(scoreOf('★ 12 ♥ 2'), 12);
  assert.equal(scoreOf(''), 0);
});

test('catcher steers along the hero lane toward the lowest pickup', () => {
  const snap = { world, player: { x: 195, y: 720 }, entities: [
    { id: 'a', kind: 'pickup', x: 60, y: 300, visible: true },
    { id: 'b', kind: 'pickup', x: 330, y: 600, visible: true },
  ] };
  const m = nextMove('catcher', { snap, rect });
  assert.equal(m.kind, 'tap');
  assert.equal(Math.round(m.x), 330);
  assert.equal(Math.round(m.y), 50 + 720);
});

test('dodger skips a pickup under a falling hazard and flees a threat', () => {
  const snap = { world, player: { x: 195, y: 720 }, entities: [
    { id: 'star', kind: 'pickup', x: 330, y: 600, visible: true },
    { id: 'syringe', kind: 'obstacle', x: 330, y: 500, visible: true },
    { id: 'star2', kind: 'pickup', x: 60, y: 450, visible: true },
  ] };
  assert.equal(Math.round(nextMove('dodger', { snap, rect }).x), 60);
  const threat = { world, player: { x: 195, y: 720 }, entities: [{ id: 'h', kind: 'obstacle', x: 190, y: 600, visible: true }] };
  const m = nextMove('dodger', { snap: threat, rect });
  assert.equal(m.kind, 'tap');
  assert.ok(Math.abs(m.x - 190) > 100, 'moved away from the hazard column');
});

test('tapper taps the lowest pickup where it is', () => {
  const snap = { world, player: { x: 195, y: 720 }, entities: [
    { id: 'p1', kind: 'pickup', x: 100, y: 200, visible: true },
    { id: 'p2', kind: 'pickup', x: 250, y: 500, visible: true },
    { id: 'gone', kind: 'pickup', x: 250, y: 900, visible: true },
  ] };
  const m = nextMove('tapper', { snap, rect });
  assert.deepEqual([Math.round(m.x), Math.round(m.y)], [250, 550]);
});

test('waits without a snapshot', () => {
  assert.equal(nextMove('catcher', {}).kind, 'wait');
});

test('summarizeChecks keeps the gate vocabulary honest', () => {
  const ok = summarizeChecks({ booted: true, errors: [], sampledEntities: 4, anyVisible: true, coldStartMs: 1800,
    inputReadyMs: 2000, firstRewardMs: 3000, stateChanged: true, endSeen: true, winSeen: true, endAtMs: 40000,
    isShell: true, startMode: 'tap_to_start', startCardShown: true, resultCardShown: true, resultTitle: 'Win', restartMs: 900 });
  const s = Object.fromEntries(ok.map((c) => [c.checkId, c.status]));
  assert.equal(s['playtest.boot_clean'], 'pass');
  assert.equal(s['simulation.win_reachable'], 'pass');
  assert.equal(s['shell.restart_in_place'], 'pass');
  const frozen = summarizeChecks({ booted: true, errors: [], sampledEntities: 2, anyVisible: true, coldStartMs: 5000, stateChanged: false, endSeen: false });
  const f = Object.fromEntries(frozen.map((c) => [c.checkId, c.status]));
  assert.equal(f['simulation.no_softlock'], 'fail');
  assert.equal(f['simulation.win_reachable'], 'skip');
  assert.equal(f['budgets.cold_start'], 'skip');
});

test('a drag game is steered by sliding from the hero to the target', () => {
  const snap = { world, player: { x: 195, y: 720 }, entities: [
    { id: 'b', kind: 'pickup', x: 330, y: 600, visible: true },
  ] };
  const m = nextMove('catcher', { snap, rect }, 0, { drag: true });
  assert.equal(m.kind, 'drag');
  assert.equal(Math.round(m.fromX), 195);
  assert.equal(Math.round(m.x), 330);
  assert.equal(Math.round(m.y), 50 + 720);
});

test('judgeSpeed passes a quick simulator and names what a slow one missed', () => {
  assert.deepEqual(judgeSpeed({ fps: 58, p95FrameMs: 20, execMs: 90, tapMs: 400 }), { fit: true, reasons: [] });
  const slow = judgeSpeed({ fps: 22, p95FrameMs: 90, execMs: 900, tapMs: 3000 });
  assert.equal(slow.fit, false);
  assert.equal(slow.reasons.length, 4);
  assert.equal(judgeSpeed({ fps: 0, error: 'x' }).fit, false);
});

test('steering touches are short, like a quick thumb', () => {
  const snap = { world, player: { x: 195, y: 720 }, entities: [{ id: 'b', kind: 'pickup', x: 330, y: 600 }] };
  assert.ok(nextMove('catcher', { snap, rect }, 0).holdMs <= 60);
  assert.ok(nextMove('catcher', { snap, rect }, 0, { drag: true }).holdMs <= 80);
  assert.ok(nextMove('tapper', { snap, rect }, 0).holdMs <= 60);
});

test('a dodger counts the hero and hazard widths when judging a threat', () => {
  // 70 px apart: outside the old fixed 60 px reach, but a 90 px hero and a
  // 38 px icicle overlap there.
  const snap = { world, player: { x: 195, y: 720, w: 90, h: 90 }, entities: [
    { id: 'ice', kind: 'hazard', x: 265, y: 560, w: 38, h: 70 },
  ] };
  const m = nextMove('dodger', { snap, rect }, 0);
  assert.notEqual(m.kind, 'wait');
  assert.match(m.why, /dodge/);
});
