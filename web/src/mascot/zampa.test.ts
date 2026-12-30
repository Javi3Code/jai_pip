// Unit tests for the pure "zampa" eating effect state machine (S2): the pet
// window shrinks in small visible steps toward the mouth, the mouth opens
// exaggeratedly wide, the front end is drawn into the mouth and swallowed,
// then the window returns to its normal size. Reduced motion replaces the
// motion with a brief honest indicator. No three.js, no DOM.
import { test } from 'node:test';
import assert from 'node:assert/strict';

import { EAT, ZAMPA } from './contract.ts';
import {
  createZampaState,
  startZampa,
  stepZampa,
  zampaAnchor,
  zampaMouthPoint,
  zampaPose,
  type ZampaState,
} from './zampa.ts';

const DT = 1 / 60;

interface Frame {
  state: ZampaState;
  scale: number;
  step: number;
  mouthOpen: number;
  swallow: number;
  indicator: boolean;
  phase: ZampaState['phase'];
}

/** Step the machine to completion (bounded) and record every 60fps frame. */
function runFrames(initial: ZampaState, guard = 4000): Frame[] {
  const frames: Frame[] = [];
  let s = initial;
  let n = 0;
  while (s.phase !== 'idle' && s.phase !== 'done' && n++ < guard) {
    const p = zampaPose(s);
    frames.push({
      state: s,
      scale: p.scale,
      step: p.step,
      mouthOpen: p.mouthOpen,
      swallow: p.swallow,
      indicator: p.indicator,
      phase: s.phase,
    });
    s = stepZampa(s, DT);
  }
  return frames;
}

test('zampa contract: at least 8 steps over 0.5-0.8s to a small final size', () => {
  assert.ok(ZAMPA.steps >= 8, `expected >= 8 steps, got ${ZAMPA.steps}`);
  assert.ok(
    ZAMPA.shrinkSeconds >= 0.5 && ZAMPA.shrinkSeconds <= 0.8,
    `shrink window must be 0.5-0.8s, got ${ZAMPA.shrinkSeconds}s`,
  );
  assert.ok(ZAMPA.minScale > 0.15 && ZAMPA.minScale <= 0.5, 'the final size must be small');
  assert.ok(
    ZAMPA.mouthOpenWide > EAT.mouthOpenWide,
    'the zampa mouth must be more exaggerated than the plain eat mouth',
  );
  assert.ok(ZAMPA.reducedNoticeSeconds > 0.3 && ZAMPA.reducedNoticeSeconds <= 1.2);
});

test('rest pose: full scale, closed mouth, nothing swallowed, no indicator', () => {
  const pose = zampaPose(createZampaState());
  assert.equal(pose.active, false);
  assert.equal(pose.finished, false);
  assert.equal(pose.scale, 1);
  assert.equal(pose.step, 0);
  assert.equal(pose.steps, ZAMPA.steps);
  assert.equal(pose.mouthOpen, 1);
  assert.equal(pose.swallow, 0);
  assert.equal(pose.indicator, false);
});

test('startZampa begins the shrink from rest and is ignored while one runs', () => {
  const started = startZampa(createZampaState(), false);
  assert.equal(started.phase, 'shrink');
  assert.equal(started.phaseTime, 0);
  const mid = stepZampa(started, 0.2);
  const again = startZampa(mid, false);
  assert.deepEqual(again, mid, 'a second effect while one is active is ignored');
});

test('the shrink moves in >= 8 small monotonic steps to the small final size', () => {
  const frames = runFrames(startZampa(createZampaState(), false)).filter(
    (f) => f.phase === 'shrink',
  );
  assert.ok(frames.length > 0, 'shrink frames recorded');

  // Distinct scale values visited, in order, with strictly decreasing scale.
  const distinct: number[] = [];
  for (const f of frames) {
    if (distinct.length === 0 || f.scale !== distinct[distinct.length - 1]) {
      distinct.push(f.scale);
    }
  }
  assert.ok(
    distinct.length >= 9,
    `expected >= 9 distinct scales (start + >= 8 steps), got ${distinct.length}`,
  );
  for (let i = 1; i < distinct.length; i++) {
    assert.ok(
      distinct[i] < distinct[i - 1],
      `scale must decrease monotonically per step (${distinct[i - 1]} -> ${distinct[i]})`,
    );
  }
  assert.equal(distinct[0], 1);
  assert.ok(
    distinct[distinct.length - 1] <= ZAMPA.minScale + 1e-9,
    `shrink must end at the small final size, got ${distinct[distinct.length - 1]}`,
  );
  // Each visible step holds across several frames (deliberate, not jitter).
  const runs: number[] = [];
  let current = 1;
  for (let i = 1; i < frames.length; i++) {
    if (frames[i].step === frames[i - 1].step) current++;
    else {
      runs.push(current);
      current = 1;
    }
  }
  runs.push(current);
  runs.sort((a, b) => a - b);
  assert.ok(
    runs[0] >= 2,
    `every shrink step must hold at least 2 frames (shortest hold ${runs[0]})`,
  );
  // Total shrink duration lands in the configured window.
  const shrinkSeconds = frames.length * DT;
  assert.ok(
    shrinkSeconds >= 0.5 && shrinkSeconds <= 0.85,
    `shrink must take roughly 0.5-0.8s, took ${shrinkSeconds.toFixed(2)}s`,
  );
});

test('mouth opens exaggeratedly wide while the front end is swallowed', () => {
  const frames = runFrames(startZampa(createZampaState(), false));
  let maxMouth = 0;
  let maxSwallow = 0;
  for (const f of frames) {
    maxMouth = Math.max(maxMouth, f.mouthOpen);
    maxSwallow = Math.max(maxSwallow, f.swallow);
    assert.ok(
      f.mouthOpen >= 1 - 1e-9 && f.mouthOpen <= ZAMPA.mouthOpenWide + 1e-9,
      `mouth ${f.mouthOpen} out of [1, ${ZAMPA.mouthOpenWide}] in ${f.phase}`,
    );
    assert.ok(f.swallow >= -1e-9 && f.swallow <= 1 + 1e-9);
  }
  assert.ok(maxMouth >= ZAMPA.mouthOpenWide - 1e-6, `mouth must reach wide, got ${maxMouth}`);
  assert.ok(maxMouth > EAT.mouthOpenWide, 'the zampa mouth must be exaggerated');
  assert.ok(maxSwallow >= 1 - 1e-6, 'the front end must be fully swallowed');

  // During the swallow phase the swallow progress is monotonic, and the
  // window stays at its small size while the mouth is wide.
  const swallowFrames = frames.filter((f) => f.phase === 'swallow');
  assert.ok(swallowFrames.length > 0, 'swallow phase recorded');
  let lastSwallow = 0;
  for (const f of swallowFrames) {
    assert.ok(f.swallow >= lastSwallow - 1e-9, 'swallow must be monotonic');
    lastSwallow = f.swallow;
    assert.ok(Math.abs(f.scale - ZAMPA.minScale) < 1e-9, 'window stays small during the swallow');
  }
  assert.ok(swallowFrames[0].mouthOpen > EAT.mouthOpenWide,
    `the swallow starts with the mouth exaggerated open (got ${swallowFrames[0].mouthOpen})`);
});

test('after the swallow the window restores to normal size and finishes', () => {
  const frames = runFrames(startZampa(createZampaState(), false));
  const phases = [...new Set(frames.map((f) => f.phase))];
  assert.deepEqual(phases, ['shrink', 'swallow', 'restore']);

  const restoreFrames = frames.filter((f) => f.phase === 'restore');
  assert.ok(restoreFrames.length > 0, 'restore phase recorded');
  assert.ok(restoreFrames[0].scale <= ZAMPA.minScale + 1e-9);
  let lastScale = 0;
  for (const f of restoreFrames) {
    assert.ok(f.scale >= lastScale - 1e-9, 'restore must grow back monotonically');
    lastScale = f.scale;
  }
  assert.ok(Math.abs(lastScale - 1) < 1e-9, 'restore must reach the normal size');

  const total = frames.length * DT;
  assert.ok(total >= 0.9 && total <= 2.2, `total sequence should be ~1-2s, got ${total.toFixed(2)}s`);

  let s = startZampa(createZampaState(), false);
  let guard = 0;
  while (s.phase !== 'done' && guard++ < 4000) s = stepZampa(s, DT);
  const done = zampaPose(s);
  assert.equal(s.phase, 'done');
  assert.equal(done.active, false);
  assert.equal(done.finished, true);
  assert.equal(done.scale, 1);
  assert.equal(done.mouthOpen, 1);
  assert.equal(done.swallow, 0);
  assert.equal(done.indicator, false);
  assert.equal(done.step, 0);
});

test('a fresh trigger after done restarts the effect', () => {
  let s = startZampa(createZampaState(), false);
  let guard = 0;
  while (s.phase !== 'done' && guard++ < 4000) s = stepZampa(s, DT);
  const restarted = startZampa(s, false);
  assert.equal(restarted.phase, 'shrink');
  assert.equal(restarted.phaseTime, 0);
});

test('reduced motion: no resize/scale motion, a brief honest indicator instead', () => {
  const started = startZampa(createZampaState(), true);
  assert.equal(started.phase, 'notice');
  const frames = runFrames(started);
  assert.ok(frames.length > 0, 'notice frames recorded');
  let indicatorFrames = 0;
  for (const f of frames) {
    assert.equal(f.phase, 'notice', 'reduced motion never enters shrink/swallow/restore');
    assert.equal(f.scale, 1, 'no scale motion under reduced motion');
    assert.equal(f.step, 0, 'no resize steps under reduced motion');
    assert.equal(f.mouthOpen, 1, 'no mouth exaggeration under reduced motion');
    assert.equal(f.swallow, 0, 'no swallow animation under reduced motion');
    if (f.indicator) indicatorFrames++;
  }
  assert.ok(indicatorFrames === frames.length, 'the honest indicator shows for the whole notice');
  const seconds = frames.length * DT;
  assert.ok(seconds >= 0.4 && seconds <= 1.2, `the notice must be brief, lasted ${seconds.toFixed(2)}s`);

  let s = started;
  let guard = 0;
  while (s.phase !== 'done' && guard++ < 4000) s = stepZampa(s, DT);
  const done = zampaPose(s);
  assert.equal(done.finished, true);
  assert.equal(done.indicator, false);
  assert.equal(done.scale, 1);
});

test('stepZampa is pure and ignores non-positive dt', () => {
  const s = startZampa(createZampaState(), false);
  const snapshot = JSON.parse(JSON.stringify(s));
  stepZampa(s, DT);
  stepZampa(s, 0.4);
  assert.deepEqual(s, snapshot, 'the input state is never mutated');
  assert.deepEqual(stepZampa(s, 0), s);
  assert.deepEqual(stepZampa(s, -0.1), s);
});

test('zampaMouthPoint and zampaAnchor locate the mouth in the pet window', () => {
  const orb = { center: { x: 100, y: 200 }, radius: 60 };
  const mouth = zampaMouthPoint(orb);
  assert.equal(mouth.x, 100);
  assert.ok(mouth.y > 200 && mouth.y < 200 + 60 * 0.5, `mouth point ${mouth.y} should sit just below the orb centre`);
  const anchor = zampaAnchor(orb, { width: 520, height: 480 });
  assert.ok(anchor.x > 0 && anchor.x < 1);
  assert.ok(anchor.y > 0.35 && anchor.y < 0.55, `anchor y ${anchor.y}`);
  assert.ok(Math.abs(anchor.x - 100 / 520) < 1e-9);
  assert.ok(Math.abs(anchor.y - mouth.y / 480) < 1e-9);
  // Clamped to the frame for degenerate viewports.
  const clamped = zampaAnchor({ center: { x: 0, y: 0 }, radius: 0 }, { width: 0, height: 0 });
  assert.ok(clamped.x >= 0 && clamped.x <= 1 && clamped.y >= 0 && clamped.y <= 1);
});
