import assert from 'node:assert/strict';
import { test } from 'node:test';

import { createAutosave, createPageSync, type PageVersion } from './pageSync.ts';

/** A stored page with the server's version check, plus the copies and statuses the sync reported. */
function setup() {
  let tick = 0;
  const stamp = () => new Date(1000 * ++tick).toISOString();
  const s = {
    page: { content: 'v1', updatedAt: stamp() } as PageVersion,
    copies: [] as string[],
    statuses: [] as string[],
    broken: false,
    writeElsewhere: (content: string) => {
      s.page = { content, updatedAt: stamp() };
    },
  };
  const sync = createPageSync<{ content?: string; title?: string }>(s.page, {
    update: async (patch, expected) => {
      await new Promise((r) => setTimeout(r, 1));
      if (s.broken) throw new Error('disk full');
      if (expected && expected !== s.page.updatedAt) throw Object.assign(new Error('stale'), { status: 409 });
      s.page = { content: patch.content ?? s.page.content, updatedAt: stamp() };
      return s.page;
    },
    keepCopy: async (content) => {
      if (s.broken) throw new Error('disk full');
      s.copies.push(content);
    },
    onStatus: (status) => s.statuses.push(status),
  });
  return { s, sync };
}

test('a change elsewhere reopens the editor once, and saving goes on from it', async () => {
  const { s, sync } = setup();
  assert.equal(sync.receive(s.page), false);
  s.writeElsewhere('theirs');
  assert.equal(sync.receive(s.page), true);
  assert.equal(sync.receive(s.page), false);
  assert.equal(await sync.save({ content: 'mine' }, sync.version()), true);
  assert.equal(s.page.content, 'mine');
  assert.deepEqual(s.copies, []);
});

test('own saves and older responses do not reopen the editor', async () => {
  const { s, sync } = setup();
  const old = s.page;
  await sync.save({ content: 'mine' }, sync.version());
  assert.equal(sync.receive(s.page), false);
  assert.equal(sync.receive(old), false);
});

test('a stale save keeps the text as one copy and leaves the page alone', async () => {
  const { s, sync } = setup();
  s.writeElsewhere('theirs');
  assert.equal(await sync.save({ content: 'mine' }, sync.version()), true);
  assert.deepEqual(s.copies, ['mine']);
  assert.equal(s.page.content, 'theirs');
  assert.equal(sync.receive(s.page), true);
});

test('saves queued behind each other do not conflict', async () => {
  const { s, sync } = setup();
  const v = sync.version();
  await Promise.all([sync.save({ content: 'a' }, v), sync.save({ title: 't' }), sync.save({ content: 'b' }, v)]);
  assert.equal(s.page.content, 'b');
  assert.deepEqual(s.copies, []);
});

test('text whose save failed survives a change elsewhere as a copy', async () => {
  const { s, sync } = setup();
  const opened = sync.version();
  const autosave = createAutosave<string>((content) => sync.save({ content }, opened), 60_000);
  autosave.change('mine');
  s.broken = true;
  await autosave.flush();
  assert.equal(s.statuses.at(-1), 'error');
  s.broken = false;
  s.writeElsewhere('theirs');
  assert.equal(sync.receive(s.page), true);
  await autosave.flush(); // the old editor closes
  assert.deepEqual(s.copies, ['mine']);
  assert.equal(s.page.content, 'theirs');
});

test('a failed save of a replaced editor is kept as a copy', async () => {
  const copies: string[] = [];
  let fail: (err: Error) => void;
  const sync = createPageSync<{ content?: string }>(
    { content: 'v1', updatedAt: '2026-01-01T00:00:00Z' },
    {
      update: () => new Promise((_, reject) => (fail = reject)),
      keepCopy: async (content) => void copies.push(content),
      onStatus: () => {},
    },
  );
  const saving = sync.save({ content: 'mine' }, sync.version());
  await Promise.resolve(); // the save starts
  assert.equal(sync.receive({ content: 'theirs', updatedAt: '2026-01-02T00:00:00Z' }), true);
  fail(new Error('disk full'));
  assert.equal(await saving, true);
  assert.deepEqual(copies, ['mine']);
});

test('autosave sends the last change once and retries only the newest text', async () => {
  const sent: string[] = [];
  const results = [false, true];
  const autosave = createAutosave<string>(async (doc) => {
    sent.push(doc);
    return results.shift() ?? true;
  }, 5);
  autosave.change('a');
  autosave.change('ab');
  await new Promise((r) => setTimeout(r, 30));
  assert.deepEqual(sent, ['ab']);
  await autosave.flush();
  await autosave.flush();
  assert.deepEqual(sent, ['ab', 'ab']);

  // 'x' fails while 'xy' is already saved: 'x' must not come back.
  results.push(false, true);
  autosave.change('x');
  const first = autosave.flush();
  autosave.change('xy');
  await Promise.all([first, autosave.flush()]);
  await autosave.flush();
  assert.deepEqual(sent.slice(2), ['x', 'xy']);
});
