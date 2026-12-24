// What a player does next in a journey game (capability explore.places.v1),
// read from the probe's snapshot: go to the nearest thing to find or friend
// to help in this place, and when there is none left take a way on. `pick`
// says which way when there are two. Null while there is nothing to do.
//
// It is one self-contained function so the browser probe can run it in the
// page and the headless test can call it.
export function journeyTarget(snap, pick = 0) {
  if (!snap?.player || !snap.place || snap.place.travelling || snap.ended) return null;
  const { player, place } = snap;
  const here = snap.entities.filter((e) => (e.kind === 'pickup' || e.kind === 'trigger') &&
    e.def.startsWith(place.id + '-') && e.y > 0 && !/-(hello|bonus)$/.test(e.def));
  const far = (e) => Math.hypot(e.x - player.x, e.y - player.y);
  const ways = here.filter((e) => /-way-\d+$/.test(e.def));
  const things = here.filter((e) => !ways.includes(e)).sort((a, b) => far(a) - far(b));
  const next = things[0] || ways[Math.min(pick, ways.length - 1)];
  return next ? { id: next.def, x: next.x - place.camera.x, y: next.y - place.camera.y } : null;
}
