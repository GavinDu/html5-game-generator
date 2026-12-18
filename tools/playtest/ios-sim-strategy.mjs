// Pure decision logic for the iPhone Simulator playtest
// (ios-sim-probe.mjs). Kept free of I/O so it can be unit-tested and so
// both drivers (Safari WebDriver touch and the injected page bot) make
// the same moves.

// scoreOf reads the first number in the HUD ("★ 3 ♥ 2" -> 3).
export function scoreOf(hud) {
  const m = /(\d+)/.exec(hud || '');
  return m ? Number(m[1]) : 0;
}

// toClient maps a world point to CSS client coordinates of the canvas.
export function toClient(rect, world, x, y) {
  return {
    x: rect.left + (x / world.w) * rect.width,
    y: rect.top + (y / world.h) * rect.height,
  };
}

// playStyle names how a game is driven, from the player's shell verdict.
export function playStyle(shell) {
  const archetype = shell?.archetype || '';
  const scheme = shell?.controlsScheme || '';
  if (archetype === 'tapper' || scheme === 'tap_target') return 'tapper';
  if (archetype === 'dodger') return 'dodger';
  if (archetype === 'catcher') return 'catcher';
  return 'sweeper';
}

// hazardThreat reports whether a hazard is falling toward column x close
// enough to hit the hero soon.
// A hazard threatens column x when it would overlap the hero there: half the
// hero's width plus half the hazard's, and a small margin (the snapshot gives
// both sizes; without them the old fixed reach applies).
function hazardThreat(hazards, x, player, reach) {
  return hazards.some((h) => {
    const r = Number.isFinite(player?.w) && Number.isFinite(h.w) ? Math.max(reach, (player.w + h.w) / 2 + 14) : reach;
    return Math.abs(h.x - x) < r && h.y < player.y + 10 && h.y > player.y - 340;
  });
}

// nextMove decides one gesture from a live state read:
//   {snap: {player, entities, world}, rect}
// It returns {kind: 'tap', x, y, holdMs, why} in client coordinates or
// {kind: 'wait', why}. `tick` alternates sweeps when nothing is on screen.
// With opts.drag (a drag_x game) steering is a finger slide from the hero
// to the target: {kind: 'drag', fromX, fromY, x, y, holdMs, why}.
export function nextMove(style, state, tick = 0, opts = {}) {
  const snap = state?.snap;
  const rect = state?.rect;
  if (!snap || !rect || !snap.world?.w || !snap.world?.h || !rect.width) {
    return { kind: 'wait', why: 'no snapshot yet' };
  }
  const world = snap.world;
  const visible = (snap.entities || []).filter((e) => e.visible !== false);
  const pickups = visible.filter((e) => e.kind === 'pickup');
  const hazards = visible.filter((e) => e.kind === 'obstacle' || e.kind === 'hazard' || e.kind === 'enemy');
  const player = snap.player;

  if (style === 'tapper') {
    // Tap the lowest pickup still on the board: it drifts away first.
    const p = pickups.filter((e) => e.y > 20 && e.y < world.h - 20).sort((a, b) => b.y - a.y)[0];
    if (!p) return { kind: 'wait', why: 'no pickup on the board' };
    const c = toClient(rect, world, p.x, p.y);
    return { kind: 'tap', x: c.x, y: c.y, holdMs: 40, why: `tap pickup ${p.id}` };
  }

  if (!player) {
    const fx = tick % 2 ? 0.75 : 0.25;
    const c = toClient(rect, world, world.w * fx, world.h * 0.85);
    return { kind: 'tap', x: c.x, y: c.y, holdMs: 160, why: 'no player in snapshot: sweep' };
  }

  // Catcher and dodger: steer toward the nearest pickup above the hero,
  // and for a dodger avoid any column a hazard is falling into.
  const reach = Math.max(40, (world.w / 390) * 60);
  const candidates = pickups
    .filter((e) => e.y <= player.y + 20 && e.y > -40)
    .sort((a, b) => b.y - a.y || Math.abs(a.x - player.x) - Math.abs(b.x - player.x));
  let targetX = null;
  let why = '';
  for (const p of candidates) {
    if (style === 'dodger' && hazardThreat(hazards, p.x, player, reach)) continue;
    targetX = p.x;
    why = `steer to pickup ${p.id}`;
    break;
  }
  if (targetX === null && style === 'dodger' && hazardThreat(hazards, player.x, player, reach)) {
    // Nothing safe to catch and a hazard is coming: move to the safest column.
    let best = player.x;
    let bestGap = -1;
    for (let i = 1; i <= 7; i++) {
      const x = (world.w * i) / 8;
      const gap = Math.min(...hazards.filter((h) => h.y < player.y + 10).map((h) => Math.abs(h.x - x)), world.w);
      if (gap > bestGap) { bestGap = gap; best = x; }
    }
    targetX = best;
    why = 'dodge to the safest column';
  }
  if (targetX === null) {
    if (style === 'dodger') return { kind: 'wait', why: 'hold position, no threat and no pickup' };
    targetX = world.w * (tick % 2 ? 0.7 : 0.3);
    why = 'no pickup: sweep';
  }
  if (Math.abs(targetX - player.x) < 6) return { kind: 'wait', why: 'already under the target' };
  const c = toClient(rect, world, targetX, player.y);
  if (opts.drag) {
    const from = toClient(rect, world, player.x, player.y);
    return { kind: 'drag', fromX: from.x, fromY: from.y, x: c.x, y: c.y, holdMs: 60, why };
  }
  return { kind: 'tap', x: c.x, y: c.y, holdMs: 40, why };
}

// summarizeChecks turns observations into the playtest check vocabulary
// used by probe.mjs and packages/game-quality-score.
export function summarizeChecks(obs) {
  const checks = [];
  const push = (checkId, status, evidence, actual = null) => checks.push({ checkId, status, evidence, actual });
  const device = obs.device || 'iPhone Simulator';
  if (obs.isShell) {
    if (obs.startMode === 'tap_to_start') {
      push('shell.start_card', obs.startCardShown ? 'pass' : 'fail',
        obs.startCardShown ? `start card shown and held play on ${device}` : `tap_to_start game showed no start card on ${device}`);
    } else {
      push('shell.start_card', obs.startCardShown ? 'fail' : 'pass',
        obs.startCardShown ? 'auto-start game showed a blocking start card' : 'auto-start game began without a blocking card');
    }
  }
  const errors = obs.errors || [];
  if (obs.booted && errors.length === 0) {
    push('playtest.boot_clean', 'pass', `booted in Mobile Safari on ${device}, 0 errors`, { frames: obs.bootFrames });
  } else {
    push('playtest.boot_clean', 'fail', obs.booted ? `errors: ${errors.slice(0, 3).join(' | ')}` : `not booted: ${obs.bootFailure || 'no probe verdict'}`);
  }
  if (!obs.booted) {
    push('playtest.render_nonblank', 'skip', 'never booted');
  } else if (obs.sampledEntities >= 1 && obs.anyVisible) {
    push('playtest.render_nonblank', 'pass', `probe census shows ${obs.sampledEntities} sampled entities, visible`, { sampledEntities: obs.sampledEntities });
  } else {
    push('playtest.render_nonblank', 'fail', 'probe census empty or nothing visible');
  }
  push('budgets.cold_start', obs.coldStartMs <= 3000 ? 'pass' : 'skip',
    obs.coldStartMs <= 3000 ? `booted ${obs.coldStartMs}ms after navigation` : `informational: ${obs.coldStartMs}ms to boot (target 3000ms)`,
    { coldStartMs: obs.coldStartMs, targetMs: 3000, gating: false });
  if (obs.inputReadyMs !== null && obs.inputReadyMs !== undefined) {
    push('hook.time_to_input', obs.inputReadyMs <= 5000 ? 'pass' : 'skip', `input prompt visible at ${obs.inputReadyMs}ms`, { inputReadyMs: obs.inputReadyMs });
  } else {
    push('hook.time_to_input', 'skip', 'no input prompt observed');
  }
  if (Number.isFinite(obs.firstRewardMs)) {
    push('hook.first_reward', obs.firstRewardMs <= 15000 ? 'pass' : 'skip', `first score change ${obs.firstRewardMs}ms into touch play`, { firstRewardMs: obs.firstRewardMs });
  } else {
    push('hook.first_reward', 'skip', obs.endSeen ? 'run ended before any score change' : 'no score change during touch play');
  }
  if (obs.lossOnly) {
    push('simulation.win_reachable', 'skip', 'authored ending is loss-only; no win to prove');
  } else {
    push('simulation.win_reachable', obs.winSeen ? 'pass' : 'skip',
      obs.winSeen ? `won by touch play in ${obs.endAtMs}ms` : obs.endSeen ? 'run ended in a loss before a win' : 'no win inside the play budget');
  }
  if (obs.stateChanged || obs.endSeen) {
    push('simulation.no_softlock', 'pass', 'game state kept changing under touch input');
  } else if (errors.length) {
    push('simulation.no_softlock', 'skip', 'state frozen but errors occurred; inconclusive');
  } else {
    push('simulation.no_softlock', 'fail', 'no HUD, status or stage change under touch input and no end: softlock signature');
  }
  if (obs.isShell) {
    if (!obs.endSeen) {
      push('shell.result_card', 'skip', 'no run ended; result card unobserved');
      push('shell.restart_in_place', 'skip', 'no run ended; restart unobserved');
    } else {
      push('shell.result_card', obs.resultCardShown ? 'pass' : 'fail', obs.resultCardShown ? `result card "${obs.resultTitle}"` : 'run ended without a result card');
      if (obs.restartMs !== null && obs.restartMs !== undefined) {
        push('shell.restart_in_place', 'pass', `Play again restarted in place in ${obs.restartMs}ms`, { restartedMs: obs.restartMs });
      } else {
        push('shell.restart_in_place', obs.resultCardShown ? 'fail' : 'skip', obs.restartFailure || 'restart not observed');
      }
    }
  }
  return checks;
}

// SPEED_MARKS are what the hosted simulator must reach under the probe's
// fixed canvas load before its game numbers count as the games' own.
export const SPEED_MARKS = { minFps: 45, maxP95FrameMs: 34, maxExecMs: 400, maxTapMs: 1200 };

// judgeSpeed turns one measurement into {fit, reasons}.
export function judgeSpeed(m, marks = SPEED_MARKS) {
  const reasons = [];
  if (!(m.fps >= marks.minFps)) reasons.push(`canvas load ran at ${m.fps} fps (needs ${marks.minFps})`);
  if (Number.isFinite(m.p95FrameMs) && m.p95FrameMs > marks.maxP95FrameMs) reasons.push(`p95 frame ${m.p95FrameMs} ms (needs ${marks.maxP95FrameMs} or less)`);
  if (Number.isFinite(m.execMs) && m.execMs > marks.maxExecMs) reasons.push(`a WebDriver call took ${m.execMs} ms (needs ${marks.maxExecMs} or less)`);
  if (Number.isFinite(m.tapMs) && m.tapMs > marks.maxTapMs) reasons.push(`a touch took ${m.tapMs} ms (needs ${marks.maxTapMs} or less)`);
  return { fit: reasons.length === 0, reasons };
}
