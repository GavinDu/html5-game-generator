// The game's drawing library stands aside on this page: this small version
// draws the same scene with the browser's own 2D canvas.
const css = (n) => '#' + (Number(n) & 0xffffff).toString(16).padStart(6, '0');

class Point {
  constructor(x = 0, y = 0) { this.x = x; this.y = y; }
  set(x, y = x) { this.x = x; this.y = y; }
}

export class Container {
  constructor() {
    Object.assign(this, { children: [], position: new Point(), scale: new Point(1, 1), alpha: 1, visible: true, rotation: 0, zIndex: 0,
      parent: null, tint: 0xffffff, sortableChildren: false, handlers: {} });
  }
  addChild(...views) {
    for (const v of views) { v.removeFromParent(); v.parent = this; this.children.push(v); }
    return views[0];
  }
  removeChild(v) { const i = this.children.indexOf(v); if (i >= 0) this.children.splice(i, 1); v.parent = null; return v; }
  removeFromParent() { this.parent?.removeChild(this); }
  destroy() { this.removeFromParent(); this.children = []; }
  on(type, fn) { this.handlers[type] = fn; return this; }
  off(type) { delete this.handlers[type]; return this; }
  draw() {}
  ordered() {
    if (!this.sortableChildren) return this.children;
    return this.children.map((v, i) => [v, i]).sort((a, b) => a[0].zIndex - b[0].zIndex || a[1] - b[1]).map((p) => p[0]);
  }
  paint(g) {
    if (!this.visible || this.alpha <= 0.003) return;
    g.save();
    g.globalAlpha *= Math.min(1, this.alpha);
    g.translate(this.position.x, this.position.y);
    if (this.rotation) g.rotate(this.rotation);
    g.scale(this.scale.x, this.scale.y);
    this.draw(g);
    for (const v of this.ordered()) v.paint(g);
    g.restore();
  }
  // The topmost thing under a touch that wants to hear of it.
  hit(x, y) {
    if (!this.visible) return null;
    const lx = (x - this.position.x) / (this.scale.x || 1), ly = (y - this.position.y) / (this.scale.y || 1);
    const kids = this.ordered();
    for (let i = kids.length - 1; i >= 0; i--) { const h = kids[i].hit(lx, ly); if (h) return h; }
    const [w, h] = this.extent?.() ?? [0, 0];
    return this.handlers.pointerdown && Math.abs(lx) <= w / 2 && Math.abs(ly) <= h / 2 ? this : null;
  }
}

export class Texture {
  constructor(src) { this.resource = src; this.width = src.naturalWidth || src.width; this.height = src.naturalHeight || src.height; this.source = { resource: src }; }
  static from(src) { return new Texture(src); }
  destroy() {}
}

export class Sprite extends Container {
  constructor(texture) { super(); this.texture = texture; this.anchor = new Point(); }
  get width() { return Math.abs(this.scale.x) * this.texture.width; }
  set width(v) { this.scale.x = v / this.texture.width; }
  get height() { return Math.abs(this.scale.y) * this.texture.height; }
  set height(v) { this.scale.y = v / this.texture.height; }
  extent() { return [this.texture.width, this.texture.height]; }
  draw(g) { g.drawImage(this.texture.resource, -this.texture.width * this.anchor.x, -this.texture.height * this.anchor.y); }
}

export class AnimatedSprite extends Sprite {
  constructor(textures) { super(textures[0]); }
  play() {}
  stop() {}
  update() {}
}

export class Graphics extends Container {
  constructor() { super(); this.ops = []; this.box = [0, 0]; }
  shape(path, w, h) { this.path = path; this.box = [w, h]; return this; }
  circle(x, y, r) { return this.shape((g) => g.arc(x, y, r, 0, 7), 2 * r, 2 * r); }
  ellipse(x, y, a, b) { return this.shape((g) => g.ellipse(x, y, a, b, 0, 0, 7), 2 * a, 2 * b); }
  rect(x, y, w, h) { return this.shape((g) => g.rect(x, y, w, h), w, h); }
  roundRect(x, y, w, h, r) { return this.shape((g) => (g.roundRect ? g.roundRect(x, y, w, h, r) : g.rect(x, y, w, h)), w, h); }
  poly(p) { return this.shape((g) => { for (let i = 0; i < p.length; i += 2) g[i ? 'lineTo' : 'moveTo'](p[i], p[i + 1]); g.closePath(); }, 0, 0); }
  extent() { return this.box; }
  paintWith(end) { const path = this.path; this.ops.push((g) => { g.beginPath(); path(g); end(g); }); return this; }
  fill(f) { return this.paintWith((g) => { g.fillStyle = css(f?.color ?? f); g.fill(); }); }
  stroke(s) { return this.paintWith((g) => { g.strokeStyle = css(s.color); g.lineWidth = s.width ?? 2; g.stroke(); }); }
  draw(g) { for (const op of this.ops) op(g); }
}

export class Text extends Container {
  constructor({ text, style }) { super(); Object.assign(this, { text, style, anchor: new Point() }); }
  draw(g) {
    const s = this.style;
    g.font = `${s.fontWeight || 'normal'} ${s.fontSize}px ${s.fontFamily || 'system-ui, sans-serif'}`;
    Object.assign(g, { textAlign: 'center', textBaseline: 'middle', lineJoin: 'round' });
    if (s.stroke) { g.strokeStyle = css(s.stroke.color); g.lineWidth = s.stroke.width; g.strokeText(this.text, 0, 0); }
    g.fillStyle = css(s.fill);
    g.fillText(this.text, 0, 0);
  }
}

class Filter { constructor(options) { Object.assign(this, options); } }
export class BlurFilter extends Filter {}
export class AlphaFilter extends Filter {}
export class NoiseFilter extends Filter {}
export class ColorMatrixFilter extends Filter {}
export class DisplacementFilter extends Filter {}

export class Application {
  constructor() {
    this.stage = new Container();
    const fns = [];
    let on = true, last = 0;
    this.live = true;
    const ticker = this.ticker = { deltaMS: 1000 / 60, elapsedMS: 1000 / 60, add: (f) => fns.push(f), remove: (f) => { const i = fns.indexOf(f); if (i >= 0) fns.splice(i, 1); },
      start() { on = true; last = 0; }, stop() { on = false; } };
    this.loop = (now) => {
      if (!this.live) return;
      requestAnimationFrame(this.loop);
      if (!on) { last = 0; return; }
      ticker.elapsedMS = last ? now - last : 1000 / 60;
      ticker.deltaMS = Math.min(100, ticker.elapsedMS);
      last = now;
      for (const f of [...fns]) f(ticker);
      this.renderer.render(this.stage);
    };
  }
  async init({ width, height, resolution = 1, background = 0 }) {
    const canvas = this.canvas = document.createElement('canvas');
    canvas.width = width * resolution;
    canvas.height = height * resolution;
    const g = canvas.getContext('2d', { alpha: false });
    this.renderer = { render: (stage) => {
      g.save();
      g.scale(resolution, resolution);
      g.fillStyle = css(background);
      g.fillRect(0, 0, width, height);
      stage.paint(g);
      g.restore();
    } };
    canvas.addEventListener('pointerdown', (e) => {
      const r = canvas.getBoundingClientRect();
      this.stage.hit(((e.clientX - r.left) / r.width) * width, ((e.clientY - r.top) / r.height) * height)?.handlers.pointerdown({ stopPropagation() {} });
    });
    requestAnimationFrame(this.loop);
  }
  destroy() { this.live = false; this.canvas?.remove(); }
}
