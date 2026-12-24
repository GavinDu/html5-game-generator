// Opens the game named after # and answers the player's requests from this
// page's own files.
const name = /^#(sort|grow|run)$/.exec(location.hash)?.[1] ?? 'sort';
const kept = new Map();
const box = (() => { try { return window['localStorage']; } catch { return null; } })();
const store = {
  getItem(k) { try { return box.getItem(k); } catch { return kept.get(k) ?? null; } },
  setItem(k, v) { try { box.setItem(k, v); } catch { kept.set(k, String(v)); } },
  removeItem(k) { try { box.removeItem(k); } catch { kept.delete(k); } },
};
const real = window.fetch.bind(window);
const { pack, files } = await (await real(`games/${name}.json`)).json();
globalThis.__game = { store, page: new URL(`https://game.local/player?game=${encodeURIComponent(pack.gameId)}&presentation=play&probe=1`) };
window.fetch = async (url, options) => {
  const { hostname, pathname } = new URL(url, 'https://game.local/');
  if (hostname !== 'game.local') return real(url, options);
  if (pathname.endsWith('/package')) return new Response(JSON.stringify(pack), { headers: { 'content-type': 'application/json' } });
  const file = files[pathname.slice('/asset/'.length)];
  if (!file) return new Response('{}', { status: 404, headers: { 'content-type': 'application/json' } });
  return new Response(Uint8Array.from(atob(file[1]), (c) => c.charCodeAt(0)), { headers: { 'content-type': file[0] } });
};
try { Object.defineProperty(navigator, 'sendBeacon', { value: () => true }); } catch { /* fine */ }
document.title = pack.ir.game.title;
await import('./runtime.js');
