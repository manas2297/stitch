import assert from 'node:assert/strict';
import { test } from 'node:test';

import { parseRange, parseView } from './monitorView.ts';

test('parseView: known views, else the overview', () => {
  assert.deepEqual(['overview', 'sessions', 'prompts', 'storage'].map(parseView), ['overview', 'sessions', 'prompts', 'storage']);
  assert.deepEqual(['usage', 'nope', '', null].map(parseView), Array(4).fill('overview'));
});

test('parseRange: only the offered ranges', () => {
  assert.deepEqual(['7', '30', '90'].map(parseRange), [7, 30, 90]);
  assert.deepEqual(['14', '7.0', '-7', 'abc', '', null].map(parseRange), Array(6).fill(30));
});
