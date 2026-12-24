import test from 'node:test';
import assert from 'node:assert/strict';
import { createJourney, PLACES_CAPABILITY, TRAVEL_SECONDS } from '../../internal/api/web/runtime-places.mjs';

const view = { w: 390, h: 844 };
const hero = { x: 60, y: 500, w: 80, h: 80 };
const places = [
  { id: 'deck', step: 1, bounds: [0, 0, 390, 844], area: [10, 400, 370, 430], entry: [60, 500] },
  { id: 'reef', step: 2, bounds: [0, 844, 390, 844], entry: [195, 1050] },
];
const ir = (over = {}) => ({ irVersion: '1.2', capabilities: [PLACES_CAPABILITY],
  experience: { controls: { scheme: 'drag_free', moveSpeed: 240 } }, ...over });

test('games without the capability keep their own movement and camera', () => {
  assert.equal(createJourney({ irVersion: '1.2', capabilities: [] }, {}, view), null);
  assert.throws(() => createJourney({ irVersion: '1.2', capabilities: [] }, { places }, view), /require the explore\.places\.v1/);
});

test('a malformed journey is refused before the scene is built', () => {
  assert.throws(() => createJourney(ir(), { places: [] }, view));
  assert.throws(() => createJourney(ir({ irVersion: '1.1' }), { places }, view));
  assert.throws(() => createJourney(ir({ experience: { controls: { scheme: 'drag_x', moveSpeed: 240 } } }), { places }, view));
  assert.throws(() => createJourney(ir({ experience: { controls: { scheme: 'drag_free', moveSpeed: 5000 } } }), { places }, view));
  assert.throws(() => createJourney(ir(), { places: [places[0], places[0]] }, view), /invalid place/);
  assert.throws(() => createJourney(ir(), { places: [{ ...places[0], entry: [1] }] }, view), /invalid place/);
});

test('the hero walks at the set speed, faces where it goes and stops there', () => {
  const j = createJourney(ir(), { places }, view);
  let at = { ...hero };
  let steps = 0;
  while ((at.x !== 180 || at.y !== 500) && steps < 200) { Object.assign(at, j.walk(at, { x: 180, y: 500 }, 1 / 60)); steps++; }
  assert.equal(steps, 30);
  assert.equal(j.facing, 1);
  j.walk(at, { x: 20, y: 500 }, 1 / 60);
  assert.equal(j.facing, -1);
  assert.deepEqual(j.hold({ x: -500, y: 9000 }, hero), { x: 50, y: 790 });
});

test('entering a place moves the hero, glides the camera and reads touches there', () => {
  const j = createJourney(ir(), { places }, view);
  assert.equal(j.enter('moon', hero, 5), null);
  assert.equal(j.place.id, 'deck');
  const at = j.enter('reef', hero, 5);
  assert.deepEqual(at, { x: 195, y: 1050 });
  const there = { ...hero, ...at };
  assert.deepEqual(j.camera(there, 5), { x: 0, y: 0 });
  const half = j.camera(there, 5 + TRAVEL_SECONDS / 2).y;
  assert.ok(half > 400 && half < 444, String(half));
  assert.deepEqual(j.camera(there, 5 + TRAVEL_SECONDS), { x: 0, y: 844 });
  assert.equal(j.travelling(5.5), true);
  assert.equal(j.travelling(5 + TRAVEL_SECONDS), false);
  assert.deepEqual(j.toWorld({ x: 100, y: 200 }, there), { x: 100, y: 1044 });
  assert.equal(j.steps, 2);
});
