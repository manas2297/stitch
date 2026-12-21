import assert from 'node:assert/strict';
import { test } from 'node:test';

import { filterItems, matchesSearch, nextSort, sortItems } from './activityFilter.ts';

const items = [
  { title: 'Fix login bug', number: 12, createdAt: '2026-01-03T00:00:00Z', repository: { name: 'beta' }, author: { login: 'Alice' } },
  { title: 'add Dark mode', number: 7, createdAt: '2026-01-01T00:00:00Z', repository: { name: 'alpha' }, author: { login: 'bob' } },
  { title: 'Refactor login flow', number: 120, createdAt: null, repository: { name: 'alpha' }, author: null },
  { title: 'Docs', number: 3, createdAt: '2026-01-02T00:00:00Z', repository: null },
];
const nums = (xs: typeof items) => xs.map((i) => i.number);

test('search: empty query matches everything', () => {
  assert.equal(filterItems(items, '   ').length, 4);
});
test('search: title keyword is case-insensitive', () => {
  assert.deepEqual(nums(filterItems(items, 'LOGIN')), [12, 120]);
  assert.deepEqual(nums(filterItems(items, 'dark')), [7]);
});
test('search: @author', () => {
  assert.deepEqual(nums(filterItems(items, '@alice')), [12]);
  assert.deepEqual(nums(filterItems(items, '@zzz')), []);
});
test('search: #number is exact', () => {
  assert.deepEqual(nums(filterItems(items, '#12')), [12]);
  assert.deepEqual(nums(filterItems(items, '#1')), []);
});
test('search: combined terms are ANDed', () => {
  assert.deepEqual(nums(filterItems(items, 'login @alice')), [12]);
  assert.equal(matchesSearch(items[0], 'login #99'), false);
});
test('sort: title asc/desc', () => {
  assert.deepEqual(nums(sortItems(items, { key: 'title', dir: 'asc' })), [7, 3, 12, 120]);
  assert.deepEqual(nums(sortItems(items, { key: 'title', dir: 'desc' })), [120, 12, 3, 7]);
});
test('sort: repo asc/desc is stable and null-safe', () => {
  assert.deepEqual(nums(sortItems(items, { key: 'repo', dir: 'asc' })), [3, 7, 120, 12]);
  assert.deepEqual(nums(sortItems(items, { key: 'repo', dir: 'desc' })), [12, 7, 120, 3]);
});
test('sort: created puts missing dates last in both directions', () => {
  assert.deepEqual(nums(sortItems(items, { key: 'created', dir: 'asc' })), [7, 3, 12, 120]);
  assert.deepEqual(nums(sortItems(items, { key: 'created', dir: 'desc' })), [12, 3, 7, 120]);
});
test('sort: null keeps original order and does not mutate', () => {
  const copy = [...items];
  assert.deepEqual(nums(sortItems(items, null)), [12, 7, 120, 3]);
  sortItems(items, { key: 'title', dir: 'asc' });
  assert.deepEqual(items, copy);
});
test('nextSort cycles asc -> desc -> reset and restarts on a new key', () => {
  const a = nextSort(null, 'title');
  assert.deepEqual(a, { key: 'title', dir: 'asc' });
  const d = nextSort(a, 'title');
  assert.deepEqual(d, { key: 'title', dir: 'desc' });
  assert.equal(nextSort(d, 'title'), null);
  assert.deepEqual(nextSort(d, 'repo'), { key: 'repo', dir: 'asc' });
});
test('search: #number matches numerically, ignoring leading zeros', () => {
  assert.deepEqual(nums(filterItems(items, '#012')), [12]);
  assert.deepEqual(nums(filterItems(items, '  #12  ')), [12]);
  assert.deepEqual(nums(filterItems(items, '#abc')), []);
});
test('search: lone @ and # match everything', () => {
  assert.equal(filterItems(items, '@').length, 4);
  assert.equal(filterItems(items, '#').length, 4);
  assert.deepEqual(nums(filterItems(items, '@ dark')), [7]);
});
test('search: special characters are treated literally', () => {
  const special = [
    { title: 'Fix (parser) [v2].x', number: 1 },
    { title: 'Other', number: 2 },
  ];
  assert.deepEqual(filterItems(special, '(parser)').map((i) => i.number), [1]);
  assert.deepEqual(filterItems(special, '[v2]').map((i) => i.number), [1]);
  assert.deepEqual(filterItems(special, '.x').map((i) => i.number), [1]);
  assert.deepEqual(filterItems(special, '.*'), []);
});
test('sort: equal keys keep original order in both directions', () => {
  const ties = [
    { title: 'same', number: 1, createdAt: '2026-01-01T00:00:00Z' },
    { title: 'Same', number: 2, createdAt: '2026-01-01T00:00:00Z' },
    { title: 'SAME', number: 3, createdAt: '2026-01-01T00:00:00Z' },
  ];
  for (const key of ['title', 'created'] as const) {
    for (const dir of ['asc', 'desc'] as const) {
      assert.deepEqual(sortItems(ties, { key, dir }).map((i) => i.number), [1, 2, 3]);
    }
  }
});
