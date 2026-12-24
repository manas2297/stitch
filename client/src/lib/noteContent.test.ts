import assert from 'node:assert/strict';
import { test } from 'node:test';

import { canOpen, plainText } from './noteContent.ts';

const doc = (...content: unknown[]) => JSON.stringify({ type: 'doc', content });
const text = (t: string, marks?: unknown[]) => ({ type: 'text', text: t, marks });

test('canOpen accepts everything the editor and older versions store', () => {
  const cell = (type: string) => ({ type, content: [{ type: 'paragraph' }] });
  for (const content of [
    '',
    'plain text',
    '{ not json, just text',
    '<h2>Goals</h2><p>x</p>',
    doc({ type: 'paragraph', content: [text('a', ['bold', 'italic', 'underline', 'strike', 'link', 'highlight'].map((type) => ({ type }))), { type: 'hardBreak' }] }),
    doc({ type: 'taskList', content: [{ type: 'taskItem', attrs: { checked: true }, content: [{ type: 'paragraph' }] }] }),
    doc({ type: 'table', content: [{ type: 'tableRow', content: [cell('tableHeader'), cell('tableCell')] }] }, { type: 'horizontalRule' }),
  ]) {
    assert.equal(canOpen(content), true, content);
  }
});

test('canOpen refuses documents that would open empty, and their text stays readable', () => {
  const unknownNode = doc({ type: 'nope', content: [text('my notes')] });
  assert.equal(canOpen(unknownNode), false);
  assert.equal(plainText(unknownNode), 'my notes');
  assert.equal(canOpen(doc({ type: 'paragraph', content: [text('a', [{ type: 'blink' }])] })), false);
  assert.equal(canOpen('{"type":"doc","content":{}}'), false);
  assert.equal(plainText('{"type":"doc","content":{}}'), '');
});
