import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtempSync, mkdirSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { inventoryGames, checkRecipeGames } from './recipe-games-check.mjs';

function inventory(games) {
  const dir = mkdtempSync(join(tmpdir(), 'recipe-inv-'));
  for (const [id, mechanic, genre] of games) {
    mkdirSync(join(dir, id));
    writeFileSync(join(dir, id, 'manifest.json'), JSON.stringify({ game_id: id }));
    const tags = mechanic ? ['generated', 'recipe:v1', `mechanic:${mechanic}`] : ['generated'];
    if (genre) tags.push(`genre:${genre}`);
    writeFileSync(join(dir, id, 'game-ir.json'), JSON.stringify({ metadata: { tags } }));
  }
  return dir;
}
const rewarded = { checkId: 'hook.first_reward', status: 'pass', actual: { firstRewardMs: 1200 } };
const noReward = { checkId: 'hook.first_reward', status: 'skip', evidence: 'game ended before any score change was observed', actual: null };

test('reads game ids, genres and mechanics from an exported inventory', () => {
  const games = inventoryGames(inventory([['gen-a', 'dodge', 'falling'], ['gen-b', 'catch'], ['gen-c', ''], ['gen-d', 'pop', 'tap']]));
  assert.deepEqual(games, [
    { gameId: 'gen-a', mechanic: 'dodge', genre: 'falling' },
    { gameId: 'gen-b', mechanic: 'catch', genre: '' },
    { gameId: 'gen-c', mechanic: '', genre: '' },
    { gameId: 'gen-d', mechanic: 'pop', genre: 'tap' },
  ]);
});

test('a tap game that never scores fails the gate', () => {
  const games = [{ gameId: 't', mechanic: 'whack', genre: 'tap' }];
  const report = { games: [{ gameId: 't', verdict: 'PASS', checks: [noReward] }] };
  assert.match(checkRecipeGames(report, games).join('\n'), /t \(whack\): no score change/);
});

test('passes when every game passes and scoring games scored', () => {
  const games = [{ gameId: 'a', mechanic: 'dodge' }, { gameId: 's', mechanic: 'survive' }];
  const report = { games: [
    { gameId: 'a', verdict: 'PASS', checks: [rewarded] },
    { gameId: 's', verdict: 'PASS', checks: [noReward] },
  ] };
  assert.deepEqual(checkRecipeGames(report, games), []);
});

test('flags unplayed, failed, unscored and untagged games', () => {
  const games = [
    { gameId: 'missing', mechanic: 'catch' },
    { gameId: 'failed', mechanic: 'catch' },
    { gameId: 'quiet', mechanic: 'dodge' },
    { gameId: 'legacy', mechanic: '' },
  ];
  const report = { games: [
    { gameId: 'failed', verdict: 'FAIL', checks: [{ checkId: 'playtest.boot_clean', status: 'fail' }, rewarded] },
    { gameId: 'quiet', verdict: 'PASS', checks: [noReward] },
    { gameId: 'legacy', verdict: 'PASS', checks: [] },
  ] };
  const problems = checkRecipeGames(report, games);
  assert.equal(problems.length, 4);
  assert.match(problems[0], /missing: not played/);
  assert.match(problems[1], /failed \(catch\): verdict FAIL \[playtest.boot_clean\]/);
  assert.match(problems[2], /quiet \(dodge\): no score change/);
  assert.match(problems[3], /legacy: no mechanic tag/);
});

test('an empty inventory fails', () => {
  assert.deepEqual(checkRecipeGames({ games: [] }, []), ['the inventory has no generated games']);
});
