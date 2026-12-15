#!/usr/bin/env node
// Gate for generated recipe games: every game in an exported inventory must
// pass the browser probe, and every game whose recipe scores (catch, dodge,
// and the tap genre's pop and whack) must show a score change while the
// probe plays it. A survive game scores
// by time alone, so its first reward is not required.
//
//   node recipe-games-check.mjs <probe-report.json> <inventory-dir>
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

// inventoryGames returns [{gameId, mechanic, genre}] for every exported game.
export function inventoryGames(dir) {
  const games = [];
  for (const name of readdirSync(dir).sort()) {
    const manifestPath = join(dir, name, 'manifest.json');
    const irPath = join(dir, name, 'game-ir.json');
    if (!existsSync(manifestPath) || !existsSync(irPath)) continue;
    const manifest = JSON.parse(readFileSync(manifestPath, 'utf8'));
    const ir = JSON.parse(readFileSync(irPath, 'utf8'));
    const tags = (ir.metadata && ir.metadata.tags) || [];
    const tag = tags.find((t) => typeof t === 'string' && t.startsWith('mechanic:'));
    const genreTag = tags.find((t) => typeof t === 'string' && t.startsWith('genre:'));
    games.push({
      gameId: manifest.game_id,
      mechanic: tag ? tag.slice('mechanic:'.length) : '',
      genre: genreTag ? genreTag.slice('genre:'.length) : '',
    });
  }
  return games;
}

// checkRecipeGames returns a list of problems; empty means the gate passes.
export function checkRecipeGames(report, games) {
  const problems = [];
  if (!games.length) problems.push('the inventory has no generated games');
  const byId = new Map(((report && report.games) || []).map((g) => [g.gameId, g]));
  for (const { gameId, mechanic } of games) {
    const played = byId.get(gameId);
    if (!played) {
      problems.push(`${gameId}: not played`);
      continue;
    }
    if (!mechanic) problems.push(`${gameId}: no mechanic tag, so not a recipe game`);
    if (played.verdict !== 'PASS') {
      const failing = (played.checks || []).filter((c) => c.status === 'fail').map((c) => c.checkId);
      problems.push(`${gameId} (${mechanic}): verdict ${played.verdict}${failing.length ? ` [${failing.join(', ')}]` : ''}`);
    }
    if (mechanic && mechanic !== 'survive') {
      const reward = (played.checks || []).find((c) => c.checkId === 'hook.first_reward');
      const ms = reward && reward.actual && reward.actual.firstRewardMs;
      if (typeof ms !== 'number') {
        problems.push(`${gameId} (${mechanic}): no score change seen while playing (${reward ? reward.evidence : 'no first_reward check'})`);
      }
    }
  }
  return problems;
}

if (import.meta.url === pathToFileURL(process.argv[1] || '').href) {
  const [reportPath, dir] = process.argv.slice(2);
  if (!reportPath || !dir) {
    console.error('usage: recipe-games-check.mjs <probe-report.json> <inventory-dir>');
    process.exit(2);
  }
  const games = inventoryGames(dir);
  const problems = checkRecipeGames(JSON.parse(readFileSync(reportPath, 'utf8')), games);
  for (const { gameId, mechanic, genre } of games) console.log(`${gameId}\t${genre}\t${mechanic}`);
  if (problems.length) {
    for (const p of problems) console.error(`::error::${p}`);
    process.exit(1);
  }
  console.log(`all ${games.length} generated recipe games played and scored`);
}
