#!/usr/bin/env node
// Stand-in for tools/playtest/probe.mjs in unit tests: it fetches the
// staged game's package from --base (proving the stage serves it) and
// prints a worker report. FAKE_WORKER_MODE picks the outcome:
// pass (default), noreward, blank, notrace, stale.
function arg(name) {
  const i = process.argv.indexOf('--' + name);
  return i >= 0 ? process.argv[i + 1] : '';
}
const base = arg('base');
const gameId = arg('games');
const browser = arg('browser') || 'chromium';
const mode = process.env.FAKE_WORKER_MODE || 'pass';
const res = await fetch(`${base}/v1/games/${gameId}/package`);
if (!res.ok) {
  console.error(`package returned ${res.status}`);
  process.exit(2);
}
const envelope = await res.json();
const pass = (checkId, actual) => ({ checkId, status: 'pass', evidence: 'ok', ...(actual ? { actual } : {}) });
const checks = [pass('playtest.boot_clean'), pass('playtest.render_nonblank'), pass('simulation.no_softlock')];
let verdict = 'PASS';
if (mode === 'pass') checks.push(pass('hook.first_reward', { firstRewardMs: 900 }));
if (mode === 'noreward') checks.push({ checkId: 'hook.first_reward', status: 'skip', evidence: 'no score change' });
if (mode === 'blank') {
  checks[1] = { checkId: 'playtest.render_nonblank', status: 'fail', evidence: 'stage is blank' };
  verdict = 'FAIL';
}
const game = { gameId, verdict, checks, irSha256: envelope.irSha256 };
if (mode === 'stale') game.irSha256 = 'a'.repeat(64);
if (mode !== 'notrace') {
  game.inputTrace = [
    { atMs: 40, type: 'touch_tap', x: 120, y: 300 },
    { atMs: 260, type: 'synthetic_pointer_tap', x: 180, y: 320 },
  ];
  game.inputTraceSource = 'actual-browser-worker-dispatch';
  game.inputTraceIsReplay = false;
}
process.stdout.write(JSON.stringify({ base, browser, games: [game] }));
process.exit(verdict === 'PASS' ? 0 : 1);
