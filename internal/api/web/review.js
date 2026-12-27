// The review screen (/review, see internal/api/review.go). Everything a
// creator wrote is untrusted: it is only ever set as text, never as markup.
// The password goes to the server once and is not kept here.

const main = document.getElementById('main');
const sheet = document.getElementById('sheet');
const toast = document.getElementById('toast');

let items = [];
let decided = []; // decisions made since the page was opened, newest first
let listScroll = 0;

const REASONS = ['Unkind or unsafe for children', 'Shows someone who may not want to be shown', 'Private information',
  "Someone else's work", "The game doesn't work", 'Something else'];
const FLAGS = {
  self_harm_risk: 'self-harm', sexual_exploitation_risk: 'sexual content', violent_instruction_risk: 'weapons or violence',
  grooming_risk: 'asking a child to keep a secret', sensitive_personal_data_risk: 'passwords or personal numbers',
};

function el(tag, props = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(props)) {
    if (value === undefined || value === false) continue;
    if (key === 'text') node.textContent = value;
    else if (key.startsWith('on')) node.addEventListener(key.slice(2), value);
    else node.setAttribute(key, value === true ? '' : value);
  }
  node.append(...children.filter(Boolean));
  return node;
}

class Refused extends Error {
  constructor(status, body) { super(body?.message || ''); this.status = status; this.code = body?.error; }
}

async function api(method, path, body) {
  let res;
  try {
    res = await fetch(path, {
      method, cache: 'no-store', credentials: 'same-origin', redirect: 'error',
      headers: { 'X-Review-Page': '1', ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body && JSON.stringify(body),
    });
  } catch { throw new Refused(0); }
  const data = await res.json().catch(() => null);
  if (!res.ok) throw new Refused(res.status, data);
  return data;
}

const signedOut = err => err.status === 401 || err.status === 403;

function explain(err) {
  if (err.status === 0) return "Couldn't reach the server. Check your connection and try again.";
  if (err.status === 503) return "The server couldn't record the decision, so nothing changed. Try again in a moment.";
  return 'Something went wrong and nothing changed. Try again.';
}

function say(message) {
  toast.textContent = message;
  toast.hidden = false;
  clearTimeout(say.timer);
  say.timer = setTimeout(() => { toast.hidden = true; }, 5000);
}

function when(iso) {
  const minutes = Math.round((Date.now() - new Date(iso)) / 60000);
  if (minutes < 1) return 'just now';
  if (minutes < 60) return `${minutes} min ago`;
  if (minutes < 60 * 24) return `${Math.round(minutes / 60)} hr ago`;
  return new Date(iso).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

const by = item => item.creator.display_name || 'A creator with no name';
const key = item => `${item.kind}/${item.game_id}/${item.comic?.revision || 0}`;
// A comic its creator made, which needs a review; the server draws others itself.
const ownComic = item => item.comic?.source === 'author' ? item.comic : null;
const kindName = item => item.kind === 'comic' ? 'Comic' : ownComic(item) ? 'New game and comic' : 'New game';

function show(...nodes) {
  main.replaceChildren(...nodes.filter(Boolean));
  main.classList.remove('deciding');
}

// Signing in

async function start() {
  let session;
  try { session = await api('GET', '/v1/moderation/session'); } catch (err) {
    show(el('h1', { text: 'Review' }), el('p', { class: 'error', role: 'alert', text: explain(err) }),
      el('button', { type: 'button', text: 'Try again', onclick: start }));
    return;
  }
  if (session.signed_in) await load(); else signIn(session);
}

function signIn(session, message = '') {
  items = []; decided = [];
  if (sheet.open) sheet.close();
  if (session && !session.long_enough) {
    show(el('div', { class: 'bar' }, el('h1', { text: 'Review' })), el('div', { class: 'card', id: 'not-set-up' },
      el('h2', { text: session.configured ? 'The password is too short' : 'No password is set yet' }),
      el('p', { text: 'On the server, set DQ_MODERATION_TOKEN to a long random value of at least 12 characters, republish, then open this page again.' }),
      el('button', { type: 'button', class: 'wide', text: 'Check again', onclick: start })));
    return;
  }
  const password = el('input', { id: 'password', type: 'password', name: 'password', autocomplete: 'current-password', required: true });
  const error = el('p', { class: 'error', id: 'sign-in-error', role: 'alert', text: message, hidden: !message });
  const button = el('button', { class: 'primary wide', id: 'sign-in', text: 'Sign in' });
  const form = el('form', { class: 'card', onsubmit: async event => {
    event.preventDefault();
    button.disabled = true;
    try {
      await api('POST', '/v1/moderation/session', { password: password.value });
      password.value = '';
      await load();
    } catch (err) {
      error.hidden = false;
      error.textContent = err.code === 'wrong_password' ? "That password isn't right." :
        err.code === 'too_many_attempts' ? 'Too many wrong passwords. Try again in 10 minutes.' :
        err.status === 0 ? explain(err) : "Couldn't sign in. Try again.";
      button.disabled = false;
    }
  } },
  // Gives the phone's password manager a name to save the password under.
  el('input', { type: 'text', name: 'username', autocomplete: 'username', value: 'reviewer', hidden: true }),
  el('label', { for: 'password', text: 'Moderation password' }), password, error, button,
  el('p', { class: 'muted', text: 'You stay signed in on this device for 12 hours.' }));
  show(el('div', { class: 'bar' }, el('h1', { text: 'Review' })), form);
}

async function signOut() {
  try { await api('DELETE', '/v1/moderation/session'); } catch (err) { say("Couldn't sign out. " + explain(err)); return; }
  history.replaceState(null, '', '/review');
  signIn();
}

// The list

async function load() {
  try { items = (await api('GET', '/v1/moderation/queue')).items; } catch (err) {
    if (signedOut(err)) { signIn(null, 'Please sign in again.'); return; }
    if (main.querySelector('#list')) { say("Couldn't refresh. " + (err.status === 0 ? explain(err) : 'Try again.')); return; }
    show(el('h1', { text: 'Review' }), el('p', { class: 'error', role: 'alert', text: "Couldn't load what's waiting. Try again." }),
      el('button', { type: 'button', text: 'Try again', onclick: load }));
    return;
  }
  render();
}

function thumb(item) {
  const src = item.comic?.panels.find(p => p.image_url)?.image_url || item.poster_url;
  if (!src) return el('span', { class: 'thumb' });
  const img = el('img', { class: 'thumb', src, alt: '', loading: 'lazy' });
  img.addEventListener('error', () => img.replaceWith(el('span', { class: 'thumb' })));
  return img;
}

function row(item, status) {
  return el('li', {}, el('button', { type: 'button', 'data-item': key(item), onclick: () => { listScroll = scrollY; location.hash = key(item); } },
    thumb(item), el('span', { class: 'words' },
      el('span', { class: 'kind', text: status || kindName(item) }), el('strong', { text: item.title }),
      el('span', { class: 'muted', text: `${by(item)} · ${when(item.sent_at)}` }))));
}

function render() {
  const wanted = decodeURIComponent(location.hash.slice(1));
  const past = decided.find(d => key(d.item) === wanted);
  const item = items.find(i => key(i) === wanted) || past?.item;
  if (item) { detail(item, past); return; }
  if (wanted) history.replaceState(null, '', '/review');
  show(el('div', { class: 'bar' },
    el('h1', { id: 'list', text: items.length ? `${items.length} waiting` : 'Review' }),
    el('button', { type: 'button', class: 'quiet', text: 'Refresh', onclick: load }),
    el('button', { type: 'button', class: 'quiet', id: 'sign-out', text: 'Sign out', onclick: signOut })),
  items.length ? el('ul', { class: 'rows', id: 'waiting' }, ...items.map(i => row(i)))
    : el('div', { class: 'empty', id: 'empty' }, el('h2', { text: 'Nothing is waiting' }),
      el('p', { class: 'muted', text: 'New games and comics show up here when someone posts them.' })),
  decided.length && el('h2', { class: 'section', text: 'You just decided' }),
  decided.length && el('ul', { class: 'rows', id: 'decided' }, ...decided.map(d => row(d.item, d.label))));
  scrollTo(0, listScroll);
}

// One game or comic

function panelView(panel, number, total) {
  const figure = el('figure', { class: 'panel' });
  if (panel.image_url) {
    const img = el('img', { src: panel.image_url, alt: `Picture ${number} of ${total}`, 'data-seen': true });
    img.addEventListener('error', () => img.replaceWith(el('p', { class: 'missing', 'data-missing': true, text: "This picture didn't load." })));
    figure.append(img);
  }
  if (panel.text) {
    figure.append(el('figcaption', { class: panel.speech && 'speech' }, panel.text,
      panel.from === 'ai' && el('small', { text: 'Written by the generator' })));
  }
  return figure;
}

function fact(name, value) {
  return value ? [el('dt', { text: name }), el('dd', { text: value })] : [];
}

function detail(item, past) {
  const comic = item.comic;
  const flags = [...new Set(item.flags || [])].map(f => FLAGS[f] || 'something risky');
  const facts = [...fact('Their idea', item.idea), ...fact('Caption', item.caption),
    ...fact('Topics', (item.topics || []).map(t => '#' + t).join(' ')), ...fact('Why they made it', comic?.why)];
  const pictures = (comic?.panels || []).filter(p => p.image_url).length;
  let n = 0;
  show(el('div', { class: 'bar' }, el('button', { type: 'button', class: 'quiet', id: 'back', text: '‹ All waiting', onclick: toList })),
    el('span', { class: 'kind', text: past ? past.label : kindName(item) }),
    el('h1', { id: 'title', tabindex: '-1', text: item.title }),
    el('p', { class: 'muted', text: `${by(item)} · sent ${when(item.sent_at)}` }),
    flags.length > 0 && el('p', { class: 'note', text: `The word check matched: ${flags.join(', ')}. Read the words with care.` }),
    item.quarantined && el('p', { class: 'note', text: 'This game was paused, for example after errors. Play it before you approve it.' }),
    item.kind === 'comic' && item.post_status === 'pending' && el('p', { class: 'note', text: 'The game itself is still waiting too. This comic shows once both are approved.' }),
    item.kind === 'comic' && item.post_status === 'rejected' && el('p', { class: 'note', text: 'The game itself was rejected, so this comic stays hidden either way.' }),
    facts.length > 0 && el('dl', { class: 'facts' }, ...facts),
    el('a', { class: 'play', id: 'play', href: item.play_url, text: '▶ Play the game' }),
    comic && el('h2', { text: ownComic(item) ? 'Their comic' : 'How the feed shows it' }),
    comic && !ownComic(item) && el('p', { class: 'muted', text: 'Drawn from the game, because they made no comic of their own.' }),
    comic && el('div', { class: 'comic', id: 'comic' }, ...comic.panels.map(p => panelView(p, p.image_url ? ++n : 0, pictures))),
    el('div', { class: 'decide' }, el('div', {},
      past?.status !== 'rejected' && el('button', { type: 'button', class: 'reject', id: 'reject', text: past ? 'Reject instead' : 'Reject', onclick: () => rejectSheet(item, past) }),
      past?.status !== 'approved' && el('button', { type: 'button', class: 'primary', id: 'approve', text: past ? 'Approve instead' : 'Approve', onclick: () => approveSheet(item, past) }))));
  main.classList.add('deciding');
  document.getElementById('title').focus({ preventScroll: true });
  scrollTo(0, 0);
}

function toList() {
  if (location.hash) history.replaceState(null, '', '/review');
  render();
}

function openSheet(...nodes) {
  const error = el('p', { class: 'error', id: 'sheet-error', role: 'alert', hidden: true });
  const form = el('form', { onsubmit: event => event.preventDefault() }, ...nodes, error,
    el('button', { type: 'button', class: 'quiet', text: 'Cancel', onclick: () => sheet.close() }));
  sheet.replaceChildren(form);
  sheet.showModal();
}

// An approval must never cover a picture the reviewer didn't get to see.
function unseen() {
  if (main.querySelector('[data-missing]')) return "A picture didn't load. Go back, refresh and open this again before you approve it.";
  if ([...main.querySelectorAll('img[data-seen]')].some(img => !img.complete || !img.naturalWidth)) return 'The pictures are still loading. Wait a moment, then look at them all.';
  return '';
}

function approveSheet(item, past) {
  const problem = unseen();
  if (problem) { say(problem); return; }
  const own = ownComic(item);
  const photos = own ? own.panels.filter(p => p.kind === 'photo').length : 0;
  const pictures = photos === 1 ? 'the photo in it' : photos ? `the ${photos} photos in it` : 'its words';
  openSheet(el('h2', { id: 'sheet-title', text: 'Make this public?' }),
    el('p', { text: item.kind === 'comic' ? `Everyone will be able to see this comic, with ${pictures}.`
      : own ? `Everyone will be able to play the game and see its comic, with ${pictures}.` : 'Everyone will be able to play this game.' }),
    el('button', { type: 'button', class: 'primary', id: 'confirm-approve',
      text: item.kind === 'comic' ? 'Approve the comic' : own ? 'Approve the game and comic' : 'Approve the game',
      onclick: () => decide(item, past, { status: 'approved', label: 'Approved' }) }),
    item.kind === 'post' && own && el('button', { type: 'button', id: 'approve-game-only', text: 'Approve only the game',
      onclick: () => decide(item, past, { status: 'approved', label: 'Approved without the comic', comic: 'rejected' }) }));
}

function rejectSheet(item, past) {
  const note = el('textarea', { id: 'reason-note', rows: 2, maxlength: 200, 'aria-label': 'Add a few words (optional)', placeholder: 'Add a few words (optional)' });
  openSheet(el('h2', { id: 'sheet-title', text: item.kind === 'comic' ? 'Reject this comic?' : 'Reject this game?' }),
    el('p', { class: 'muted', text: item.kind === 'comic' ? 'It stays hidden, and the game keeps the comic drawn from it. The reason goes in your review record.'
      : 'It stays hidden from everyone but its creator. The creator may be able to read the reason.' }),
    el('fieldset', { class: 'reasons', 'aria-label': 'Reason', onchange: () => sheetError('') }, ...REASONS.map((reason, i) =>
      el('label', {}, el('input', { type: 'radio', name: 'reason', value: reason, id: `reason-${i}` }), reason))),
    note,
    el('button', { type: 'button', class: 'reject', id: 'confirm-reject', text: 'Reject', onclick: () => {
      const reason = sheet.querySelector('input[name=reason]:checked')?.value;
      if (!reason) { sheetError('Pick a reason first.'); return; }
      const words = note.value.trim();
      decide(item, past, { status: 'rejected', label: 'Rejected', reason: words ? `${reason}: ${words}` : reason });
    } }));
}

function sheetError(message) {
  const error = document.getElementById('sheet-error');
  error.textContent = message;
  error.hidden = !message;
}

async function decide(item, past, choice) {
  const path = `/v1/games/${encodeURIComponent(item.game_id)}`;
  const own = ownComic(item);
  const comicStatus = choice.comic || choice.status;
  const was = past || { status: 'pending', comic: 'pending' };
  const onPost = () => api('POST', `${path}/moderation`, { status: choice.status, from: was.status, reason: choice.reason || '' });
  const onComic = () => api('POST', `${path}/comic/moderation`,
    { status: comicStatus, revision: own.revision, from: was.comic, reason: choice.reason || '' });
  let saved = false; // whether the first of two decisions went through
  for (const button of sheet.querySelectorAll('button')) button.disabled = true;
  try {
    if (item.kind === 'comic') await onComic();
    // Hide first, show last: nothing is public for a moment by mistake.
    // Deciding on a waiting post decides on the comic it came with.
    else if (own && was.comic !== comicStatus && (past || comicStatus !== choice.status)) {
      const [first, second] = choice.status === 'rejected' ? [onPost, onComic] : [onComic, onPost];
      await first();
      saved = true;
      await second();
    } else await onPost();
  } catch (err) {
    if (signedOut(err)) { signIn(null, 'Please sign in again, then check this one.'); return; }
    if (saved || err.status === 409 || err.status === 404) {
      sheet.close();
      history.replaceState(null, '', '/review');
      await load();
      say(saved ? 'Only part of that was saved. Please open it again and check it.' : err.code === 'comic_changed' ? 'The creator changed this comic. Please review the new one.' : 'This was changed or decided already.');
      return;
    }
    for (const button of sheet.querySelectorAll('button')) button.disabled = false;
    sheetError(explain(err));
    return;
  }
  sheet.close();
  decided = [{ item, status: choice.status, comic: comicStatus, label: choice.label }, ...decided.filter(d => key(d.item) !== key(item))];
  history.replaceState(null, '', '/review');
  await load();
  say(choice.status === 'rejected' ? 'Rejected. It stays hidden.'
    : item.kind === 'comic' && item.post_status !== 'approved' ? 'Approved. It shows once the game is approved too.' : "Approved. It's public now.");
}

addEventListener('hashchange', () => { if (main.querySelector('#list, #title')) render(); });
start();
