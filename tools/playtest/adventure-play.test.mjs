import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { openGame } from './headless-player.mjs';
import { journeyTarget } from './journey-policy.mjs';

const self = fileURLToPath(import.meta.url);

// play goes through a whole adventure and reports what happened. By tap,
// the hero is sent to each thing with one touch; otherwise a finger is held.
async function play(name, pick, byTap, still, careful) {
  const ir = JSON.parse(await readFile(new URL(`../../internal/recipe/testdata/${name}.ir.json`, import.meta.url), 'utf8'));
  const game = await openGame(ir);
  const places = [];
  const outside = [];
  let sent = '';
  let s = game.snapshot();
  const seen = [s];
  for (let step = 0; step < 60 * 120 && !s.ended && !s.failed; step++) {
    const next = still ? null : journeyTarget(s, pick, careful ? { fear: 1.6, was: seen[0], area: ir.scenes[0].places.find((p) => p.id === s.place.id).area } : {});
    if (next && !byTap) game.drag(next.x, next.y);
    if (next && byTap && next.id !== sent) { game.tap(next.x, next.y); sent = next.id; }
    game.tick();
    s = game.snapshot();
    seen.push(s);
    if (seen.length > 10) seen.shift();
    if (places.at(-1) !== s.place.id) places.push(s.place.id);
    const [x, y, w, h] = ir.scenes[0].places.find((p) => p.id === s.place.id).area;
    if (s.player.x < x || s.player.x > x + w || s.player.y < y || s.player.y > y + h) outside.push([s.place.id, s.player.x, s.player.y]);
  }
  return { won: s.won, score: s.score, progress: s.objectiveProgress, places, outside, told: game.told, hud: game.hud(),
    errors: game.errors, seconds: s.t, hash: s.semanticFingerprint, camera: s.place.camera };
}

if (process.env.DQ_PLAY_ONE) {
  // One game a process: the player keeps its page's globals.
  const [name, pick, how] = process.env.DQ_PLAY_ONE.split(',');
  process.stdout.write('\n@@' + JSON.stringify(await play(name, Number(pick), how === 'tap', how === 'still', how === 'care')));
  process.exit(0);
}

function run(...how) {
  const { NODE_TEST_CONTEXT, ...env } = process.env;
  const out = spawnSync(process.execPath, [self], { env: { ...env, DQ_PLAY_ONE: how.join(',') }, encoding: 'utf8', timeout: 60000 });
  const at = out.stdout.lastIndexOf('\n@@');
  assert.ok(at >= 0, out.stderr || out.stdout);
  return JSON.parse(out.stdout.slice(at + 3));
}

test('an adventure is won whichever way is taken, by dragging or by tapping', () => {
  for (const [pick, way] of [[0, 'p3a'], [1, 'p3b']]) {
    for (const how of ['drag', 'tap']) {
      const r = run('shells', pick, how);
      assert.deepEqual(r.errors, []);
      assert.equal(r.won, true, `${way} by ${how}: ${JSON.stringify(r)}`);
      assert.deepEqual(r.places, ['p1a', 'p2a', way, 'p4a']);
      assert.deepEqual(r.outside, [], 'the hero left the place');
      assert.match(r.hud, /^Place 4\/4/);
      assert.ok(r.told.length >= 8, `told only ${r.told.length} lines`);
      assert.ok(r.seconds > 10, `over in ${r.seconds}s`);
    }
  }
});

test('a gentle adventure cannot be lost and shows no lives', () => {
  const r = run('picnic', 0, 'drag');
  assert.equal(r.won, true, JSON.stringify(r));
  assert.doesNotMatch(r.hud, /♥/);
});

test('the same touches play the same adventure', () => {
  const [a, b] = [run('shells', 1, 'drag'), run('shells', 1, 'drag')];
  assert.equal(a.hash, b.hash);
  assert.equal(a.seconds, b.seconds);
});

// The kinds of adventure other than helping friends (internal/recipe/adventures.go).
for (const kind of ['escape', 'chase', 'mystery', 'course', 'boss', 'night', 'treasure', 'rescue']) {
  test(`${kind}: won by somebody who looks out, whichever way they go, and never by standing still`, () => {
    for (const pick of [0, 1]) {
      const r = run(kind, pick, 'care');
      assert.deepEqual(r.errors, []);
      assert.equal(r.won, true, `way ${pick}: ${JSON.stringify(r)}`);
      assert.deepEqual(r.outside, [], 'the hero left the place');
      assert.ok(r.seconds > 10 && r.seconds < 90, `over in ${r.seconds}s`);
    }
    const idle = run(kind, 0, 'still');
    assert.equal(idle.won, false, 'standing still wins');
    assert.deepEqual(idle.errors, []);
  });
}
