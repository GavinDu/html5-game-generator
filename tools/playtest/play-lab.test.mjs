// The play lab must notice what is wrong with a game, and say nothing where
// nothing is. The measures are pure, so most of this needs no game; the last
// tests play a shipped example.
import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import { build, longestDry, score, variety, WEIGHTS } from './play-measures.mjs';
import { CAST, labAll, pick, random, steer } from './play-lab.mjs';

const good = {
  errors: 0, wins: { good: 1, typical: 0.75, beginner: 0.3, greedy: 0, timid: 0.5, idle: 0 },
  reach: { good: 1, typical: 0.95, beginner: 0.7, greedy: 0.4, timid: 0.8, idle: 0.2 },
  seconds: 36, declared: 38, firstGain: 1.5, dry: 3, quiet: 0.02, skillGap: 0.5, boldness: 0.8, greedCost: 2.2,
  variety: 0.95, load: [0.6, 0.9, 1.3], trouble: [0.1, 0.4, 0.6],
};
const game = { metadata: { tags: ['mechanic:dodge'] }, experience: { failure: { mode: 'health' }, objective: { kind: 'collect', target: 20 } } };
const worse = (change) => score({ ...good, ...change }, game);

test('a good game gets full marks and nothing is said about it', () => {
  const s = score(good, game);
  assert.equal(s.score, 100);
  assert.deepEqual(s.notes, []);
  assert.deepEqual(Object.keys(s.parts).sort(), Object.keys(WEIGHTS).sort());
});

test('every fault lowers its own part, the whole score, and is put in words', () => {
  for (const [part, change, words] of [
    ['fair', { wins: { ...good.wins, typical: 0 }, reach: { ...good.reach, beginner: 0.1 } }, /too hard/],
    ['needs_you', { reach: { ...good.reach, idle: 0.9 } }, /never touches the screen/],
    ['skill', { skillGap: 0.02 }, /hardly pays/],
    ['choice', { greedCost: 0 }, /no risk to weigh/],
    ['choice', { boldness: 0 }, /keeping away from trouble/],
    ['build', { load: [1, 1, 1], trouble: [0.3, 0.3, 0.3] }, /does not build up/],
    ['variety', { variety: 0.2 }, /repeats itself/],
    ['length', { seconds: 9 }, /over after 9 s/],
    ['length', { seconds: 110 }, /longer than meant/],
    ['flow', { quiet: 0.6 }, /empty stretches/],
  ]) {
    const s = worse(change);
    assert.ok(s.parts[part].score < 50, `${part}: ${s.parts[part].score}`);
    assert.ok(s.score < 100);
    assert.equal(s.notes.length, 1, `${part}: ${s.notes}`);
    assert.match(s.notes[0], words);
    for (const [id, p] of Object.entries(s.parts)) if (id !== part) assert.equal(p.score, 100, `${part} also lowered ${id}`);
  }
});

test('nothing makes up for a game that breaks, cannot be won or wins itself', () => {
  assert.equal(worse({ errors: 1 }).score, 0);
  assert.ok(worse({ wins: { ...good.wins, good: 0 } }).score <= 40);
  assert.ok(worse({ wins: { ...good.wins, idle: 1 } }).score <= 55);
});

test('a part that does not apply is left out, not counted as good', () => {
  const journey = score(good, { ...game, metadata: { tags: ['genre:adventure', 'mechanic:quest'] } });
  assert.deepEqual(['choice', 'build', 'variety'].filter((id) => id in journey.parts), []);
  const harmless = score(good, { ...game, experience: { ...game.experience, failure: { mode: 'none' } } });
  assert.equal(harmless.parts.choice.score, 0);
});

test('variety is the share of arrivals not seen before in that order', () => {
  const at = (xs) => xs.map((x, t) => ({ t, x, bad: false, w: 44 }));
  assert.equal(variety(at([0.1, 0.5, 0.9, 0.3, 0.7, 0.1, 0.9])), 1);
  assert.ok(variety(at(Array.from({ length: 30 }, (_, i) => (i % 2 ? 0.1 : 0.9)))) < 0.1);
});

test('build reads the thirds of a round, dry its longest wait', () => {
  const arrivals = [1, 4, 11, 13, 15, 21, 22, 23, 25, 27].map((t, i) => ({ t, x: 0.5, bad: i % 2 === 1, w: 44 }));
  assert.deepEqual(build({ seconds: 30, arrivals }).load, [0.2, 0.3, 0.5]);
  assert.equal(longestDry({ seconds: 20, gains: [{ t: 2 }, { t: 5 }, { t: 14 }] }), 9);
});

const thing = (id, kind, x, y, w = 44) => ({ id, def: id, kind, x, y, w, h: w, visible: true });
test('a sliding player goes for what is good and gets out of the way of what is not', () => {
  const who = { want: 1, fear: 1.6 };
  const frame = (y, kind, x) => ({ player: { x: 195, y: 700, w: 80 }, world: { w: 390, h: 844 }, entities: [thing('a', kind, x, y)] });
  const to = (kind, x) => steer(frame(560, kind, x), frame(540, kind, x), 0.1, who);
  assert.ok(Math.abs(to('pickup', 330) - 330) < 70);
  assert.ok(Math.abs(to('obstacle', 195) - 195) > 60);
});

test('a careful finger leaves what trouble is in front of, a greedy one does not', () => {
  const now = { world: { w: 390, h: 844 }, entities: [thing('good', 'pickup', 100, 300, 64), thing('bad', 'obstacle', 110, 310, 68), thing('far', 'pickup', 300, 200, 64)] };
  assert.equal(pick(now, { want: 1, fear: 1 }, random(1)).id, 'far');
  assert.equal(pick(now, { want: 1, fear: 0 }, random(1)).id, 'bad');
});

const example = async (name) => JSON.parse(await readFile(new URL(`../../internal/recipe/testdata/${name}.ir.json`, import.meta.url), 'utf8'));
// The player keeps timers for as long as its process lives, so games are
// played in processes of their own, as the lab itself does.
const play = async (names, cast) => labAll(await Promise.all(names.map(async (id) => ({ id, ir: await example(id) }))), { cast });

test('a shipped game is played to the end, the same way every time', async () => {
  const [a, b] = await play(['dash', 'dash'], [['good', 1], ['typical', 1], ['idle', 1]]);
  assert.deepEqual(a, b);
  assert.equal(a.measures.errors, 0);
  assert.deepEqual([a.measures.wins.good, a.measures.wins.idle], [1, 0]);
});

test('a report has every part and names the way to play', async () => {
  const [report, broken] = await labAll([{ id: 'bubbles', ir: await example('bubbles') }, { id: 'none', ir: {} }], { cast: CAST.filter(([, n]) => n === 1) });
  assert.equal(report.mechanic, 'pop');
  assert.ok(report.score > 0 && report.score <= 100);
  assert.equal(report.measures.runs, 6);
  assert.ok(broken.error, 'a game that cannot be played says so');
});
