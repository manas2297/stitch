import assert from 'node:assert/strict';
import { test } from 'node:test';

import { STEP_HEIGHT, flowLayout, type FlowSpot } from './flowLayout.ts';

const WIDE = 1000; // three columns

test('rows alternate direction, so neighbours in the chain are neighbours on screen', () => {
  const { spots, nodeWidth } = flowLayout(7, WIDE, STEP_HEIGHT);
  assert.deepEqual(spots.map((s) => s.x), [0, 1, 2, 2, 1, 0, 0].map((c) => spots[0].x + c * (spots[1].x - spots[0].x)));
  assert.ok(spots[1].x - spots[0].x > nodeWidth);
});

test('every edge is straight and leaves the side facing the next node', () => {
  for (const width of [388, 700, WIDE, 1600]) {
    const { spots } = flowLayout(12, width, STEP_HEIGHT);
    const facing = (a: FlowSpot, b: FlowSpot) => (b.y > a.y ? ['bottom', 'top'] : b.x > a.x ? ['right', 'left'] : ['left', 'right']);
    for (let i = 1; i < spots.length; i++) {
      const [a, b] = [spots[i - 1], spots[i]];
      assert.ok(a.x === b.x || a.y === b.y, `edge ${i} at ${width}`);
      assert.deepEqual([a.exit, b.enter], facing(a, b), `edge ${i} at ${width}`);
    }
  }
});

test('a narrow canvas is one column that fits', () => {
  const { spots, nodeWidth, width } = flowLayout(4, 340, STEP_HEIGHT);
  assert.equal(new Set(spots.map((s) => s.x)).size, 1);
  assert.ok(spots[0].x + nodeWidth <= 340);
  assert.equal(width, 340);
});

test('the height covers a tall last node', () => {
  const short = flowLayout(5, WIDE, STEP_HEIGHT);
  const tall = flowLayout(5, WIDE, STEP_HEIGHT + 200);
  assert.equal(tall.height - short.height, 200);
});
