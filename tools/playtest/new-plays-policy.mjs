// What a player does next in the ways to play that came from internal/ideas,
// read from the probe's snapshot. Each function is self-contained so the
// browser probe can run it in the page and the headless tests can call it.

// Eat and grow: go for the nearest thing that can be eaten, around what is
// still too big. Once a hazard is smaller than the hero it is food as well.
export function growTarget(snap) {
  if (!snap?.player || snap.ended) return null;
  const me = snap.player;
  const seen = snap.entities.filter((e) => e.visible && e.y > 30 && e.y < snap.world.h - 60);
  const big = seen.filter((e) => e.kind === 'obstacle' && e.w >= me.w);
  const food = seen.filter((e) => e.kind === 'pickup' || (e.kind === 'obstacle' && e.w < me.w));
  const far = (a, b) => Math.hypot(a.x - b.x, a.y - b.y);
  const near = (e) => (me.w + e.w) / 2 + 46;
  // Something too big is close: get away from it first.
  const close = big.filter((e) => far(e, me) < near(e)).sort((a, b) => far(a, me) - far(b, me))[0];
  if (close) {
    const d = Math.max(1, far(close, me));
    const out = { x: me.x + ((me.x - close.x) / d) * 130, y: me.y + ((me.y - close.y) / d) * 130 };
    // Against an edge, slip along it.
    if (out.x < 40 || out.x > snap.world.w - 40) out.y = me.y + (me.y > close.y ? 130 : -130);
    if (out.y < 60 || out.y > snap.world.h - 60) out.x = me.x + (me.x > close.x ? 130 : -130);
    const keep = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
    return { id: 'away', x: keep(out.x, 30, snap.world.w - 30), y: keep(out.y, 50, snap.world.h - 40) };
  }
  // On the way there, nothing too big may be near the straight line.
  const clear = (f) => big.every((b) => {
    const dx = f.x - me.x, dy = f.y - me.y;
    const t = Math.min(1, Math.max(0, ((b.x - me.x) * dx + (b.y - me.y) * dy) / Math.max(1, dx * dx + dy * dy)));
    return Math.hypot(me.x + t * dx - b.x, me.y + t * dy - b.y) > near(b);
  });
  const next = food.filter(clear).sort((a, b) => far(a, me) - far(b, me))[0];
  return next ? { id: next.id, x: next.x, y: next.y } : null;
}

// Sort it: the basket for the thing that is on its way down.
export function sortTarget(snap) {
  if (!snap || snap.ended) return null;
  const item = snap.entities.find((e) => /^item-\d+$/.test(e.def) && e.visible && e.y > 0 && e.y < snap.world.h);
  const bin = item && snap.entities.find((e) => e.def === item.def.replace('item', 'bin'));
  return bin ? { id: bin.id, x: bin.x, y: bin.y } : null;
}

// Runner: which way to change lane (-1, 0 or 1): to the lowest thing worth
// grabbing in a lane no trouble is about to reach.
export function runnerStep(snap) {
  if (!snap?.player || snap.ended) return 0;
  const lanes = [snap.world.w / 4, snap.world.w / 2, (snap.world.w * 3) / 4];
  const laneOf = (x) => lanes.reduce((best, l, i) => (Math.abs(x - l) < Math.abs(x - lanes[best]) ? i : best), 0);
  const me = laneOf(snap.player.x), y = snap.player.y;
  const danger = new Set(snap.entities.filter((e) => e.kind === 'obstacle' && e.visible && e.y > y - 250 && e.y < y + 70).map((e) => laneOf(e.x)));
  const want = snap.entities.filter((e) => e.kind === 'pickup' && e.visible && e.y > 0 && e.y < y + 20 && !danger.has(laneOf(e.x)))
    .sort((a, b) => b.y - a.y)[0];
  let to = want ? laneOf(want.x) : me;
  if (danger.has(to)) to = [me, 1, 0, 2].find((l) => !danger.has(l)) ?? me;
  const step = Math.sign(to - me);
  // Never pass through a lane with trouble in it, unless this one has it too.
  return step && danger.has(me + step) && !danger.has(me) ? 0 : step;
}
