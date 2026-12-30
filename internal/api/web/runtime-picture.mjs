// How pictures meet the screen: how many pixels the game is drawn with, and
// how a picture sits in the place a game gives it. Everything here is
// arithmetic on numbers, so it is tested without a browser, and none of it
// touches play.

/**
 * How many pixels to draw the game with for one of its own. The game is drawn
 * once at this size and the page scales it to the stage, so it is right when
 * the two are the same: 2.65 to 2.77 on an iPhone, 2.84 on the largest iPad.
 * @param {{width:number, dpr:number, world:number, low?:boolean, most?:number}} at
 *   width is the stage's in CSS pixels, world the game's in its own.
 */
export function renderResolution({ width, dpr, world, low = false, most = 3 }) {
  if (low) return 1;
  const density = Number.isFinite(dpr) && dpr > 0 ? dpr : 1;
  // Before layout there is no stage to measure; most phones are close to 2.
  if (!(width > 0) || !(world > 0)) return Math.min(density, 2);
  return Math.max(1, Math.min(most, width * density / world));
}

/** The pixels every device starts with: what games had before. */
export const START_RESOLUTION = 2;
/** Frames this quick leave room for more pixels; ones this slow need fewer. */
export const QUICK_FRAME_MS = 18;
export const SLOW_FRAME_MS = 24;

/**
 * Smooth comes before sharp. A game starts with the pixels games always had,
 * gets the screen's own once it has run smoothly for most of a second, and
 * goes back for good when that proves too much, or when the screen is lost.
 */
export function sharpnessBudget(full = 3) {
  let most = START_RESOLUTION, settled = false, frames = 0, ms = 0;
  const restart = () => { frames = 0; ms = 0; };
  const settle = () => { settled = true; most = START_RESOLUTION; restart(); };
  return {
    get most() { return most; },
    /** Counts one frame; true when the game should be drawn differently now. */
    frame(took) {
      if (settled) return false;
      frames++; ms += took;
      if (most === START_RESOLUTION) {
        if (frames < 45) return false;
        const quick = ms / frames <= QUICK_FRAME_MS;
        restart();
        if (quick) most = full;
        return quick;
      }
      if (ms < 2000 || frames < 15) return false;
      const slow = ms / frames > SLOW_FRAME_MS;
      restart();
      if (slow) settle();
      return slow;
    },
    lost() { settle(); },
  };
}

const KEEPS_SHAPE = new Set(['player', 'pickup', 'enemy', 'obstacle']);
const NEAR = 0.02;     // a picture this close to its place's shape just fills it
const REACH = 1.25;    // how far a picture may stick out of its place

/**
 * The size to draw a picture at in a w by h place. Characters and things keep
 * their own shape: as much picture as the place has room for, never pulled
 * wide or flat. A ground, a wall or a sign is meant to fill its place.
 */
export function pictureSize(picture, w, h, kind) {
  const shape = (picture.w / picture.h) / (w / h);
  const place = w / h;
  if (!(shape > 0) || !Number.isFinite(shape) || Math.abs(shape - 1) <= NEAR ||
      !KEEPS_SHAPE.has(kind) || place > 2 || place < 0.5) return [w, h];
  const k = Math.min(Math.sqrt((w * h) / (picture.w * picture.h)), REACH * w / picture.w, REACH * h / picture.h);
  return [picture.w * k, picture.h * k];
}

/**
 * Where a picture of a place goes so that it covers the whole screen in its
 * own shape: x, y, width and height.
 */
export function coverScreen(picture, W, H) {
  const shape = (picture.w / picture.h) / (W / H);
  if (!(shape > 0) || !Number.isFinite(shape) || Math.abs(shape - 1) <= NEAR) return [0, 0, W, H];
  const k = Math.max(W / picture.w, H / picture.h);
  return [(W - picture.w * k) / 2, (H - picture.h * k) / 2, picture.w * k, picture.h * k];
}

/**
 * How close the middle of the player may come to a side. The body keeps to
 * its own size; a picture drawn larger than the body keeps a little more. A
 * game that says how much of its picture's width there is to see (artWidth)
 * is taken at its word.
 */
export function sideRoom(entity, worldW) {
  const scale = Math.abs(entity.def.render?.scale?.[0] ?? 1);
  const seen = Number(entity.def.properties?.artWidth);
  if (seen > 0 && seen <= 1) return Math.min(worldW / 2 - 1, Math.max(entity.w / 2, entity.w * scale * seen / 2));
  return scale > 1 ? Math.min(worldW / 2 - 1, entity.w * scale / 2 + 12) : entity.w / 2;
}

/** Pictures a thing uses for more than its own looks: tiles, a map to bend by. */
function otherPictures(def) {
  const found = [];
  const walk = (value) => {
    if (!value || typeof value !== 'object') return;
    for (const [key, inside] of Object.entries(value)) {
      if (key === 'assetId' && value !== def) found.push(inside);
      else walk(inside);
    }
  };
  walk(def);
  return found;
}

/**
 * The most a picture is drawn at, along its longer side and in the game's own
 * pixels, for every picture that only things of the game wear. A picture that
 * also fills the screen, a tile or a layer isn't listed and stays as it is.
 */
export function largestShown(ir) {
  const grown = new Map();   // entity -> the largest it is ever scaled to
  const wears = new Map();   // entity -> pictures a rule gives it
  for (const rule of ir.rules || []) {
    for (const action of rule.actions || []) {
      if (action?.type === 'scale_entity' && Number.isFinite(action.value)) {
        grown.set(action.target, Math.max(grown.get(action.target) ?? 1, action.value));
      } else if (action?.type === 'set_asset' && action.assetId) {
        wears.set(action.target, [...(wears.get(action.target) || []), action.assetId]);
      }
    }
  }
  const shown = new Map(), never = new Set();
  const known = new Set();
  for (const scene of ir.scenes || []) {
    never.add(scene.backgroundAssetId);
    for (const layer of scene.layers || []) never.add(layer.assetId);
    for (const def of [...(scene.entities || []), ...(scene.templates || [])]) {
      for (const id of otherPictures(def)) never.add(id);
      known.add(def.id);
      const pictures = [def.assetId, ...(wears.get(def.id) || [])].filter(Boolean);
      const [w, h] = def.size || [];
      if (!(w > 0) || !(h > 0)) { for (const id of pictures) never.add(id); continue; }
      const [sx = 1, sy = 1] = def.render?.scale || [];
      // It swells a little as it moves, and may stick out of its place.
      const units = Math.max(w * Math.abs(sx), h * Math.abs(sy)) * (grown.get(def.id) ?? 1) * REACH;
      for (const id of pictures) shown.set(id, Math.max(shown.get(id) ?? 0, units));
    }
  }
  // A rule may name a tag and not a thing: then who wears it isn't known.
  for (const [target, pictures] of wears) if (!known.has(target)) for (const id of pictures) never.add(id);
  if ([...grown.keys()].some((target) => !known.has(target))) return new Map();
  for (const id of never) shown.delete(id);
  return shown;
}

/**
 * How many pixels to keep along the longer side of a picture shown that large.
 * A picture with far more pixels than it is drawn with loses some on the way
 * to the screen: its lines sparkle, or go soft when it is drawn from smaller
 * copies. So it is made the right size once, with care, before it is used.
 */
export function pixelsToKeep(edge, units, { density = 3, least = 0 } = {}) {
  if (!(units > 0)) return edge;
  const want = Math.max(least, Math.ceil(units * density));
  return edge > want * 1.15 ? want : edge;
}
