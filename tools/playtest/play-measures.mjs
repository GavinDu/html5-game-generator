// What the play lab's runs say about a game, as numbers. Pure arithmetic on
// what happened, so every measure can be recomputed by hand and tested
// without playing.
const mean = (l) => (l.length ? l.reduce((a, b) => a + b, 0) / l.length : 0);
const clamp = (v, lo = 0, hi = 1) => Math.min(hi, Math.max(lo, v));
const round = (v, n = 3) => Math.round(v * 10 ** n) / 10 ** n;

export function measure(ir, runs) {
  const by = (name) => runs.filter((r) => r.name === name);
  const wins = (name) => mean(by(name).map((r) => (r.won ? 1 : 0)));
  // How a run went, 0 to 1.5: how far it got, and for a win how much was
  // left of the lives.
  const went = (r) => (r.won ? 1 + 0.5 * (r.lives > 0 ? clamp(r.health / r.lives) : 0.5) : r.progress);
  const pace = (r) => (r.seconds > 0 ? (r.progress * (r.target || 1)) / r.seconds : 0);
  const of = (name) => mean(by(name).map(went));
  const typical = by('typical');
  const m = { runs: runs.length };
  m.errors = runs.reduce((a, r) => a + r.errors, 0);
  m.wins = Object.fromEntries(['good', 'typical', 'beginner', 'greedy', 'timid', 'idle'].map((n) => [n, round(wins(n), 2)]));
  m.reach = Object.fromEntries(['good', 'typical', 'beginner', 'greedy', 'timid', 'idle'].map((n) => [n, round(mean(by(n).map((r) => r.progress)), 2)]));
  m.seconds = round(mean(typical.map((r) => r.seconds)), 1);
  m.declared = ir.experience?.pacing?.targetSessionSec || 0;
  m.firstGain = round(mean(typical.map((r) => r.gains[0]?.t ?? r.seconds)), 1);
  m.dry = round(mean(typical.map(longestDry)), 1);
  m.quiet = round(mean(typical.map((r) => r.quiet / Math.max(1, r.seconds))), 3);
  // Does playing well pay? By going further and keeping more lives, and
  // where nothing can be lost by getting there sooner.
  const fast = Math.max(...runs.map(pace), 1e-9);
  const skill = (name) => of(name) + 0.5 * (mean(by(name).map(pace)) / fast);
  m.skillGap = round(skill('good') - skill('beginner'), 3);
  // Is there anything to decide? Someone who weighs things up does better
  // than someone who grabs everything, and than someone who only hides.
  m.choice = round(of('typical') - Math.max(of('greedy'), of('timid')), 3);
  // How much sooner somebody who goes for things gets there than somebody
  // who only keeps out of trouble.
  m.boldness = round(mean(typical.map(pace)) / Math.max(mean(by('timid').map(pace)), 1e-9) - 1, 2);
  m.greedCost = round(mean(by('greedy').map((r) => r.hits.length)) - mean(typical.map((r) => r.hits.length)), 2);
  // What a round looks like is read off a typical player's longest one.
  const longest = [...typical].sort((a, b) => b.seconds - a.seconds)[0];
  m.variety = round(variety(longest.arrivals), 3);
  Object.assign(m, build(longest));
  return { ...score(m, ir), measures: m };
}

// What the score is made of. The weights say what a small family game needs
// most: that everybody gets somewhere in it, that it needs its player, and
// that there is something in it to get better at and to decide.
export const WEIGHTS = { fair: 20, needs_you: 15, skill: 15, choice: 15, build: 10, variety: 10, length: 8, flow: 7 };
const rise = (v, from, to) => 100 * clamp((v - from) / (to - from));

// score turns the measures into 0 to 100 and says what is weak, in words a
// designer can use. A part that does not apply to a way to play is left out,
// not counted as good. A game that cannot be won, breaks, or wins itself
// cannot make up for it elsewhere.
export function score(m, ir = {}) {
  const parts = {};
  const notes = [];
  const part = (id, value, why, note) => {
    parts[id] = { score: Math.round(value), why };
    if (value < 70 && note) notes.push(note);
  };
  const tags = ir.metadata?.tags || [];
  const journey = tags.includes('genre:adventure'), danger = (ir.experience?.failure?.mode || 'health') === 'health';
  const survive = ir.experience?.objective?.kind === 'survive';
  const pct = (v) => Math.round(v * 100) + '%';
  part('fair', 40 * m.wins.good + 30 * clamp(m.wins.typical / 0.5) + 30 * clamp(m.reach.beginner / 0.6),
    `good players win ${pct(m.wins.good)}, typical ones ${pct(m.wins.typical)}, beginners get ${pct(m.reach.beginner)} of the way`,
    m.wins.typical < 0.5 ? `It is too hard: typical players win only ${pct(m.wins.typical)} of rounds and beginners get ${pct(m.reach.beginner)} of the way. Use fewer x, and leave wider safe ways.` : 'Beginners give up early. Make the first act gentler.');
  part('needs_you', m.wins.idle > 0 ? 0 : 100 - rise(m.reach.idle, 0.3, 0.9), `somebody who never touches the screen gets ${pct(m.reach.idle)} of the way`,
    `Somebody who never touches the screen gets ${pct(m.reach.idle)} of the way. Put fewer things in the middle, and trouble there instead.`);
  part('skill', rise(m.skillGap, 0.05, 0.4), `good players do ${m.skillGap} better than beginners`,
    'Playing well hardly pays. Ask for quicker moves from side to side, and put big ones where only a good player gets them.');
  if (!journey) {
    part('choice', danger ? 100 * Math.sqrt(clamp(m.greedCost / 2) * clamp(m.boldness / 0.6)) : 0,
      danger ? `grabbing everything costs ${m.greedCost} more lives, and going for things is ${pct(m.boldness)} quicker than hiding` : 'nothing can be lost, so nothing is a risk',
      !danger || survive ? null : m.greedCost < 1 ? 'There is no risk to weigh: grabbing everything costs nothing. Put x next to the best things.' : 'Only keeping away from trouble works as well as playing. Put what there is to get off the safe way.');
    const load = m.load[2] - m.load[0], trouble = m.trouble[2] - m.trouble[0];
    part('build', 50 * clamp(load / Math.max(0.25 * m.load[0], 0.05)) + 50 * (danger ? clamp(trouble / Math.max(0.5 * m.trouble[0], 0.1)) : clamp(load / Math.max(0.25 * m.load[0], 0.05))),
      `things a second go from ${m.load[0]} to ${m.load[2]}, trouble from ${m.trouble[0]} to ${m.trouble[2]}`,
      'It does not build up. Make the last act clearly fuller and faster than the first.');
    if (!tags.includes('mechanic:sort')) {
      part('variety', rise(m.variety, 0.3, 0.9), `${pct(m.variety)} of what comes down is new`,
        'It repeats itself. Change sides and shapes more from row to row, and do not use a row twice.');
    }
  }
  const ratio = m.declared ? m.seconds / m.declared : 1;
  part('length', Math.min(rise(ratio, 0.3, 0.7), 100 - rise(ratio, 1.6, 2.6), rise(m.seconds, 6, 15)), `a round takes ${m.seconds} s where the game says ${m.declared} s`,
    ratio < 1 ? `A round is over after ${m.seconds} s. Spread the things to get out more.` : `A round takes ${m.seconds} s, longer than meant. Give a little more to get.`);
  part('flow', Math.min(survive ? 100 : 100 - rise(m.firstGain, 5, 12), survive ? 100 : 100 - rise(m.dry, 7, 15), 100 - rise(m.quiet, 0.12, 0.5)),
    `the first good thing after ${m.firstGain} s, the longest wait ${m.dry} s, an empty screen ${pct(m.quiet)} of the time`, 'There are long empty stretches. Fill them or shorten them.');
  let sum = 0, weight = 0;
  for (const [id, p] of Object.entries(parts)) { sum += p.score * WEIGHTS[id]; weight += WEIGHTS[id]; }
  let total = sum / weight;
  if (m.errors > 0) { total = 0; notes.unshift('The game broke while it was played.'); }
  if (m.wins.good === 0) total = Math.min(total, 40);
  if (m.wins.idle > 0) total = Math.min(total, 55);
  return { score: Math.round(total * 10) / 10, parts, notes };
}

// The longest wait for the next good thing.
export function longestDry(run) {
  let last = 0, most = 0;
  for (const g of [...run.gains, { t: run.seconds }]) { most = Math.max(most, g.t - last); last = g.t; }
  return most;
}

// variety is how much of what comes down is new: the share of arrivals that,
// with the two before them, make a run of three (what each is, how big, which
// fifth of the screen) not seen before in this round. A round that goes over
// the same few things again scores low however long it is.
export function variety(arrivals) {
  const small = Math.min(...arrivals.filter((a) => !a.bad).map((a) => a.w), Infinity);
  const sign = (a) => (a.bad ? 'x' : a.w > small * 1.3 ? 'O' : 'o') + Math.min(4, Math.floor(a.x * 5));
  if (arrivals.length < 6) return 0;
  const seen = new Set();
  let fresh = 0;
  for (let i = 2; i < arrivals.length; i++) {
    const run = [i - 2, i - 1, i].map((j) => sign(arrivals[j])).join();
    if (!seen.has(run)) { seen.add(run); fresh++; }
  }
  return fresh / (arrivals.length - 2);
}

// build compares the start of a run with its end: what comes down each
// second, and how much of it is trouble.
export function build(run) {
  const third = run.seconds / 3 || 1;
  // What is on the screen when play starts did not come down.
  const came = run.arrivals.filter((a) => a.t > 0.5);
  const rate = (k, bad) => came.filter((a) => a.t >= k * third && a.t < (k + 1) * third && (!bad || a.bad)).length / third;
  return { load: [0, 1, 2].map((k) => round(rate(k, false), 2)), trouble: [0, 1, 2].map((k) => round(rate(k, true), 2)) };
}
