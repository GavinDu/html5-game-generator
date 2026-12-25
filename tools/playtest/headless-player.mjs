// Runs the shipped player (internal/api/web/pixi-runtime.js) in Node with
// its real physics, rules, input and fixed clock, and with drawing and the
// page stubbed. It proves what a game does, never how it looks; the browser
// probe does that.
import { register } from 'node:module';

const web = new URL('../../internal/api/web/', import.meta.url);

const hooks = `
const web = ${JSON.stringify(web.href)};
export async function resolve(name, ctx, next) {
  if (name === 'pixi.js') return { url: 'dq:pixi', shortCircuit: true };
  if (name === '@dimforge/rapier2d-compat') return { url: web + 'vendor/rapier.es.js', format: 'module', shortCircuit: true };
  return next(name, ctx);
}
export async function load(url, ctx, next) {
  if (url === 'dq:pixi') return { format: 'module', shortCircuit: true, source: 'const P = globalThis.__dqPixi; export const {' +
    ['Application', 'Container', 'Sprite', 'AnimatedSprite', 'Graphics', 'Text', 'Texture', 'BlurFilter', 'AlphaFilter', 'NoiseFilter',
     'ColorMatrixFilter', 'DisplacementFilter'].join(',') + '} = P;' };
  return next(url, url.startsWith(web) ? { ...ctx, format: 'module' } : ctx);
}`;

class Point {
  constructor(x = 0, y = 0) { this.x = x; this.y = y; }
  set(x, y = x) { this.x = x; this.y = y; }
}
class Container {
  constructor() {
    Object.assign(this, { children: [], position: new Point(), scale: new Point(1, 1), alpha: 1, visible: true, rotation: 0, parent: null });
  }
  addChild(...views) { for (const v of views) { v.parent = this; this.children.push(v); } return views[0]; }
  removeChild(v) { this.children = this.children.filter((c) => c !== v); return v; }
  on(type, fn) { (this.handlers ??= {})[type] = fn; return this; }
  removeFromParent() { this.parent?.removeChild(this); }
  destroy() { this.removeFromParent(); }
}
class Texture {
  constructor(src) { this.width = src.naturalWidth || src.width || 32; this.height = src.naturalHeight || src.height || 32; }
  static from(src) { return new Texture(src); }
  destroy() {}
}
class Sprite extends Container {
  constructor(texture) { super(); this.texture = texture; this.anchor = new Point(); }
  get width() { return Math.abs(this.scale.x) * this.texture.width; }
  set width(v) { this.scale.x = v / this.texture.width; }
  get height() { return Math.abs(this.scale.y) * this.texture.height; }
  set height(v) { this.scale.y = v / this.texture.height; }
}
class Graphics extends Container {}
for (const op of ['circle', 'ellipse', 'poly', 'rect', 'roundRect', 'fill', 'stroke']) {
  Graphics.prototype[op] = function draw(x, y, w, h) {
    if (op === 'rect' || op === 'roundRect') { this.width = w; this.height = h; }
    return this;
  };
}
class Element extends EventTarget {
  constructor() {
    super();
    const on = new Set();
    Object.assign(this, { style: { setProperty() {} }, dataset: {}, textContent: '', hidden: false, children: [],
      classList: { add: (c) => on.add(c), remove: (c) => on.delete(c), contains: (c) => on.has(c), toggle: (c, v) => (v ? on.add(c) : on.delete(c)) } });
  }
  append(...c) { this.children.push(...c); }
  appendChild(c) { this.children.push(c); return c; }
  setAttribute() {}
  removeAttribute() {}
  replaceChildren(...c) { this.children = c; }
  querySelector() { return null; }
  querySelectorAll() { return []; }
  remove() {}
  insertBefore(c) { this.children.push(c); }
  getAttribute() { return null; }
  focus() {}
  getBoundingClientRect() { return { left: 0, top: 0, width: 390, height: 844 }; }
  getContext() {
    return new Proxy({}, { get: (_, k) => (/Gradient$/.test(String(k)) ? () => ({ addColorStop() {} }) : () => {}), set: () => true });
  }
}

let opened = 0;
let drawn; // the stand-in for Pixi: the first runtime binds to it, so all share it

// openGame starts one game from its Game IR and returns a player for it
// (one at a time; the next call puts the last game away):
// tick() is one frame, tap(x, y) and drag(x, y) touch the screen, snapshot()
// is the probe's view, and told is what the story line has said.
export async function openGame(ir, { seed = 7 } = {}) {
  const pixi = drawn ??= { apps: [], Container, Texture, Sprite, AnimatedSprite: class extends Sprite {}, Graphics,
    Text: class extends Container { constructor() { super(); this.anchor = new Point(); } } };
  for (const f of ['BlurFilter', 'AlphaFilter', 'NoiseFilter', 'ColorMatrixFilter', 'DisplacementFilter']) pixi[f] = class {};
  pixi.apps.length = 0;
  pixi.Application ??= class {
    constructor() {
      pixi.apps.push(this);
      this.stage = new Container();
      this.canvas = new Element();
      this.renderer = { render() {} };
      const fns = [];
      this.ticker = { fns, deltaMS: 1000 / 60, elapsedMS: 1000 / 60, add: (f) => fns.push(f), remove() {}, start() {}, stop() {} };
    }
    async init() {}
    destroy() {}
  };
  const ids = new Map();
  const byId = (id) => { if (!ids.has(id)) ids.set(id, new Element()); return ids.get(id); };
  const page = new EventTarget();
  const pack = { gameId: ir.game.id, packageFormatVersion: '2.0', minRuntimeVersion: '2026.10', irVersion: ir.irVersion, ir,
    assets: ir.assets.map((a) => ({ id: a.id, kind: a.kind, uri: a.uri, url: '/asset/' + a.id })) };
  const blobs = new Map();
  Object.assign(globalThis, {
    __dqPixi: pixi, window: globalThis, innerWidth: 390, innerHeight: 844, devicePixelRatio: 2,
    document: Object.assign(new Element(), { getElementById: byId, createElement: () => new Element(), body: new Element(), documentElement: new Element(), hidden: false }),
    location: new URL(`https://play.test/player?game=${encodeURIComponent(ir.game.id)}&probe=1&presentation=play&seed=${seed}`),
    sessionStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    localStorage: { getItem: () => null, setItem() {}, removeItem() {} },
    addEventListener: page.addEventListener.bind(page), removeEventListener: page.removeEventListener.bind(page),
    matchMedia: () => ({ matches: false, addEventListener() {} }),
    fetch: async (url) => (String(url).endsWith('/package') ? new Response(JSON.stringify(pack))
      : String(url).includes('/asset/') ? new Response(new Uint8Array(32)) : new Response('{}')),
    Image: class extends Element {
      set src(_) { this.naturalWidth = this.naturalHeight = 240; queueMicrotask(() => this.onload?.()); }
    },
  });
  Object.defineProperty(globalThis, 'navigator', { configurable: true, value: { userAgent: 'headless', sendBeacon: () => true } });
  URL.createObjectURL = (b) => { const u = 'blob:' + blobs.size; blobs.set(u, b); return u; };
  URL.revokeObjectURL = () => {};
  if (!opened) register('data:text/javascript,' + encodeURIComponent(hooks));
  delete globalThis.__dqBeginPlay;
  delete globalThis.__dqTest;
  const log = console.log;
  console.log = () => {};
  try {
    // A new address each time, so every game gets a runtime of its own.
    const at = new URL('pixi-runtime.js', web);
    if (opened++) at.searchParams.set('game', opened);
    await import(at.href);
    for (let i = 0; i < 400 && !globalThis.__dqBeginPlay; i++) await new Promise((r) => setTimeout(r, 10));
  } finally { console.log = log; }
  if (!globalThis.__dqBeginPlay) throw new Error('the game did not open: ' + byId('devlog').textContent.slice(-600));
  globalThis.__dqBeginPlay();
  const app = pixi.apps.at(-1);
  const told = [];
  let down = false;
  const touch = (type, x, y) => {
    const ev = Object.assign(new Event(type), { clientX: x, clientY: y, pointerId: 1, isPrimary: true, button: 0 });
    if (type === 'pointerup') page.dispatchEvent(ev); else app.canvas.dispatchEvent(ev);
  };
  return {
    told, errors: globalThis.__dqErrors,
    hud: () => byId('score').textContent,
    snapshot: () => globalThis.__dqTest.snapshot(),
    tick() {
      for (const f of [...app.ticker.fns]) f(app.ticker);
      const line = byId('story-line').textContent;
      if (line && line !== told.at(-1)) told.push(line);
    },
    tap(x, y) { touch('pointerdown', x, y); touch('pointerup', x, y); },
    // press taps the topmost thing at a point, as Pixi finds it: a game
    // played by tapping things hears of it from the thing. It says whether
    // there was one.
    press(x, y) {
      const every = (v) => [v, ...v.children.flatMap(every)];
      const hit = every(app.stage).filter((v) => v.handlers?.pointerdown && v.visible &&
        Math.abs(x - v.position.x) <= v.width / 2 && Math.abs(y - v.position.y) <= v.height / 2)
        .sort((a, b) => (b.zIndex || 0) - (a.zIndex || 0))[0];
      hit?.handlers.pointerdown({ stopPropagation() {} });
      touch('pointerdown', x, y);
      touch('pointerup', x, y);
      return Boolean(hit);
    },
    drag(x, y) { touch(down ? 'pointermove' : 'pointerdown', x, y); down = true; },
    release() { if (down) touch('pointerup', 0, 0); down = false; },
  };
}
