import assert from 'node:assert/strict';
import { test } from 'node:test';

import { createOverviewLoader, keepFailedParts } from './overviewLoad.ts';

const ok = (body: any) => ({ ok: true, json: async () => body });
const fail = (error: string) => ({ ok: false, json: async () => ({ error }) });

/** A store and loader whose responses the test settles by hand, in any order. */
function setup(initial: Record<string, any> = {}) {
  let state: Record<string, any> = { overviewErrors: {}, overviewPending: {}, ...initial };
  const calls: { url: string; resolve: (r: any) => void; reject: (e: Error) => void }[] = [];
  const load = createOverviewLoader(
    (url) => new Promise((resolve, reject) => calls.push({ url, resolve, reject })),
    () => state,
    (update) => {
      state = { ...state, ...update(state) };
    },
  );
  return { load, calls, state: () => state };
}

test('a failure is recorded, and a successful retry clears it', async () => {
  const s = setup({ overviewContributions: null });
  const first = s.load('contributions');
  assert.equal(s.state().overviewPending.contributions, true);
  s.calls[0].resolve(fail('Failed to fetch contribution graph.'));
  await first;
  assert.equal(s.state().overviewErrors.contributions, 'Failed to fetch contribution graph.');
  assert.equal(s.state().overviewPending.contributions, false);

  const retry = s.load('contributions');
  assert.ok(s.state().overviewErrors.contributions, 'the message stays up while retrying');
  assert.equal(s.state().overviewPending.contributions, true);
  s.calls[1].resolve(ok({ total: 3 }));
  await retry;
  assert.equal(s.state().overviewErrors.contributions, undefined);
  assert.deepEqual(s.state().overviewContributions, { total: 3 });
});

test('a failed refresh keeps loaded data and leaves other requests alone', async () => {
  const s = setup({ overviewContributions: { total: 3 }, overviewLocalContributions: null });
  const github = s.load('contributions');
  const local = s.load('local');
  s.calls[0].reject(new Error('network'));
  s.calls[1].resolve(ok({ total: 8 }));
  await Promise.all([github, local]);
  assert.deepEqual(s.state().overviewContributions, { total: 3 });
  assert.ok(s.state().overviewErrors.contributions);
  assert.deepEqual(s.state().overviewLocalContributions, { total: 8 });
  assert.equal(s.state().overviewErrors.local, undefined);
});

test('a slow older failure does not override a newer success', async () => {
  const s = setup();
  const older = s.load('recents');
  const newer = s.load('recents');
  s.calls[1].resolve(ok({ prs: [], issues: [], failed: [] }));
  await newer;
  s.calls[0].resolve(fail('late'));
  await older;
  assert.equal(s.state().overviewErrors.recents, undefined);
  assert.equal(s.state().overviewPending.recents, false);
});

test('a partial response keeps what loaded and still counts as a failure', async () => {
  const s = setup({ overviewRecents: null });
  const load = s.load('recents');
  s.calls[0].resolve(ok({ prs: null, issues: [{ number: 1 }], failed: ['prs'] }));
  await load;
  assert.equal(s.state().overviewRecents.prs, null);
  assert.equal(s.state().overviewRecents.issues.length, 1);
  assert.ok(s.state().overviewErrors.recents);
});

test('keepFailedParts reuses earlier parts only where the new ones failed', () => {
  const previous = { merged: [1], authoredOpen: [2], focus: { repo: 'a/b', runs: [3] } };
  const data = { merged: null, authoredOpen: [], focus: { repo: 'a/b', runs: null }, failed: ['focus', 'merged'] };
  const merged = keepFailedParts(previous, data);
  assert.deepEqual(merged.merged, [1]);
  assert.deepEqual(merged.authoredOpen, []);
  assert.deepEqual(merged.focus.runs, [3]);

  const other = { ...data, focus: { repo: 'c/d', runs: null } };
  assert.deepEqual(keepFailedParts(previous, other).focus, other.focus);
});
