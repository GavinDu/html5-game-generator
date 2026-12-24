// Journeys between places (capability explore.places.v1).
//
// One scene's world is divided into places. The camera and the hero stay
// inside the place they are in, touches are read in world space, the hero
// walks there at a set speed instead of jumping, and an enter_place action
// moves the run to another place with score, health, variables, seed and
// input trace intact. Everything that affects play is a function of fixed
// steps, so a run replays exactly; only the camera's glide between places
// is presentation.
//
// Documents without the capability get null here and keep the behavior they
// were published with.
export const PLACES_CAPABILITY = 'explore.places.v1';

// How long the camera takes from one place to the next. The hero stands
// still meanwhile, so nothing happens off screen.
export const TRAVEL_SECONDS = 0.9;

const clamp = (v, lo, hi) => Math.min(hi, Math.max(lo, v));
const box = (b) => Array.isArray(b) && b.length === 4 && b.every(Number.isFinite) && b[2] > 0 && b[3] > 0;
const point = (p) => Array.isArray(p) && p.length === 2 && p.every(Number.isFinite);

export function createJourney(ir, scene, view) {
  const declared = Array.isArray(ir?.capabilities) && ir.capabilities.includes(PLACES_CAPABILITY);
  const listed = Array.isArray(scene?.places) && scene.places.length > 0;
  if (!declared) {
    if (listed) throw new Error('places require the ' + PLACES_CAPABILITY + ' capability');
    return null;
  }
  const speed = Number(ir?.experience?.controls?.moveSpeed);
  if (ir.irVersion !== '1.2' || !listed || ir.experience?.controls?.scheme !== 'drag_free' ||
      !(speed >= 60 && speed <= 1000)) {
    throw new Error(PLACES_CAPABILITY + ' requires Game IR 1.2, places, drag_free controls and a moveSpeed');
  }
  const places = new Map();
  for (const p of scene.places) {
    if (typeof p?.id !== 'string' || places.has(p.id) || !box(p.bounds) || !point(p.entry) ||
        (p.area !== undefined && !box(p.area))) {
      throw new Error('invalid place in ' + PLACES_CAPABILITY + ' scene');
    }
    places.set(p.id, p);
  }
  let place = scene.places[0];
  let from = null;           // camera position the glide starts from
  let leftAt = -Infinity;    // elapsed seconds when the last glide began
  let facing = 1;

  // Where the camera rests in the current place for a hero at (x, y).
  const rest = (x, y) => {
    const [bx, by, bw, bh] = place.bounds;
    return {
      x: clamp(x - view.w / 2, bx, Math.max(bx, bx + bw - view.w)),
      y: clamp(y - view.h / 2, by, Math.max(by, by + bh - view.h)),
    };
  };
  return {
    get place() { return place; },
    get facing() { return facing; },
    steps: Math.max(...scene.places.map((p) => Number(p.step) || 1)),
    travelling: (elapsed) => elapsed < leftAt + TRAVEL_SECONDS,
    // A touch on the screen, as a point in the world.
    toWorld(point, hero) {
      const cam = rest(hero.x, hero.y);
      return { x: point.x + cam.x, y: point.y + cam.y };
    },
    // Keeps a target inside the part of the place the hero may walk in.
    hold(target, hero) {
      const [ax, ay, aw, ah] = place.area || place.bounds;
      return {
        x: clamp(target.x, ax + hero.w / 2, Math.max(ax + hero.w / 2, ax + aw - hero.w / 2)),
        y: clamp(target.y, ay + hero.h / 2, Math.max(ay + hero.h / 2, ay + ah - hero.h / 2)),
      };
    },
    // One fixed step of walking toward the target.
    walk(hero, target, dt) {
      const dx = target.x - hero.x, dy = target.y - hero.y;
      const far = Math.hypot(dx, dy), step = speed * dt;
      if (Math.abs(dx) > 2) facing = dx < 0 ? -1 : 1;
      if (far <= step) return { x: target.x, y: target.y };
      return { x: hero.x + (dx / far) * step, y: hero.y + (dy / far) * step };
    },
    // Moves the run to another place; returns where the hero arrives, or
    // null when there is no such place.
    enter(id, hero, elapsed) {
      const next = places.get(id);
      if (!next) return null;
      from = rest(hero.x, hero.y);
      leftAt = elapsed;
      place = next;
      return { x: next.entry[0], y: next.entry[1] };
    },
    camera(hero, elapsed) {
      const to = rest(hero.x, hero.y);
      const t = clamp((elapsed - leftAt) / TRAVEL_SECONDS, 0, 1);
      if (!from || t >= 1) return to;
      const e = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2;
      return { x: from.x + (to.x - from.x) * e, y: from.y + (to.y - from.y) * e };
    },
  };
}
