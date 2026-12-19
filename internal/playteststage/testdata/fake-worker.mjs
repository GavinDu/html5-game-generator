#!/usr/bin/env node
// Stand-in for tools/playtest/probe.mjs in unit tests: it fetches the
// staged game's package from --base (proving the stage serves it) and
// prints a worker report. FAKE_WORKER_MODE picks the outcome:
// pass (default), noreward, blank.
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
const pass = (checkId, actual) => ({ checkId, status: 'pass', evidence: 'ok', ...(actual ? { actual } : {}) });
const checks = [pass('playtest.boot_clean'), pass('playtest.render_nonblank'), pass('simulation.no_softlock')];
let verdict = 'PASS';
if (mode === 'pass') checks.push(pass('hook.first_reward', { firstRewardMs: 900 }));
if (mode === 'noreward') checks.push({ checkId: 'hook.first_reward', status: 'skip', evidence: 'no score change' });
if (mode === 'blank') {
  checks[1] = { checkId: 'playtest.render_nonblank', status: 'fail', evidence: 'stage is blank' };
  verdict = 'FAIL';
}
process.stdout.write(JSON.stringify({ base, browser, games: [{ gameId, verdict, checks }] }));
process.exit(verdict === 'PASS' ? 0 : 1);
