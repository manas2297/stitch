import assert from 'node:assert/strict';
import { test } from 'node:test';

import { matchesVisibility, mergeFreshVisibility, mergeVisibility, visibilityCounts } from './repoVisibility.ts';

test('mergeVisibility: private wins, public next, unknown otherwise', () => {
  assert.equal(mergeVisibility([{ isPrivate: false }, { isPrivate: true }]), true);
  assert.equal(mergeVisibility([{}, { isPrivate: false }]), false);
  assert.equal(mergeVisibility([{}, { isPrivate: null }]), undefined);
  assert.equal(mergeVisibility([]), undefined);
});

test('matchesVisibility: unknown rows only show under all', () => {
  assert.equal(matchesVisibility(undefined, 'all'), true);
  assert.equal(matchesVisibility(undefined, 'public'), false);
  assert.equal(matchesVisibility(undefined, 'private'), false);
  assert.equal(matchesVisibility(true, 'private'), true);
  assert.equal(matchesVisibility(true, 'public'), false);
  assert.equal(matchesVisibility(false, 'public'), true);
  assert.equal(matchesVisibility(false, 'private'), false);
  assert.equal(matchesVisibility(false, 'all'), true);
});

test('visibilityCounts ignores unknown', () => {
  assert.deepEqual(visibilityCounts([{ isPrivate: true }, { isPrivate: false }, {}, { isPrivate: false }]), { public: 2, private: 1 });
});

test('mergeFreshVisibility: only fills isPrivate, keeps local edits', () => {
  const current = [
    { path: '/a', owner: 'o', name: 'a', isMajorProject: true },
    { path: '/b', owner: 'o', name: 'b', isPrivate: false },
    { owner: 'o', name: 'c' },
  ];
  const fresh = [
    { path: '/a', owner: 'o', name: 'a', isPrivate: true, isMajorProject: false },
    { path: '/b', owner: 'o', name: 'b', isPrivate: true },
    { owner: 'o', name: 'c', isPrivate: false },
    { owner: 'o', name: 'new', isPrivate: true },
  ];
  const out = mergeFreshVisibility(current, fresh);
  assert.equal(out.length, 3);
  assert.deepEqual(out[0], { path: '/a', owner: 'o', name: 'a', isMajorProject: true, isPrivate: true });
  assert.equal(out[1].isPrivate, false);
  assert.equal(out[2].isPrivate, false);
  assert.equal(mergeFreshVisibility(out, fresh), out);
});
