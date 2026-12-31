#!/usr/bin/env node
// The play lab: plays a game many times in the shipped player, without a
// browser, as people who play differently, and measures what playing it is
// like. It answers what a boot check cannot: can somebody new enjoy it, does
// playing well pay, is there anything to decide, does it build up, does it
// repeat itself.
//
//   node play-lab.mjs game-ir.json [more.json ...]   one JSON report a line
//   node play-lab.mjs --stdin                        {"games":[{"id","ir"}],"seed":0}
//
// It sees positions, never pictures: looks, sound and story stay with the
// reviewers (docs/ai-playtest-and-scoring.md). It is deterministic: players
// are seeded, so a game always gets the same report.
import { readFile } from 'node:fs/promises';
import { fork } from 'node:child_process';
import { availableParallelism } from 'node:os';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { openGame } from './headless-player.mjs';
import { journeyTarget } from './journey-policy.mjs';
import { growTarget, runnerStep, sortTarget } from './new-plays-policy.mjs';
import { measure } from './play-measures.mjs';

const HZ = 60;
const LOOK = 3; // frames between looks at the game

// Who plays. see and act are in frames: how old what they react to is, and
// how often they decide. aim is how far off a finger lands, lapse how often
// they do nothing at all. want and fear weigh getting things against
// staying out of trouble, and fool is how often they misremember a clue.
export const PLAYERS = {
  good: { see: 9, act: 6, aim: 4, lapse: 0, want: 1, fear: 1.6 },
  typical: { see: 18, act: 15, aim: 14, lapse: 0.05, want: 1, fear: 1.4, fool: 0.1 },
  beginner: { see: 33, act: 30, aim: 30, lapse: 0.2, want: 1, fear: 0.7, fool: 0.35 },
  greedy: { see: 18, act: 15, aim: 14, lapse: 0.05, want: 1, fear: 0, fool: 0.6 },
  timid: { see: 18, act: 15, aim: 14, lapse: 0.05, want: 0, fear: 2 },
  idle: null,
};
export const CAST = [['good', 1], ['good', 2], ['good', 3], ['typical', 1], ['typical', 2], ['typical', 3], ['typical', 4],
  ['beginner', 1], ['beginner', 2], ['beginner', 3], ['greedy', 1], ['greedy', 2], ['timid', 1], ['timid', 2], ['idle', 1]];

export function random(seed) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = Math.imul(a ^ (a >>> 15), 1 | a);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

// steer picks where along the bottom a sliding hero should be: under what is
// worth getting soonest, clear of what is about to land there.
export function steer(now, before, dt, who) {
  const me = now.player;
  const was = new Map(before.entities.map((e) => [e.id, e]));
  const coming = [];
  for (const e of now.entities) {
    if (!e.visible || (e.kind !== 'pickup' && e.kind !== 'obstacle')) continue;
    const b = was.get(e.id);
    const v = b && dt > 0 ? (e.y - b.y) / dt : 0;
    const t = v > 5 ? (me.y - e.y) / v : Infinity;
    if (t > -0.3 && t < 2.6 && e.y > -10) coming.push({ t: Math.max(t, 0), x: e.x, bad: e.kind === 'obstacle', w: e.w, reach: (me.w + e.w) / 2 });
  }
  let best = me.x, most = -Infinity;
  for (let x = 40; x <= now.world.w - 40; x += 10) {
    let value = -Math.abs(x - me.x) / 900;
    for (const c of coming) {
      const off = Math.abs(x - c.x);
      if (!c.bad && off < c.reach - 8) value += (who.want * (c.w / 44)) / (0.5 + c.t);
      if (c.bad && off < c.reach + 8) value -= (who.fear * 4) / (0.4 + c.t);
      // On the way there something would be met.
      if (c.bad && c.t < 0.3 && (c.x - me.x) * (x - c.x) > 0) value -= who.fear * 8;
    }
    if (value > most + 1e-9) { most = value; best = x; }
  }
  return best;
}

// pick is the thing a tapping player goes for next.
export function pick(now, who, rng) {
  const seen = now.entities.filter((e) => e.visible && e.y > 24 && e.y < now.world.h - 24);
  const good = seen.filter((e) => e.kind === 'pickup').sort((a, b) => b.y - a.y);
  const bad = seen.filter((e) => e.kind === 'obstacle');
  const safe = good.filter((g) => bad.every((b) => Math.hypot(b.x - g.x, b.y - g.y) > (b.w + g.w) * 0.5));
  // Without fear a finger goes for whatever moves lowest.
  if (who.fear === 0) return [...good, ...bad].sort((a, b) => b.y - a.y)[0] || null;
  if (who.want < 0.5) return rng() < 0.35 ? safe[0] || null : null;
  return safe[0] || good[0] || null;
}

// playOnce plays one game as one player and keeps what happened.
// Nobody plays for ever: a round is given three times what the game says it
// takes, and at least a minute.
export async function playOnce(ir, name, seed, { seconds = Math.min(150, Math.max(60, 3 * (ir.experience?.pacing?.targetSessionSec || 40))) } = {}) {
  const who = PLAYERS[name];
  const rng = random(seed * 7919 + name.length * 104729);
  const game = await openGame(ir, { seed: 1000 + seed });
  const scheme = ir.experience?.controls?.scheme || 'drag_x';
  let s = game.snapshot();
  const start = s;
  const seen = [s];
  const run = { name, seed, gains: [], hits: [], arrivals: [], quiet: 0, lives: start.health };
  const met = new Map();
  let finger = null, goal = null, nextAct = 0;
  // What somebody makes of a thing they are not sure about stays the same.
  const guesses = new Map();
  const guess = (id) => { if (!guesses.has(id)) guesses.set(id, rng()); return guesses.get(id); };
  const limit = seconds * HZ;
  let frame = 0;
  for (; frame < limit && !s.ended && !s.failed; frame++) {
    if (who && frame >= nextAct && frame % LOOK === 0) {
      nextAct = frame + who.act;
      const at = Math.max(0, seen.length - 1 - Math.round(who.see / LOOK));
      const old = seen[at], older = seen[Math.max(0, at - 4)];
      const off = () => (rng() + rng() - 1) * who.aim;
      if (rng() >= who.lapse && old.player) {
        if (scheme === 'lane_tap') {
          const view = who.fear === 0 ? { ...old, entities: old.entities.filter((e) => e.kind !== 'obstacle') }
            : who.want < 0.5 ? { ...old, entities: old.entities.filter((e) => e.kind !== 'pickup') } : old;
          const dir = runnerStep({ ...view, player: s.player });
          if (dir) game.tap(dir < 0 ? 60 : 330, 700);
        } else if (scheme === 'tap_target') {
          const basket = ir.metadata?.tags?.includes('mechanic:sort');
          let to = basket ? sortTarget(old) : pick(old, who, rng);
          if (basket && who.fear === 0) to = old.entities.filter((e) => /^bin-\d+$/.test(e.def))[Math.floor(rng() * 3)] || null;
          if (basket && who.want < 0.5 && rng() < 0.6) to = null;
          // One tap for each thing to sort, then wait to see the next.
          // To aim at the next thing and hit it takes longer than to steer.
          nextAct = frame + who.act * (who.act < 10 ? 3 : 2);
          if (basket && to) nextAct = frame + who.act + who.see + LOOK;
          if (to) {
            const now = s.entities.find((e) => e.id === to.id);
            // Eyes follow a moving thing; the finger is a little behind it.
            const y = now ? to.y + (now.y - to.y) * 0.85 : to.y;
            game.press(to.x + off(), y + off());
          }
        } else if (s.place) {
          // The kinds of adventure where trouble is a part of the play need
          // somebody who looks out for it.
          const minds = ir.metadata?.tags?.some((t) => t.startsWith('adventure:'));
          goal = journeyTarget(minds ? { ...old, player: s.player, place: s.place, t: old.t } : old, seed % 2, minds ? {
            fear: who.fear, was: older, luck: guess, fool: who.fool ?? 0,
            area: ir.scenes[0].places.find((p) => p.id === s.place.id)?.area } : {});
          if (goal) game.drag(goal.x + off(), goal.y + off());
        } else if (scheme === 'drag_free') {
          const view = who.fear === 0 ? { ...old, entities: old.entities.filter((e) => e.kind !== 'obstacle') } : old;
          goal = who.want < 0.5 && rng() < 0.7 ? null : growTarget(view);
          if (goal) goal = { x: goal.x + off(), y: goal.y + off() };
        } else {
          goal = { x: steer(old, older, old.t - older.t, who) + off(), y: s.player.y };
        }
      }
    }
    if (goal && !s.place && scheme !== 'lane_tap' && scheme !== 'tap_target') {
      // A finger crosses the screen in about a third of a second.
      finger ??= { x: s.player.x, y: s.player.y };
      const dx = goal.x - finger.x, dy = goal.y - finger.y, d = Math.hypot(dx, dy), step = Math.min(d, 1100 / HZ);
      if (d > 0.5) { finger.x += (dx / d) * step; finger.y += (dy / d) * step; }
      game.drag(finger.x, finger.y);
    }
    game.tick();
    if (frame % LOOK) continue;
    const next = game.snapshot();
    if (next.objectiveProgress > s.objectiveProgress || (next.score > s.score && next.objectiveProgress === s.objectiveProgress)) {
      run.gains.push({ t: next.t, n: Math.max(1, next.objectiveProgress - s.objectiveProgress), x: next.player?.x });
    }
    if (next.health < s.health) run.hits.push({ t: next.t });
    let busy = false;
    for (const e of next.entities) {
      if (e.kind !== 'pickup' && e.kind !== 'obstacle' && e.kind !== 'trigger') continue;
      const inside = e.visible && e.y > 0 && e.y < next.world.h && e.x > -20;
      if (inside) busy = true;
      if (inside && !met.get(e.id)) run.arrivals.push({ t: next.t, x: e.x / next.world.w, bad: e.kind === 'obstacle', w: e.w });
      met.set(e.id, inside);
    }
    if (!busy) run.quiet += (next.t - s.t);
    s = next;
    seen.push(s);
    if (seen.length > 40) seen.shift();
  }
  game.release();
  s = game.snapshot();
  const target = ir.experience?.objective?.kind === 'survive' ? 0 : ir.experience?.objective?.target || 0;
  return { ...run, won: s.won, ended: s.ended, seconds: s.t, health: s.health, score: s.score, target,
    progress: target ? Math.min(1, s.objectiveProgress / target) : Math.min(1, s.t / (ir.experience?.objective?.target || 60)),
    told: game.told.length, errors: (game.errors || []).length };
}

export async function lab(ir, cast = CAST) {
  const runs = [];
  for (const [name, seed] of cast) runs.push(await playOnce(ir, name, seed));
  return { game: ir.game?.id, mechanic: (ir.metadata?.tags || []).find((t) => t.startsWith('mechanic:'))?.slice(9) || '', ...measure(ir, runs) };
}

const self = fileURLToPath(import.meta.url);

// labAll gives every game a process of its own, a few at a time.
export async function labAll(games, { cast } = {}) {
  const out = new Array(games.length);
  let next = 0;
  await Promise.all(Array.from({ length: Math.min(games.length, Math.max(1, availableParallelism())) }, async () => {
    while (next < games.length) {
      const i = next++;
      out[i] = await new Promise((done) => {
        const child = fork(self, ['--child'], { stdio: ['ignore', 'ignore', 'pipe', 'ipc'] });
        let err = '', answer = null;
        const timer = setTimeout(() => child.kill('SIGKILL'), 120000);
        child.stderr.on('data', (d) => { err = (err + d).slice(-2000); });
        child.on('message', (m) => { answer = m; child.kill(); });
        child.on('exit', () => { clearTimeout(timer); done({ id: games[i].id, ...(answer || { error: err || 'the game could not be played' }) }); });
        child.send({ ir: games[i].ir, cast });
      });
    }
  }));
  return out;
}

if (process.argv[2] === '--child') {
  process.once('message', async ({ ir, cast }) => {
    try { process.send(await lab(ir, cast)); } catch (e) { process.send({ error: String(e?.message || e).slice(0, 500) }); }
  });
} else if (import.meta.url === pathToFileURL(process.argv[1] || '').href) {
  const args = process.argv.slice(2);
  let games, cast;
  if (args[0] === '--stdin') {
    let raw = '';
    for await (const chunk of process.stdin) raw += chunk;
    const asked = JSON.parse(raw);
    games = asked.games || [];
    // Another seed is other players of the same kinds.
    if (asked.seed) cast = CAST.map(([name, n]) => [name, n + asked.seed]);
  } else {
    if (!args.length) { console.error('usage: play-lab.mjs <game-ir.json> ... | --stdin'); process.exit(2); }
    games = await Promise.all(args.map(async (p) => ({ id: p, ir: JSON.parse(await readFile(p, 'utf8')) })));
  }
  for (const r of await labAll(games, { cast })) process.stdout.write(JSON.stringify(r) + '\n');
}
