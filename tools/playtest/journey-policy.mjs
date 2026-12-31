// What a player does next in a journey game (capability explore.places.v1),
// read from the probe's snapshot: go to the nearest thing to find or friend
// to help in this place, and when there is none left take a way on. `pick`
// says which way when there are two. Null while there is nothing to do.
//
// `how` says who is playing. fool is how likely they are to dig where the
// map shows nothing, or to point at the wrong suspect (0 to 1, decided by
// `luck` for each thing). fear is how much they mind trouble: with some, they
// go round it or wait for it to pass. was is a snapshot from a little
// earlier, which shows where trouble is heading.
//
// It is one self-contained function so the browser probe can run it in the
// page and the headless test can call it.
export function journeyTarget(snap, pick = 0, how = {}) {
  if (!snap?.player || !snap.place || snap.place.travelling || snap.ended) return null;
  const { player, place } = snap;
  const { fool = 0, luck = () => 1, fear = 0, was = null, area = null } = how;
  const wrong = /-(decoy|suspect)-\d+$/;
  const carrying = snap.entities.some((e) => e.visible && /-riding-\d+$/.test(e.def));
  const here = snap.entities.filter((e) => (e.kind === 'pickup' || e.kind === 'trigger') &&
    e.def.startsWith(place.id + '-') && e.y > 0 && !/-(hello|bonus)$/.test(e.def) &&
    (carrying ? /-home$/.test(e.def) : !/-home$/.test(e.def)) && (!wrong.test(e.def) || luck(e.def) < fool));
  const far = (e) => Math.hypot(e.x - player.x, e.y - player.y);
  const ways = here.filter((e) => /-way-\d+$/.test(e.def));
  const things = here.filter((e) => !ways.includes(e)).sort((a, b) => far(a) - far(b));
  let next = things[0] || ways[Math.min(pick, ways.length - 1)];
  const screen = (x, y, id) => ({ id, x: x - place.camera.x, y: y - place.camera.y });
  const about = (e) => e.y > 0 && Math.abs(e.x - player.x) < 420 && Math.abs(e.y - player.y) < 620;
  const trouble = snap.entities.filter((e) => e.kind === 'obstacle' && about(e));
  // What they know is not it stands still, and nobody walks over it by
  // choice: they go round, to whatever is the shortest way off.
  const keepOff = fear && area ? snap.entities.filter((e) => wrong.test(e.def) && !here.includes(e) && about(e)) : [];
  let goal = next || player;
  if (keepOff.length && next) {
    const cell = 20, w = Math.ceil(area[2] / cell), h = Math.ceil(area[3] / cell);
    const at = (e) => Math.min(w - 1, Math.max(0, Math.floor((e.x - area[0]) / cell))) + w * Math.min(h - 1, Math.max(0, Math.floor((e.y - area[1]) / cell)));
    const middle = (i) => ({ x: area[0] + ((i % w) + 0.5) * cell, y: area[1] + (Math.floor(i / w) + 0.5) * cell });
    const shut = Array.from({ length: w * h }, (_, i) => {
      const p = middle(i);
      return keepOff.some((e) => Math.hypot(e.x - p.x, e.y - p.y) < (e.w + player.w) / 2 + 6);
    });
    const from = new Int32Array(w * h).fill(-1), start = at(player), steps = [start];
    from[start] = start;
    for (let k = 0; k < steps.length; k++) {
      const i = steps[k], x = i % w;
      for (const [dx, dy] of [[1, 0], [-1, 0], [0, 1], [0, -1], [1, 1], [-1, 1], [1, -1], [-1, -1]]) {
        const j = i + dx + dy * w;
        if (x + dx < 0 || x + dx >= w || j < 0 || j >= w * h || from[j] >= 0 || (shut[j] && !shut[i])) continue;
        from[j] = i;
        steps.push(j);
      }
    }
    // Close to the thing is close enough: its own cell may be shut.
    const targets = things.length ? things : [next];
    const reached = steps.find((i) => targets.some((e) => { const p = middle(i); return Math.hypot(e.x - p.x, e.y - p.y) < (e.w + player.w) / 2 - 8; }));
    if (reached !== undefined && reached !== start) {
      const p = middle(reached);
      next = [...targets].sort((a, b) => Math.hypot(a.x - p.x, a.y - p.y) - Math.hypot(b.x - p.x, b.y - p.y))[0];
      const way = [reached];
      while (from[way[0]] !== start) way.unshift(from[way[0]]);
      goal = way.length > 4 ? middle(way[3]) : next;
    }
  }
  const round = goal !== next && next;
  if (!fear || !trouble.length) return next ? screen(goal.x, goal.y, next.def) : null;

  // Look at every way to go, and at standing still, half a second ahead.
  const before = new Map((was?.entities || []).map((e) => [e.id, e]));
  const dt = was ? Math.max(0.05, snap.t - was.t) : 0;
  const moving = trouble.map((e) => {
    const b = before.get(e.id);
    const still = !b || Math.hypot(e.x - b.x, e.y - b.y) > 160;
    return { e, vx: still ? 0 : (e.x - b.x) / dt, vy: still ? 0 : (e.y - b.y) / dt, reach: (e.w + player.w) / 2 };
  });
  const speed = 230;
  let best = null, most = -Infinity;
  for (let k = 0; k <= 16; k++) {
    const a = (k / 16) * Math.PI * 2, go = k < 16 ? 1 : 0;
    let value = 0;
    for (const t of [0.12, 0.3, 0.5, 0.75]) {
      let x = player.x + Math.cos(a) * speed * t * go, y = player.y + Math.sin(a) * speed * t * go;
      if (area) {
        x = Math.min(area[0] + area[2] - player.w / 2, Math.max(area[0] + player.w / 2, x));
        y = Math.min(area[1] + area[3] - player.h / 2, Math.max(area[1] + player.h / 2, y));
      }
      value -= Math.hypot(goal.x - x, goal.y - y) / 260;
      for (const m of moving) {
        const gap = Math.hypot(m.e.x + m.vx * t - x, m.e.y + m.vy * t - y) - m.reach;
        if (gap < 6) value -= fear * 5 / (0.6 + t);
        else if (gap < 46) value -= fear * (46 - gap) / 46;
      }
    }
    if (value > most + 1e-9) { most = value; best = { x: player.x + Math.cos(a) * 90 * go, y: player.y + Math.sin(a) * 90 * go, go }; }
  }
  // Close by, and with nothing in between, a finger goes right to it.
  if (next && !round && far(next) < 90 && best.go && (next.x - player.x) * (best.x - player.x) + (next.y - player.y) * (best.y - player.y) > 0) return screen(next.x, next.y, next.def);
  return next || trouble.length ? screen(best.x, best.y, next?.def || '') : null;
}
