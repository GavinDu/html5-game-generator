import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { renderResolution, pictureSize, coverScreen, sideRoom, sharpnessBudget, largestShown, pixelsToKeep } from '../../internal/api/web/runtime-picture.mjs';

const near = (a, b, by = 0.01) => assert.ok(Math.abs(a - b) <= by, `${a} is not ${b}`);
const shapeOf = ([w, h]) => w / h;

test('a game is drawn with as many pixels as the stage has on the screen', () => {
  // iPhone 12 Pro Max, largest iPad and a plain monitor.
  near(renderResolution({ width: 344.5, dpr: 3, world: 390 }), 2.65);
  near(renderResolution({ width: 554, dpr: 2, world: 390 }), 2.84);
  near(renderResolution({ width: 390, dpr: 1, world: 390 }), 1);
  // Never more than three, never fewer than one, one on a slow device.
  assert.equal(renderResolution({ width: 900, dpr: 3, world: 390 }), 3);
  assert.equal(renderResolution({ width: 200, dpr: 1, world: 390 }), 1);
  assert.equal(renderResolution({ width: 390, dpr: 3, world: 390, low: true }), 1);
  assert.equal(renderResolution({ width: 390, dpr: 3, world: 390, most: 2 }), 2);
  // Nothing laid out yet.
  assert.equal(renderResolution({ width: 0, dpr: 3, world: 390 }), 2);
  assert.equal(renderResolution({ width: undefined, dpr: undefined, world: 390 }), 1);
});

test('a game gets all the pixels of the screen once it runs smoothly, and gives them back when it does not', () => {
  const play = (budget, ms, frames) => { let changes = 0; for (let i = 0; i < frames; i++) changes += budget.frame(ms); return changes; };
  const phone = sharpnessBudget();
  assert.equal(phone.most, 2);
  assert.equal(play(phone, 16.7, 44), 0);
  assert.equal(play(phone, 16.7, 1), 1);
  assert.equal(phone.most, 3);
  assert.equal(play(phone, 16.7, 6000), 0);
  // A hitch is not a slow game; a slow game goes back once and stays there.
  assert.equal(play(phone, 90, 3) + play(phone, 16.7, 600), 0);
  assert.equal(play(phone, 40, 200), 1);
  assert.equal(phone.most, 2);
  assert.equal(play(phone, 16.7, 6000), 0);
  // One that never runs smoothly is left as games always were.
  const slow = sharpnessBudget();
  assert.equal(play(slow, 30, 6000), 0);
  assert.equal(slow.most, 2);
  // Losing the screen once is enough.
  const lost = sharpnessBudget();
  play(lost, 16.7, 60);
  lost.lost();
  assert.equal(lost.most, 2);
  assert.equal(play(lost, 16.7, 6000), 0);
});

const thing = (id, assetId, size, more = {}) => ({ id, assetId, size, ...more });

test('it is known how large every picture is ever shown', () => {
  const shown = largestShown({
    rules: [{ actions: [{ type: 'scale_entity', target: 'hero', value: 1.8 }, { type: 'scale_entity', target: 'hero', value: 1 },
      { type: 'set_asset', target: 'star', assetId: 'gold' }] }],
    scenes: [{ backgroundAssetId: 'beach', layers: [{ assetId: 'clouds' }],
      entities: [thing('hero', 'cat', [80, 80]), thing('mark', 'cat', [24, 24]), thing('star', 'star', [40, 50], { render: { scale: [-1.2, 1.2] } }),
        thing('sea', 'beach', [390, 60]), thing('odd', 'fog', [90, 90], { render: { filters: [{ type: 'displacement', assetId: 'fog' }] } })],
      templates: [thing('drop', 'drop', [30, 30])] }],
  });
  near(shown.get('cat'), 80 * 1.8 * 1.25);
  near(shown.get('star'), 50 * 1.2 * 1.25);
  near(shown.get('gold'), 50 * 1.2 * 1.25);
  near(shown.get('drop'), 30 * 1.25);
  // What also fills the screen, or is more than a picture, is left alone.
  for (const id of ['beach', 'clouds', 'fog']) assert.equal(shown.has(id), false, id);
  // When a rule scales something by another name, nothing is taken for known.
  assert.equal(largestShown({ rules: [{ actions: [{ type: 'scale_entity', target: 'self', value: 3 }] }], scenes: [{ entities: [thing('a', 'a', [9, 9])] }] }).size, 0);
  assert.equal(largestShown({}).size, 0);
});

test('a picture keeps the pixels it is shown with, and never gains any', () => {
  assert.equal(pixelsToKeep(384, 80 * 1.25), 300);
  assert.equal(pixelsToKeep(384, 40), 120);
  assert.equal(pixelsToKeep(384, 40, { least: 312 }), 312);
  assert.equal(pixelsToKeep(384, 120), 384);  // near enough
  assert.equal(pixelsToKeep(128, 80), 128);
  assert.equal(pixelsToKeep(384, undefined), 384);
});

test('a character keeps its shape in a place of another shape', () => {
  for (const [picture, w, h] of [[{ w: 300, h: 170 }, 90, 90], [{ w: 100, h: 200 }, 60, 60], [{ w: 256, h: 256 }, 120, 70]]) {
    for (const kind of ['player', 'pickup', 'enemy', 'obstacle']) {
      const got = pictureSize(picture, w, h, kind);
      near(shapeOf(got), picture.w / picture.h);
      assert.ok(got[0] <= 1.25 * w + 0.01 && got[1] <= 1.25 * h + 0.01, `${got} sticks out of ${w}x${h}`);
      assert.ok(got[0] * got[1] <= w * h * 1.001);
    }
  }
});

test('a picture of its place\'s shape, a ground and a sign fill their place', () => {
  assert.deepEqual(pictureSize({ w: 384, h: 384 }, 80, 80, 'player'), [80, 80]);
  assert.deepEqual(pictureSize({ w: 384, h: 380 }, 80, 80, 'player'), [80, 80]);
  assert.deepEqual(pictureSize({ w: 64, h: 64 }, 390, 60, 'obstacle'), [390, 60]);
  assert.deepEqual(pictureSize({ w: 760, h: 300 }, 380, 230, 'decoration'), [380, 230]);
  assert.deepEqual(pictureSize({ w: 0, h: 0 }, 80, 80, 'player'), [80, 80]);
});

test('a place covers the screen in its own shape', () => {
  assert.deepEqual(coverScreen({ w: 780, h: 1688 }, 390, 844), [0, 0, 390, 844]);
  const [x, y, w, h] = coverScreen({ w: 1000, h: 1000 }, 390, 844);
  assert.deepEqual([x, y, w, h], [-227, 0, 844, 844]);
});

test('the hero keeps as much off the sides as there is of it to see', () => {
  const hero = (scale, artWidth) => ({ w: 80, def: { render: scale && { scale: [scale, scale] }, properties: artWidth && { artWidth } } });
  assert.equal(sideRoom(hero(), 390), 40);
  assert.equal(sideRoom(hero(1.28), 390), 80 * 1.28 / 2 + 12); // games made before
  assert.equal(sideRoom(hero(1.3, 0.5), 390), 40);
  assert.equal(sideRoom(hero(1.2, 0.95), 390), 80 * 1.2 * 0.95 / 2);
});

test('the player uses them', async () => {
  const runtime = await readFile(new URL('../../internal/api/web/pixi-runtime.js', import.meta.url), 'utf8');
  assert.match(runtime, /resolution: sharpResolution\(\)/);
  assert.match(runtime, /if \(sharpness\.frame\(ticker\.deltaMS\)\) fitResolution\(\)/);
  assert.match(runtime, /webglcontextlost[^]*?sharpness\.lost\(\)/);
  assert.match(runtime, /pixelsToKeep\(Math\.max\(width, height\), shownAt\.get\(id\), \{ least \}\)/);
  // Drawn from the GPU's smaller copies, every line came out soft.
  assert.doesNotMatch(runtime, /autoGenerateMipmaps = true/);
  assert.equal(runtime.match(/\[view\.width, view\.height\] = shaped\(/g).length, 2);
  assert.match(runtime, /const visualHalfWidth = sideRoom\(playerEnt, worldW\)/);
});
