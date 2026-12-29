// Hephaestus phone web app (GET /app).
//
// The browser version of the iOS app: a swipe feed that opens each game in
// the shared play surface (/player?presentation=play), a one-screen Create
// (idea and/or photo, genre, style) that generates in one request, and the
// viewer's own games. Everything goes through the same /v1 API as iOS.
//
// Session: POST /v1/auth/web trades the server's access code and this
// browser's random device key for a normal bearer session. The token lives
// in localStorage so the phone stays signed in, and is mirrored into the
// tab's sessionStorage key the play surface already reads.

const SESSION_KEY = 'dq.app.session';
const DEVICE_KEY = 'dq.app.device';
const PLAYER_TOKEN_KEY = 'dq.session.bearer';
const IDEA_MAX = 280;
const PHOTO_MAX_EDGE = 1280;
const POLL_MS = 1500;
const POLL_LIMIT_MS = 6 * 60 * 1000;

const $ = id => document.getElementById(id);

// ---------- storage and session ----------

function storeGet(store, key) { try { return store.getItem(key); } catch { return null; } }
function storeSet(store, key, value) { try { store.setItem(key, value); } catch { /* private mode */ } }
function storeRemove(store, key) { try { store.removeItem(key); } catch { /* private mode */ } }

function readSession() {
  try {
    const s = JSON.parse(storeGet(localStorage, SESSION_KEY) || 'null');
    if (s && s.token && s.expiresAt > Date.now() + 60_000) return s;
  } catch { /* corrupt entry */ }
  return null;
}

let session = readSession();
function syncPlayerToken() {
  if (session) storeSet(sessionStorage, PLAYER_TOKEN_KEY, session.token);
  else storeRemove(sessionStorage, PLAYER_TOKEN_KEY);
}
syncPlayerToken();

function setSession(next) {
  session = next;
  if (next) storeSet(localStorage, SESSION_KEY, JSON.stringify(next));
  else storeRemove(localStorage, SESSION_KEY);
  syncPlayerToken();
  renderAccount();
}

function deviceKey() {
  let key = storeGet(localStorage, DEVICE_KEY);
  if (!key || !/^[A-Za-z0-9_-]{32,128}$/.test(key)) {
    const bytes = new Uint8Array(32);
    crypto.getRandomValues(bytes);
    key = btoa(String.fromCharCode(...bytes)).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
    storeSet(localStorage, DEVICE_KEY, key);
  }
  return key;
}

// ---------- API ----------

class APIError extends Error {
  constructor(status, code, message) { super(message); this.status = status; this.code = code; }
}

async function api(path, { method = 'GET', body, auth = true } = {}) {
  const headers = { Accept: 'application/json' };
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  if (auth && session) headers.Authorization = 'Bearer ' + session.token;
  let res;
  try {
    res = await fetch(path, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  } catch {
    throw new APIError(0, 'offline', "Couldn't reach the server. Check your connection and try again.");
  }
  let data = null;
  try { data = await res.json(); } catch { /* empty body */ }
  if (!res.ok) {
    if (res.status === 401 && auth && session) {
      setSession(null);
      throw new APIError(401, 'signed_out', 'Your sign-in ran out. Sign in again under Mine.');
    }
    const message = (data && (data.message || data.error)) || `Something went wrong (${res.status}).`;
    const code = data && data.message ? data.error : '';
    throw new APIError(res.status, code, typeof message === 'string' ? message : 'Something went wrong.');
  }
  return data;
}

// ---------- small helpers ----------

let toastTimer = 0;
function toast(text) {
  const el = $('toast');
  el.textContent = text;
  el.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { el.hidden = true; }, 3200);
}

function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs)) {
    if (v === undefined || v === null || v === false) continue;
    if (k === 'class') node.className = v;
    else if (k === 'text') node.textContent = v;
    else if (k.startsWith('on')) node.addEventListener(k.slice(2), v);
    else node.setAttribute(k, v === true ? '' : String(v));
  }
  for (const c of children) if (c) node.append(c);
  return node;
}

function playURL(gameId) {
  return '/player?game=' + encodeURIComponent(gameId) + '&presentation=play&entry=app';
}

// Only same-origin poster paths or https URLs are shown.
function safeImageURL(raw) {
  if (!raw || typeof raw !== 'string') return '';
  try {
    const u = new URL(raw, location.origin);
    if (u.origin === location.origin || u.protocol === 'https:') return u.href;
  } catch { /* bad URL */ }
  return '';
}

const PLACEHOLDERS = ['🎮', '🌟', '🚀', '🐾', '🎈', '🍓', '🌈', '⚡'];
function placeholderFor(id) {
  let h = 0;
  for (const ch of String(id)) h = (h * 31 + ch.charCodeAt(0)) >>> 0;
  return PLACEHOLDERS[h % PLACEHOLDERS.length];
}

function requireSignIn(why) {
  if (session) return true;
  toast(why + ' Sign in under Mine first.');
  return false;
}

// ---------- tabs ----------

const views = { feed: $('view-feed'), create: $('view-create'), mine: $('view-mine') };
let currentTab = '';

function showTab(name) {
  if (!views[name]) name = 'feed';
  if (name === currentTab) return;
  currentTab = name;
  for (const [key, view] of Object.entries(views)) view.hidden = key !== name;
  for (const a of document.querySelectorAll('nav.tabs a')) {
    if (a.dataset.tab === name) a.setAttribute('aria-current', 'page');
    else a.removeAttribute('aria-current');
  }
  if (name === 'feed' && !feed.loaded) loadFeed(true);
  if (name === 'create') loadCatalog();
  if (name === 'mine') { renderAccount(); loadMine(); }
}

window.addEventListener('hashchange', () => showTab(location.hash.slice(1)));

// ---------- feed ----------

const feed = { scope: 'for_you', cursor: '', loading: false, loaded: false, done: false };

for (const b of document.querySelectorAll('.scope button')) {
  b.addEventListener('click', () => {
    if (b.dataset.scope === 'following' && !requireSignIn('Following shows games from people you follow.')) return;
    feed.scope = b.dataset.scope;
    for (const other of document.querySelectorAll('.scope button')) {
      other.setAttribute('aria-pressed', String(other === b));
    }
    loadFeed(true);
  });
}

function feedState(title, text, action) {
  return el('div', { class: 'feed-state' },
    el('div', {}, el('strong', { text: title }), el('div', { text }), action || null));
}

async function loadFeed(reset) {
  if (feed.loading) return;
  if (!reset && (feed.done || !feed.cursor)) return;
  const list = $('feed-list');
  if (reset) {
    feed.cursor = '';
    feed.done = false;
    list.replaceChildren(feedState('Loading games…', ''));
    views.feed.scrollTop = 0;
  }
  feed.loading = true;
  try {
    const q = new URLSearchParams({ scope: feed.scope, limit: '12' });
    if (feed.cursor) q.set('cursor', feed.cursor);
    const data = await api('/v1/feed?' + q);
    const cards = Array.isArray(data.cards) ? data.cards : [];
    if (reset) list.replaceChildren();
    for (const card of cards) list.append(renderPost(card));
    feed.cursor = data.next_cursor || '';
    feed.done = !feed.cursor;
    feed.loaded = true;
    if (reset && cards.length === 0) {
      const empty = feed.scope === 'following'
        ? feedState('Nothing here yet', 'Follow creators from the For You feed to see their games here.')
        : feedState('No games yet', 'Be the first to make one.',
          el('div', { style: 'margin-top:16px' }, el('a', { class: 'play-btn', href: '#create', text: '+ Make a game' })));
      list.replaceChildren(empty);
    }
  } catch (err) {
    if (reset) {
      list.replaceChildren(feedState("Couldn't load games", err.message,
        el('div', { style: 'margin-top:16px' }, el('button', { class: 'btn', type: 'button', text: 'Try again', onclick: () => loadFeed(true) }))));
    } else {
      toast(err.message);
    }
  } finally {
    feed.loading = false;
  }
}

views.feed.addEventListener('scroll', () => {
  const v = views.feed;
  if (v.scrollTop + v.clientHeight * 2.5 >= v.scrollHeight) loadFeed(false);
}, { passive: true });

function renderPost(card) {
  const id = card.game_id;
  const title = card.title || 'Untitled game';
  const poster = safeImageURL(card.preview && card.preview.poster_url);
  const creator = (card.creator && (card.creator.display_name || 'A creator')) || 'A creator';
  const liked = Boolean(card.viewer && card.viewer.liked);
  const post = el('article', { class: 'post', 'aria-label': title });
  if (poster) {
    post.append(el('img', { class: 'poster', src: poster, alt: '', loading: 'lazy', decoding: 'async' }));
  } else {
    post.append(el('div', { class: 'poster-blank', 'aria-hidden': 'true', text: placeholderFor(id) }));
  }
  post.append(el('a', { class: 'tap-play', href: playURL(id), 'aria-label': 'Play ' + title }));

  const likeBtn = el('button', { type: 'button', 'aria-pressed': String(liked), 'aria-label': 'Like' },
    el('span', { class: 'icon', 'aria-hidden': 'true', text: '♥' }),
    el('span', { class: 'count', text: likeLabel(card.stats && card.stats.likes) }));
  likeBtn.addEventListener('click', () => toggleLike(id, likeBtn));

  const rail = el('div', { class: 'rail' },
    likeBtn,
    el('button', { type: 'button', 'aria-label': 'Remix', onclick: () => startRemix(id, title) },
      el('span', { class: 'icon', 'aria-hidden': 'true', text: '✨' }), el('span', { text: 'Remix' })),
    el('button', { type: 'button', 'aria-label': 'Share', onclick: () => shareGame(id, title) },
      el('span', { class: 'icon', 'aria-hidden': 'true', text: '↗' }), el('span', { text: 'Share' })));

  const info = el('div', { class: 'info' },
    el('div', { class: 'creator', text: '@' + creator }),
    el('div', { class: 'title', text: title }),
    card.idea ? el('p', { class: 'idea', text: card.idea }) : null,
    !card.idea && card.caption ? el('p', { class: 'caption', text: card.caption }) : null,
    el('a', { class: 'play-btn', href: playURL(id) }, '▶ Play'));
  post.append(rail, info);
  return post;
}

function likeLabel(n) { return n > 0 ? String(n) : 'Like'; }

async function toggleLike(id, btn) {
  if (!requireSignIn('Likes need a sign-in.')) return;
  const on = btn.getAttribute('aria-pressed') !== 'true';
  const count = btn.querySelector('.count');
  const before = Number(count.textContent) || 0;
  btn.setAttribute('aria-pressed', String(on));
  count.textContent = likeLabel(Math.max(0, before + (on ? 1 : -1)));
  try {
    if (on) await api(`/v1/games/${encodeURIComponent(id)}/reactions`, { method: 'POST', body: { reaction: 'like' } });
    else await api(`/v1/games/${encodeURIComponent(id)}/reactions`, { method: 'DELETE' });
  } catch (err) {
    btn.setAttribute('aria-pressed', String(!on));
    count.textContent = likeLabel(before);
    toast(err.message);
  }
}

async function shareGame(id, title) {
  const url = new URL(playURL(id), location.origin).href;
  try {
    if (navigator.share) { await navigator.share({ title, text: 'Play “' + title + '”', url }); return; }
    await navigator.clipboard.writeText(url);
    toast('Link copied.');
  } catch (err) {
    if (err && err.name === 'AbortError') return;
    toast('Copy this link: ' + url);
  }
}

// ---------- create ----------

const create = { genre: '', style: '', photo: null, parent: null, gameId: '', catalog: null, catalogLoading: null, request: null };

$('idea').addEventListener('input', () => { $('idea-count').textContent = String([...$('idea').value].length); });

function loadCatalog() {
  if (create.catalog || create.catalogLoading) return create.catalogLoading;
  create.catalogLoading = api('/v1/genres', { auth: false }).then(data => {
    create.catalog = data;
    create.genre = data.default_genre || (data.genres[0] && data.genres[0].id) || '';
    renderCatalog();
  }).catch(err => {
    $('create-error').textContent = "Couldn't load the game types: " + err.message;
  }).finally(() => { create.catalogLoading = null; });
  return create.catalogLoading;
}

function renderCatalog() {
  const { genres = [], styles = [] } = create.catalog || {};
  const genre = genres.find(g => g.id === create.genre) || genres[0];
  if (genre && !genre.styles.includes(create.style)) create.style = genre.styles[0] || '';
  $('genres').replaceChildren(...genres.map(g => el('button', {
    class: 'chip', type: 'button', 'aria-pressed': String(g.id === create.genre), text: g.name,
    onclick: () => { create.genre = g.id; renderCatalog(); },
  })));
  $('genre-note').textContent = genre ? genre.summary : '';
  const allowed = genre ? genre.styles : [];
  const shown = styles.filter(s => allowed.includes(s.id))
    .sort((a, b) => allowed.indexOf(a.id) - allowed.indexOf(b.id));
  $('styles').replaceChildren(...shown.map(s => el('button', {
    class: 'chip', type: 'button', 'aria-pressed': String(s.id === create.style), text: s.name,
    onclick: () => { create.style = s.id; renderCatalog(); },
  })));
  const style = styles.find(s => s.id === create.style);
  $('style-note').textContent = style ? style.summary : '';
}

$('photo').addEventListener('change', async () => {
  const file = $('photo').files && $('photo').files[0];
  $('photo').value = '';
  if (!file) return;
  try {
    create.photo = await shrinkPhoto(file);
    $('photo-preview').src = create.photo;
    $('photo-preview').hidden = false;
    $('photo-clear').hidden = false;
  } catch {
    toast("That photo couldn't be read. Try another one.");
  }
});
$('photo-clear').addEventListener('click', () => {
  create.photo = null;
  $('photo-preview').hidden = true;
  $('photo-preview').removeAttribute('src');
  $('photo-clear').hidden = true;
});

// Phone photos are large; the server keeps at most a downscaled JPEG, so
// shrink before upload. createImageBitmap honours EXIF rotation.
async function shrinkPhoto(file) {
  let bitmap;
  if (window.createImageBitmap) {
    try { bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' }); } catch { bitmap = null; }
  }
  if (!bitmap) {
    bitmap = await new Promise((resolve, reject) => {
      const img = new Image();
      img.onload = () => resolve(img);
      img.onerror = reject;
      img.src = URL.createObjectURL(file);
    });
  }
  const w = bitmap.width, h = bitmap.height;
  const scale = Math.min(1, PHOTO_MAX_EDGE / Math.max(w, h));
  const canvas = document.createElement('canvas');
  canvas.width = Math.max(1, Math.round(w * scale));
  canvas.height = Math.max(1, Math.round(h * scale));
  canvas.getContext('2d').drawImage(bitmap, 0, 0, canvas.width, canvas.height);
  if (bitmap.close) bitmap.close();
  return canvas.toDataURL('image/jpeg', 0.86);
}

function startRemix(id, title) {
  if (!requireSignIn('Remixing needs a sign-in.')) return;
  create.parent = { id, title };
  resetCreate();
  location.hash = '#create';
}

function resetCreate() {
  $('create-form').hidden = false;
  $('create-progress').hidden = true;
  $('create-done').hidden = true;
  $('create-error').textContent = '';
  $('make').disabled = false;
  const remixing = Boolean(create.parent);
  document.querySelector('#view-create h1').textContent = remixing ? 'Remix “' + create.parent.title + '”' : 'Make a game';
  document.querySelector('#view-create .lead').textContent = remixing
    ? 'You get your own copy to play and post. Add an idea for the post if you like.'
    : "Say what it's about, or add a photo of a drawing. Pick how it plays and how it looks.";
  for (const id of ['genres', 'styles']) $(id).closest('.card').hidden = remixing;
  $('photo').closest('.photo-row').hidden = remixing;
  $('remix-cancel').hidden = !remixing;
  renderMake();
}

// The button says what a tap does: it is the only step before the game is
// public.
function renderMake() {
  const onlyMe = $('only-me').checked;
  const what = create.parent ? 'my remix' : 'it';
  $('make').textContent = onlyMe ? `Make ${what} just for me` : create.parent ? 'Make and post my remix' : 'Make and post it';
  $('make-note').textContent = onlyMe ? 'Only you can see it. You can post it later.'
    : create.parent ? 'It goes in the feed when it is ready, with a link to the original. Anyone can play and remix it.'
    : 'It goes in the feed when it is ready, with a comic that shows your idea and your photo. Anyone can play and remix it.';
}
$('only-me').addEventListener('change', renderMake);

// The same tap sent again, after a lost answer or a double tap, must find
// the game it already made. Anything else on the page is a new request.
function requestID(what) {
  const key = JSON.stringify(what);
  if (!create.request || create.request.key !== key) {
    const bytes = new Uint8Array(16);
    crypto.getRandomValues(bytes);
    create.request = { key, id: Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('') };
  }
  return create.request.id;
}

$('remix-cancel').addEventListener('click', () => { create.parent = null; resetCreate(); });

const STAGE_LABELS = {
  analyze: 'Reading your photo',
  spec: 'Planning the game',
  art: 'Drawing the pieces',
  codegen: 'Building it',
  validate: 'Test-playing it',
  publish: 'Getting it ready',
};

function renderSteps(stages, extra) {
  const rows = [];
  if (extra) rows.push(extra);
  for (const s of stages || []) rows.push({ name: s.name, status: s.status });
  $('steps').replaceChildren(...rows.map(r => el('li', { 'data-status': r.status },
    el('span', { class: 'dot', 'aria-hidden': 'true',
      text: r.status === 'done' ? '✓' : r.status === 'running' ? '•' : r.status === 'failed' ? '✕' : '○' }),
    el('span', { text: STAGE_LABELS[r.name] || r.name }))));
}

$('make').addEventListener('click', makeGame);
$('progress-back').addEventListener('click', resetCreate);
$('done-new').addEventListener('click', () => { create.parent = null; create.gameId = ''; $('only-me').checked = false; resetCreate(); });

async function makeGame() {
  $('create-error').textContent = '';
  if (!session) {
    $('create-error').textContent = 'Sign in under Mine to make games from this phone.';
    return;
  }
  const idea = $('idea').value.trim();
  if ([...idea].length > IDEA_MAX) { $('create-error').textContent = `Keep the idea to ${IDEA_MAX} characters.`; return; }
  const remixing = Boolean(create.parent);
  if (!remixing && !idea && !create.photo) {
    $('create-error').textContent = 'Type an idea or add a photo first.';
    return;
  }
  if (!remixing && !create.catalog) await loadCatalog();

  $('make').disabled = true;
  $('create-form').hidden = true;
  $('create-progress').hidden = false;
  $('progress-error').textContent = '';
  $('progress-back').hidden = true;
  $('progress-title').textContent = remixing ? 'Making your remix…' : 'Making your game…';
  try {
    const onlyMe = $('only-me').checked;
    const body = { auto_confirm: true,
      request_id: requestID([idea, create.genre, create.style, create.photo, remixing && create.parent.id, onlyMe]) };
    // The server posts it when it is ready, also when this page is closed.
    if (!onlyMe) body.post = { idea, allow_remixes: true };
    if (remixing) {
      body.parent_game_id = create.parent.id;
    } else {
      body.genre = create.genre;
      if (create.style) body.style = create.style;
      if (idea) body.intent = idea;
      if (create.photo) {
        renderSteps([], { name: 'analyze', status: 'running' });
        const ingest = await api('/v1/ingest', {
          method: 'POST',
          body: { images: [{ data_url: create.photo }], keywords: [] },
        });
        body.ingest_id = ingest.ingest_id;
      }
    }
    const created = await api('/v1/games', { method: 'POST', body });
    create.gameId = created.game.game_id || created.game.id;
    await followJob(created.job.job_id);
  } catch (err) {
    showCreateFailure(err.message);
  }
}

function showCreateFailure(message) {
  $('progress-title').textContent = "That didn't work";
  $('progress-error').textContent = message;
  $('progress-back').hidden = false;
}

async function followJob(jobId) {
  const started = Date.now();
  for (;;) {
    const job = await api('/v1/jobs/' + encodeURIComponent(jobId));
    renderSteps(job.stages);
    if (job.status === 'done') { create.request = null; return showDone(); }
    if (job.status === 'failed') {
      create.request = null;
      return showCreateFailure(job.error || 'The game could not be made. Try a different idea.');
    }
    if (job.status === 'awaiting_confirm') {
      // Older servers ignore auto_confirm; confirm the plan as is.
      await api(`/v1/games/${encodeURIComponent(create.gameId)}/confirm`, { method: 'POST', body: {} });
    }
    if (Date.now() - started > POLL_LIMIT_MS) {
      return showCreateFailure('This is taking longer than usual. It will show under Mine when it finishes.');
    }
    await new Promise(r => setTimeout(r, POLL_MS));
  }
}

async function showDone() {
  $('create-progress').hidden = true;
  $('create-done').hidden = false;
  $('done-play').href = playURL(create.gameId);
  $('publish-msg').textContent = '';
  $('publish-msg').className = '';
  $('publish').disabled = false;
  $('publish').hidden = true;
  let game = null;
  try { game = await api('/v1/games/' + encodeURIComponent(create.gameId)); } catch { /* the words below still hold */ }
  $('done-title').textContent = game && game.title ? '“' + game.title + '” is ready' : 'Your game is ready';
  if (game && game.published_at) {
    $('publish-msg').className = 'ok';
    $('publish-msg').textContent = postedText(game.moderation_status);
  } else if (game) {
    $('publish-msg').textContent = 'Only you can see it. Posting puts it in the feed with a comic that shows your idea and your photo.';
    $('publish').hidden = false;
  }
  mine.stale = true;
}

$('publish').addEventListener('click', () => publishGame(create.gameId, {
  idea: $('idea').value.trim(),
  remixParentId: create.parent ? create.parent.id : '',
  withPhotos: true,
  button: $('publish'),
  message: $('publish-msg'),
}));

// Only a post whose words need a look waits.
function postedText(status) {
  return status === 'pending' ? 'Posted. It shows in the feed once it has been reviewed.' : 'Posted. It is in the feed now.';
}

async function publishGame(gameId, { idea = '', allowRemixes = true, remixParentId = '', withPhotos = false, button, message }) {
  if (!requireSignIn('Posting needs a sign-in.')) return;
  button.disabled = true;
  try {
    const body = { caption: '', idea, topics: [], allow_remixes: allowRemixes };
    if (remixParentId) body.remix_parent_id = remixParentId;
    if (withPhotos) body.default_comic = true;
    const { moderation_status: status } = await api(`/v1/games/${encodeURIComponent(gameId)}/publish`, { method: 'POST', body });
    const posted = postedText(status);
    if (message) {
      button.hidden = true;
      message.className = 'ok';
      message.textContent = posted;
    } else {
      toast(posted);
    }
    mine.stale = true;
    if (currentTab === 'mine') loadMine();
  } catch (err) {
    button.disabled = false;
    if (message) { message.className = 'error'; message.textContent = err.message; } else toast(err.message);
  }
}

// ---------- account and my games ----------

let webSignIn = null; // null = unknown, true/false from GET /v1/auth/web

async function checkWebSignIn() {
  if (webSignIn !== null) return webSignIn;
  try { webSignIn = Boolean((await api('/v1/auth/web', { auth: false })).web_sign_in); }
  catch { webSignIn = false; }
  return webSignIn;
}

async function renderAccount() {
  $('signed-in').hidden = !session;
  if (session) { $('signed-out').hidden = true; $('sign-in-off').hidden = true; return; }
  const on = await checkWebSignIn();
  if (session) return;
  $('signed-out').hidden = !on;
  $('sign-in-off').hidden = on;
}

$('sign-in').addEventListener('click', signIn);
$('access-code').addEventListener('keydown', e => { if (e.key === 'Enter') signIn(); });

async function signIn() {
  const code = $('access-code').value.trim();
  $('sign-in-error').textContent = '';
  if (!code) { $('sign-in-error').textContent = 'Enter the access code.'; return; }
  $('sign-in').disabled = true;
  try {
    const res = await api('/v1/auth/web', {
      method: 'POST', auth: false, body: { access_code: code, device_key: deviceKey() },
    });
    $('access-code').value = '';
    setSession({ token: res.access_token, subject: res.subject, expiresAt: Date.now() + res.expires_in * 1000 });
    mine.stale = true;
    toast('Signed in. You can make and post games now.');
    loadMine();
  } catch (err) {
    $('sign-in-error').textContent = err.message;
  } finally {
    $('sign-in').disabled = false;
  }
}

$('sign-out').addEventListener('click', () => {
  setSession(null);
  $('mine-list').replaceChildren();
  toast('Signed out on this phone.');
});

const mine = { stale: true, loading: false };

const STATUS_TEXT = {
  generating: 'Being made…',
  failed: "Couldn't be made",
  draft: 'Draft',
};

async function loadMine() {
  const list = $('mine-list');
  if (!session) {
    list.replaceChildren(el('p', { class: 'hint', text: 'Sign in to see the games you make on this phone.' }));
    return;
  }
  if (mine.loading || !mine.stale) return;
  mine.loading = true;
  try {
    const data = await api('/v1/users/me/projects?limit=50');
    const projects = data.projects || [];
    mine.stale = false;
    if (projects.length === 0) {
      list.replaceChildren(el('p', { class: 'hint', text: 'Nothing yet. Tap Make to create your first game.' }));
      return;
    }
    list.replaceChildren(...projects.map(renderMineItem));
  } catch (err) {
    list.replaceChildren(el('p', { class: 'error', text: err.message }));
  } finally {
    mine.loading = false;
  }
}

function renderMineItem(p) {
  const poster = safeImageURL(p.preview_poster_url);
  const ready = p.status === 'ready';
  const posted = Boolean(p.published_version);
  let state = STATUS_TEXT[p.status] || '';
  if (p.status === 'generating' && p.posts_when_ready) state = 'Being made, then posted';
  if (ready) {
    if (!posted || p.visibility !== 'public') state = 'Only you can see it';
    else if (p.moderation_status === 'pending') state = 'Posted, waiting for review';
    else if (p.moderation_status === 'rejected') state = 'Not shown in the feed';
    else state = 'In the feed';
  }
  const actions = el('div', { class: 'actions' });
  if (ready) actions.append(el('a', { class: 'btn small', href: playURL(p.game_id), style: 'display:inline-flex;align-items:center;text-decoration:none', text: '▶ Play' }));
  if (ready && !posted) {
    const postBtn = el('button', { class: 'btn small', type: 'button', text: 'Post' });
    postBtn.addEventListener('click', () => publishGame(p.game_id, {
      remixParentId: p.remix_parent_id || '', button: postBtn,
    }));
    actions.append(postBtn);
  }
  return el('div', { class: 'mine-item' },
    poster ? el('img', { class: 'thumb', src: poster, alt: '', loading: 'lazy' })
      : el('div', { class: 'thumb', 'aria-hidden': 'true', text: placeholderFor(p.game_id) }),
    el('div', { class: 'meta' },
      el('div', { class: 'name', text: p.title || 'Untitled game' }),
      el('div', { class: 'state', text: state })),
    actions);
}

// ---------- start ----------

renderMake();
showTab(location.hash.slice(1) || 'feed');
