import assert from 'node:assert/strict';
import { test } from 'node:test';

import { matchesVisibility, mergeVisibility, visibilityCounts } from './repoVisibility.ts';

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
