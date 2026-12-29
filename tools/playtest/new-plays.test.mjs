// Whole games of the ways to play that came from internal/ideas, in the
// shipped player with its real physics and without a browser: each can be
// won by playing well, lost by playing badly, and plays the same twice.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { openGame } from './headless-player.mjs';
import { growTarget, runnerStep, sortTarget } from './new-plays-policy.mjs';

const self = fileURLToPath(import.meta.url);

async function play(name, how) {
  const ir = JSON.parse(await readFile(process.env.DQ_PLAY_IR || new URL(`../../internal/recipe/testdata/${name}.ir.json`, import.meta.url), 'utf8'));
  const game = await openGame(ir, { seed: Number(process.env.DQ_PLAY_SEED || 7) });
  const scheme = ir.experience.controls.scheme;
  let s = game.snapshot();
  const first = s.player.w;
  let widest = first, crowded = 0, nextAt = 0, rewardAt = 0;
  for (let step = 0; step < 60 * 150 && !s.ended; step++) {
    if (scheme === 'lane_tap') {
      if (step >= nextAt) {
        const trouble = s.entities.filter((e) => e.kind === 'obstacle' && e.y > 0 && e.y < s.player.y + 20).sort((a, b) => b.y - a.y)[0];
        const dir = how === 'well' ? runnerStep(s) : Math.sign(Math.round((trouble?.x ?? s.player.x) - s.player.x));
        if (dir) { game.tap(dir < 0 ? 60 : 330, 700); nextAt = step + 9; }
      }
      const blocked = new Set(s.entities.filter((e) => e.kind === 'obstacle' && Math.abs(e.y - s.player.y) < 70).map((e) => Math.round(e.x)));
      if (blocked.size > 2) crowded++;
    } else if (scheme === 'drag_free') {
      const big = s.entities.filter((e) => e.kind === 'obstacle' && e.y > 0 && e.y < 844)[0];
      const to = how === 'well' ? growTarget(s) : big;
      if (to) game.drag(to.x, to.y);
    } else if (step >= nextAt) {
      const to = sortTarget(s);
      if (to && how === 'well') { assert.ok(game.press(to.x, to.y), 'nothing to tap at the basket'); nextAt = step + 24; }
      if (to && how === 'badly') {
        const other = s.entities.find((e) => /^bin-\d+$/.test(e.def) && e.id !== to.id);
        game.press(other.x, other.y); nextAt = step + 90;
      }
    }
    game.tick();
    s = game.snapshot();
    widest = Math.max(widest, s.player.w);
    if (!rewardAt && s.score > 0) rewardAt = s.t;
  }
  return { ended: s.ended, won: s.won, score: s.score, health: s.health, seconds: s.t, progress: s.objectiveProgress, rewardAt,
    grew: widest / first, crowded, told: game.told, hud: game.hud(), errors: game.errors, hash: s.semanticFingerprint };
}

if (process.env.DQ_PLAY_ONE) {
  const [name, how] = process.env.DQ_PLAY_ONE.split(',');
  process.stdout.write('\n@@' + JSON.stringify(await play(name, how)));
  process.exit(0);
}

function run(name, how, more = {}) {
  const { NODE_TEST_CONTEXT, ...env } = process.env;
  const out = spawnSync(process.execPath, [self], { env: { ...env, ...more, DQ_PLAY_ONE: `${name},${how}` }, encoding: 'utf8', timeout: 60000 });
  const at = out.stdout.lastIndexOf('\n@@');
  assert.ok(at >= 0, out.stderr || out.stdout);
  return JSON.parse(out.stdout.slice(at + 3));
}

for (const name of ['dash', 'munch', 'bakery']) {
  test(`${name} is won by playing well and lost by playing badly`, () => {
    const well = run(name, 'well');
    assert.deepEqual(well.errors, []);
    assert.equal(well.won, true, JSON.stringify(well));
    // Whoever sorts at once, as this player does, never waits for the next thing.
    assert.ok(well.seconds > (name === 'bakery' ? 4 : 6) && well.seconds < 90, `took ${well.seconds}s`);
    assert.ok(well.rewardAt > 0 && well.rewardAt < 8, `first reward after ${well.rewardAt}s`);
    assert.ok(well.told.length >= 3, `told only ${JSON.stringify(well.told)}`);
    const badly = run(name, 'badly');
    assert.deepEqual(badly.errors, []);
    assert.ok(badly.ended && !badly.won, JSON.stringify(badly));
  });
}

test('the hero of an eat-and-grow game really gets bigger', () => {
  const r = run('munch', 'well');
  assert.ok(Math.abs(r.grew - 1.95) < 0.01, `grew ${r.grew} times`);
  assert.ok(r.told.some((line) => line.startsWith('Big enough to eat the crabs')), JSON.stringify(r.told));
});

test('a runner always has a lane free of trouble', () => {
  for (const seed of ['7', '21', '1234']) {
    const r = run('dash', 'well', { DQ_PLAY_SEED: seed });
    assert.equal(r.crowded, 0);
    assert.equal(r.won, true, `seed ${seed}: ${JSON.stringify(r)}`);
  }
});

test('the same touches play the same game', () => {
  for (const name of ['dash', 'munch', 'bakery']) {
    const [a, b] = [run(name, 'well'), run(name, 'well')];
    assert.equal(a.hash, b.hash);
    assert.equal(a.seconds, b.seconds);
  }
});
