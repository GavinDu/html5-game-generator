// The review screen (/review, see internal/api/review.go). Everything a
// creator wrote is untrusted: it is only ever set as text, never as markup.
// The password goes to the server once and is not kept here.

const main = document.getElementById('main');
const sheet = document.getElementById('sheet');
const toast = document.getElementById('toast');

let items = []; // what waits for a first decision, oldest first
let shown = []; // what everyone can see now
let hidden = []; // taken down, or paused by the server
let counts = {};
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
const waits = item => item.kind === 'comic' || item.post_status === 'pending';
const isDown = (item, status) => status === 'rejected' || status === 'quarantined' || Boolean(item.quarantined) && status !== 'pending';
const reports = item => item.reports || [];
const kindName = item => item.kind === 'comic' ? 'Comic waiting' : waits(item) ? (ownComic(item) ? 'New game and comic' : 'New game')
  : reports(item).some(r => r.appeal) ? 'Its creator asks to have it back' : reports(item).length ? 'Reported'
  : item.post_status === 'rejected' || item.post_status === 'quarantined' ? 'Taken down' : item.quarantined ? 'Paused after errors' : 'Public';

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
  items = []; shown = []; hidden = []; decided = [];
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
  try {
    const all = await api('GET', '/v1/moderation/queue');
    items = all.items; shown = all.public; hidden = all.hidden;
    counts = { shown: all.public_count, hidden: all.hidden_count };
  } catch (err) {
    if (signedOut(err)) { signIn(null, 'Please sign in again.'); return; }
    if (main.querySelector('#list')) { say("Couldn't refresh. " + (err.status === 0 ? explain(err) : 'Try again.')); return; }
    show(el('h1', { text: 'Review' }), el('p', { class: 'error', role: 'alert', text: "Couldn't load the games. Try again." }),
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

function section(title, id, list, total = list.length) {
  // What was just decided is listed once, above.
  const rest = list.filter(i => !decided.some(d => d.item.kind === i.kind && d.item.game_id === i.game_id));
  if (!rest.length) return [];
  return [el('h2', { class: 'section', text: `${title} (${total - (list.length - rest.length)})` }),
    el('ul', { class: 'rows', id }, ...rest.map(i => row(i))),
    total > list.length && el('p', { class: 'muted', text: `Only ${list.length} of these are listed.` })];
}

function render() {
  const wanted = decodeURIComponent(location.hash.slice(1));
  const item = [...items, ...shown, ...hidden].find(i => key(i) === wanted);
  const past = decided.find(d => key(d.item) === wanted);
  if (item) { detail(item, { status: item.post_status || 'approved', comic: ownComic(item)?.status }, waits(item) ? '' : past?.label); return; }
  if (past) { detail(past.item, past, past.label); return; }
  if (wanted) history.replaceState(null, '', '/review');
  const reported = [...shown, ...hidden].filter(i => reports(i).length).length;
  show(el('div', { class: 'bar' },
    el('h1', { id: 'list', text: items.length ? `${items.length} waiting` : reported ? `${reported} to look at` : 'Review' }),
    el('button', { type: 'button', class: 'quiet', text: 'Refresh', onclick: load }),
    el('button', { type: 'button', class: 'quiet', id: 'sign-out', text: 'Sign out', onclick: signOut })),
  items.length > 0 && el('ul', { class: 'rows', id: 'waiting' }, ...items.map(i => row(i))),
  !items.length && !reported && el('div', { class: 'card', id: 'empty' }, el('h2', { text: 'Nothing needs you' }),
    el('p', { class: 'muted', text: 'Games and comics go public as soon as their creators publish them. You can take any of them down here.' })),
  decided.length > 0 && el('h2', { class: 'section', text: 'You just decided' }),
  decided.length > 0 && el('ul', { class: 'rows', id: 'decided' }, ...decided.map(d => row(d.item, d.label))),
  ...section('Public now', 'public', shown, counts.shown), ...section('Hidden', 'hidden', hidden, counts.hidden));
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

// was is where the game and its comic stand: pending, approved or rejected.
function detail(item, was, label) {
  const comic = item.comic;
  const flags = [...new Set(item.flags || [])].map(f => FLAGS[f] || 'something risky');
  const facts = [...fact('Their idea', item.idea), ...fact('Caption', item.caption),
    ...fact('Topics', (item.topics || []).map(t => '#' + t).join(' ')), ...fact('Why they made it', comic?.why)];
  const pictures = (comic?.panels || []).filter(p => p.image_url).length;
  const status = item.kind === 'comic' ? was.comic : was.status;
  const waiting = status === 'pending', down = isDown(item, status);
  let n = 0;
  show(el('div', { class: 'bar' }, el('button', { type: 'button', class: 'quiet', id: 'back', text: '‹ All games', onclick: toList })),
    el('span', { class: 'kind', text: label || kindName(item) }),
    el('h1', { id: 'title', tabindex: '-1', text: item.title }),
    el('p', { class: 'muted', text: `${by(item)} · ${when(item.sent_at)}` }),
    ...reports(item).map(r => el('p', { class: 'note report', text: `${r.appeal ? 'Its creator wrote' : 'A player reported it'}: “${r.reason}”` })),
    flags.length > 0 && el('p', { class: 'note', text: `The word check matched: ${flags.join(', ')}. Read the words with care.` }),
    item.quarantined && el('p', { class: 'note', text: 'This game was paused, for example after errors. Play it before you put it back.' }),
    item.kind === 'comic' && item.post_status === 'pending' && el('p', { class: 'note', text: 'The game itself is still waiting too. This comic shows once both are approved.' }),
    item.kind === 'comic' && item.post_status === 'rejected' && el('p', { class: 'note', text: 'The game itself was taken down, so this comic stays hidden either way.' }),
    facts.length > 0 && el('dl', { class: 'facts' }, ...facts),
    el('a', { class: 'play', id: 'play', href: item.play_url, text: '▶ Play the game' }),
    comic && el('h2', { text: ownComic(item) ? 'Their comic' : 'How the feed shows it' }),
    comic && !ownComic(item) && el('p', { class: 'muted', text: 'Drawn from the game itself.' }),
    comic && el('div', { class: 'comic', id: 'comic' }, ...comic.panels.map(p => panelView(p, p.image_url ? ++n : 0, pictures))),
    el('div', { class: 'decide' }, el('div', {},
      reports(item).length > 0 && el('button', { type: 'button', id: 'keep', text: down ? 'Keep it down' : 'Keep it up', onclick: () => keep(item, down) }),
      !down && el('button', { type: 'button', class: 'reject', id: 'reject', text: waiting ? 'Reject' : 'Take down', onclick: () => rejectSheet(item, was) }),
      (waiting || down) && el('button', { type: 'button', class: 'primary', id: 'approve', text: waiting ? 'Approve' : 'Put it back', onclick: () => approveSheet(item, was) }))));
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

function approveSheet(item, was) {
  const problem = unseen();
  if (problem) { say(problem); return; }
  const own = ownComic(item);
  const back = (item.kind === 'comic' ? was.comic : was.status) !== 'pending';
  const label = back ? 'Put back' : 'Approved';
  const photos = own ? own.panels.filter(p => p.kind === 'photo').length : 0;
  const pictures = photos === 1 ? 'the photo in it' : photos ? `the ${photos} photos in it` : 'its words';
  openSheet(el('h2', { id: 'sheet-title', text: 'Make this public?' }),
    el('p', { text: item.kind === 'comic' ? `Everyone will be able to see this comic, with ${pictures}.`
      : own ? `Everyone will be able to play the game and see its comic, with ${pictures}.` : 'Everyone will be able to play this game.' }),
    el('button', { type: 'button', class: 'primary', id: 'confirm-approve',
      text: `${back ? 'Put back' : 'Approve'} the ${item.kind === 'comic' ? 'comic' : own ? 'game and comic' : 'game'}`,
      onclick: () => decide(item, was, { status: 'approved', label }) }),
    item.kind === 'post' && own && el('button', { type: 'button', id: 'approve-game-only', text: `${back ? 'Put back' : 'Approve'} only the game`,
      onclick: () => decide(item, was, { status: 'approved', label: `${label} without the comic`, comic: 'rejected' }) }));
}

function rejectSheet(item, was) {
  const up = (item.kind === 'comic' ? was.comic : was.status) !== 'pending';
  const own = ownComic(item);
  const label = up ? 'Taken down' : 'Rejected';
  const note = el('textarea', { id: 'reason-note', rows: 2, maxlength: 200, 'aria-label': 'Add a few words (optional)', placeholder: 'Add a few words (optional)' });
  const choose = choice => {
    const reason = sheet.querySelector('input[name=reason]:checked')?.value;
    if (!reason) { sheetError('Pick a reason first.'); return; }
    const words = note.value.trim();
    decide(item, was, { reason: words ? `${reason}: ${words}` : reason, ...choice });
  };
  const what = item.kind === 'comic' ? 'comic' : 'game';
  openSheet(el('h2', { id: 'sheet-title', text: up ? `Take this ${what} down?` : `Reject this ${what}?` }),
    el('p', { class: 'muted', text: item.kind === 'comic' ? 'It stays hidden, and the game keeps the comic drawn from it. The reason goes in your review record.'
      : `${up ? 'It disappears for everyone but its creator, at once.' : 'It stays hidden from everyone but its creator.'} The creator may be able to read the reason.` }),
    el('fieldset', { class: 'reasons', 'aria-label': 'Reason', onchange: () => sheetError('') }, ...REASONS.map((reason, i) =>
      el('label', {}, el('input', { type: 'radio', name: 'reason', value: reason, id: `reason-${i}` }), reason))),
    note,
    el('button', { type: 'button', class: 'reject', id: 'confirm-reject', text: up ? `Take down the ${what}` : 'Reject',
      onclick: () => choose({ status: 'rejected', label }) }),
    up && item.kind === 'post' && own?.status === 'approved' && el('button', { type: 'button', class: 'reject', id: 'reject-comic-only', text: 'Take down only the comic',
      onclick: () => choose({ status: was.status, comic: 'rejected', label: 'Comic taken down' }) }));
}

function sheetError(message) {
  const error = document.getElementById('sheet-error');
  error.textContent = message;
  error.hidden = !message;
}

async function closeReports(item, reason) {
  for (const r of reports(item)) await api('POST', `/v1/moderation/reports/${encodeURIComponent(r.id)}/resolve?reason=${encodeURIComponent(reason)}`);
}

// A look that changes nothing closes the reports, so they stop asking.
async function keep(item, down) {
  try { await closeReports(item, down ? 'Kept down' : 'Kept up'); } catch (err) {
    if (signedOut(err)) signIn(null, 'Please sign in again, then check this one.'); else say(explain(err));
    return;
  }
  history.replaceState(null, '', '/review');
  await load();
  say(down ? 'It stays hidden.' : 'It stays public.');
}

async function decide(item, was, choice) {
  const path = `/v1/games/${encodeURIComponent(item.game_id)}`;
  const own = ownComic(item);
  const comicStatus = choice.comic || choice.status;
  // A sample game that ships with the server never had a status.
  const onPost = () => api('POST', `${path}/moderation`, { status: choice.status, from: item.post_status ? was.status : '', reason: choice.reason || '' });
  const onComic = () => api('POST', `${path}/comic/moderation`,
    { status: comicStatus, revision: own.revision, from: was.comic, reason: choice.reason || '' });
  let steps = [onComic];
  if (item.kind === 'post') {
    // Deciding on a waiting post decides on the comic it came with.
    const together = was.status === 'pending' && was.comic === 'pending' && comicStatus === choice.status;
    steps = [(choice.status !== was.status || item.quarantined) && onPost, own && comicStatus !== was.comic && !together && onComic].filter(Boolean);
    // Hide first, show last: nothing is public for a moment by mistake.
    if (choice.status !== 'rejected') steps.reverse();
  }
  if (reports(item).length) steps.push(() => closeReports(item, choice.label));
  let saved = false; // whether the first of several steps went through
  for (const button of sheet.querySelectorAll('button')) button.disabled = true;
  try {
    for (const step of steps) { await step(); saved = true; }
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
  const done = { ...item, quarantined: false, post_status: item.kind === 'post' ? choice.status : item.post_status, reports: [] };
  decided = [{ item: done, status: choice.status, comic: comicStatus, label: choice.label }, ...decided.filter(d => key(d.item) !== key(item))];
  history.replaceState(null, '', '/review');
  await load();
  say(choice.status === 'rejected' ? `${choice.label}. It ${item.kind === 'comic' || was.status === 'pending' ? 'stays' : 'is'} hidden.`
    : choice.comic === 'rejected' && was.status !== 'pending' ? 'The comic is hidden. The game stays public.'
    : item.kind === 'comic' && item.post_status !== 'approved' ? 'Approved. It shows once the game is approved too.' : `${choice.label}. It's public now.`);
}

addEventListener('hashchange', () => { if (main.querySelector('#list, #title')) render(); });
start();
