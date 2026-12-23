import assert from 'node:assert/strict';
import { test } from 'node:test';

import {
  cacheHitRate, clampIndex, contextHeadline, edgeWidth, fillDays, flowNotes, formatShare, formatTimes, formatTokens, openedPRs, prPlace, projectName, promptsByTokens, usageInsights,
} from './claudeUsage.ts';
import type { SessionFlow, SessionPR, UsageBucket, UsageDay, UsagePrompt, UsageReport } from './claudeUsage.ts';

const tokens = (o = {}) => ({ input: 0, output: 0, cacheCreation: 0, cacheRead: 0, ...o });
const bucket = (key: string, total: number, o = {}): UsageBucket => ({
  key, total, tokens: tokens({ output: total }), messages: 0, prompts: 0, ...o,
});
// A report that triggers no insight: no input, prompts, or ranked buckets.
const report = (o = {}): UsageReport => ({
  exists: true, since: '', totals: tokens(), total: 100, messages: 0, promptCount: 0,
  byDay: [], byModel: [], byProject: [], bySession: [], recentPrompts: [], skippedLines: 0,
  topPrompts: [], medianPromptTokens: 0, heavyPromptCount: 0, heavyPromptTokens: 0,
  sessionFlows: [], heavySessionCount: 0, heavySessionPRCount: 0,
  largeContextTokens: 0, largeContextReplies: 0, largeContextThreshold: 200_000, ...o,
});
const flow = (o = {}): SessionFlow => ({
  sessionId: 's', project: '/r', title: 't', steps: [], total: 0, heavySteps: 0, heavyTokens: 0,
  omittedSteps: 0, omittedTokens: 0, unattributedTokens: 0, sharedSteps: 0, prs: [], ...o,
});
const series = (totals: number[]): UsageDay[] =>
  totals.map((total, i) => ({ date: `2026-01-${String(i + 1).padStart(2, '0')}`, total, output: 0, prompts: 0 }));
const titles = (r: UsageReport, d: UsageDay[] = []) => usageInsights(r, d).map((i) => i.title);
const hit = (read: number) => usageInsights(report({ totals: tokens({ input: 1000 - read, cacheRead: read }) }), []);

test('fillDays: covers the range, fills gaps, ends today, crosses months', () => {
  const got = fillDays(
    [bucket('2026-02-28', 5, { prompts: 2 }), bucket('2026-03-02', 9), bucket('2026-01-01', 99)],
    4,
    new Date(2026, 2, 2, 23, 59),
  );
  assert.deepEqual(got, [
    { date: '2026-02-27', total: 0, output: 0, prompts: 0 },
    { date: '2026-02-28', total: 5, output: 5, prompts: 2 },
    { date: '2026-03-01', total: 0, output: 0, prompts: 0 },
    { date: '2026-03-02', total: 9, output: 9, prompts: 0 },
  ]);
});

test('cacheHitRate: ignores output, null without input', () => {
  assert.equal(cacheHitRate(tokens({ input: 1, cacheCreation: 1, cacheRead: 2, output: 50 })), 0.5);
  assert.equal(cacheHitRate(tokens({ output: 50 })), null);
});

test('formatTokens', () => {
  assert.deepEqual([0, 999, 1500, 216_696_590].map(formatTokens), ['0', '999', '1.5K', '216.7M']);
});

test('formatShare: small shares are not zero', () => {
  assert.deepEqual([0, 1, 9, 10, 490, 1000].map((n) => formatShare(n, 1000)), ['0%', '<1%', '<1%', '1%', '49%', '100%']);
  assert.equal(formatShare(0, 0), '0%');
});

test('formatTimes', () => {
  assert.deepEqual([2, 2.54, 70.6].map(formatTimes), ['2×', '2.5×', '71×']);
});

test('promptsByTokens: old expensive and unused recent prompts, once each', () => {
  const p = (text: string, total: number): UsagePrompt => ({
    time: '2026-01-01T00:00:00Z', sessionId: 's', project: '/r', text, truncated: false, tokens: tokens(), total, replies: 1,
  });
  const got = promptsByTokens(report({ topPrompts: [p('old', 90), p('both', 50)], recentPrompts: [p('unused', 0), p('both', 50), p('small', 5)] }));
  assert.deepEqual(got.map((x) => x.text), ['old', 'both', 'small', 'unused']);
});

test('projectName: last segment, or the key itself', () => {
  assert.equal(projectName('/Users/x/code/app/'), 'app');
  assert.equal(projectName('/'), '/');
});

test('insights: none for an empty report', () => {
  assert.deepEqual(usageInsights(report({ total: 0, skippedLines: 3 }), series([0, 0])), []);
});

test('insights: cache thresholds', () => {
  assert.deepEqual([800, 799, 500, 499].map((n) => hit(n)[0].level), ['good', 'info', 'info', 'warn']);
  assert.deepEqual(titles(report()), []);
});

test('insights: week on week', () => {
  const weeks = (prev: number, last: number, length = 30) =>
    series(Array.from({ length }, (_, i) => (i >= length - 7 ? last : i >= length - 14 ? prev : 0)));
  assert.deepEqual(titles(report(), weeks(100, 125)), ['Usage is up 25% week on week']);
  assert.deepEqual(titles(report(), weeks(100, 75)), ['Usage is down 25% week on week']);
  assert.deepEqual(titles(report(), weeks(100, 199)), ['Usage is up 99% week on week']);
  assert.deepEqual(titles(report(), weeks(100, 200)), ['Usage is 2× the previous week']);
  assert.deepEqual(titles(report(), weeks(100, 124)), []);
  assert.deepEqual(titles(report(), weeks(0, 100)), []);
  assert.deepEqual(titles(report(), weeks(100, 125, 29)), []);
});

test('insights: peak day', () => {
  // mean of 1, 1, 4 is 2, so the peak is exactly twice the average
  const at = usageInsights(report(), series([1, 0, 1, 4]));
  assert.equal(at.length, 1);
  assert.match(at[0].title, /^Busiest day/);
  assert.match(at[0].detail, /2\.0×/);
  assert.deepEqual(titles(report(), series([1, 1, 3])), []);
  assert.deepEqual(titles(report(), series([1, 9])), []);
});

test('insights: top session, project and model shares', () => {
  const pair = (top: number) => [bucket('/r/top', top), bucket('/r/rest', 1)];
  assert.match(titles(report({ bySession: pair(30) }))[0], /^One session used 30%/);
  assert.deepEqual(titles(report({ bySession: pair(29) })), []);
  assert.deepEqual(titles(report({ byProject: pair(50) })), ['Most usage is in top']);
  assert.deepEqual(titles(report({ byProject: pair(49) })), []);
  assert.deepEqual(titles(report({ byModel: pair(80) })), ['/r/top handles most of the work']);
  assert.deepEqual(titles(report({ byModel: pair(79) })), []);
  const single = [bucket('only', 100)];
  assert.deepEqual(titles(report({ bySession: single, byProject: single, byModel: single })), []);
});

test('insights: heavy prompts', () => {
  const heavy = (n: number) => report({ heavyPromptCount: n, heavyPromptTokens: 70, medianPromptTokens: 1500 });
  assert.deepEqual(titles(heavy(6)), ['6 prompts used 70% of your tokens']);
  assert.match(usageInsights(heavy(6), [])[0].detail, /3× your typical prompt \(1\.5K\)/);
  assert.deepEqual(titles(heavy(1)), ['1 prompt used 70% of your tokens']);
  assert.deepEqual(titles(heavy(0)), []);
});

test('insights: heavy sessions with a linked PR', () => {
  const heavy = (count: number, prs: number) => titles(report({ heavySessionCount: count, heavySessionPRCount: prs }));
  assert.deepEqual(heavy(8, 3), ['3 of 8 token-heavy sessions have a linked PR']);
  assert.deepEqual(heavy(1, 1), ['1 of 1 token-heavy session has a linked PR']);
  assert.deepEqual(heavy(2, 0), ['0 of 2 token-heavy sessions have a linked PR']);
  assert.deepEqual(heavy(0, 0), []);
});

test('edgeWidth: none without tokens, else 2 to 14', () => {
  assert.deepEqual([0, 50, 100].map((n) => edgeWidth(n, 100)), [0, 8, 14]);
  assert.ok(edgeWidth(1, 1e9) >= 2);
  assert.equal(edgeWidth(0, 0), 0);
});

const pr = (step: number, o = {}): SessionPR => ({
  number: 1, url: 'https://x.test/1', repository: 'o/r', time: '', step, openedElsewhere: false, ...o,
});

test('openedPRs: not the ones another session opened', () => {
  const own = pr(1);
  assert.deepEqual(openedPRs(flow({ prs: [pr(1, { openedElsewhere: true }), own] })), [own]);
});

test('prPlace: a step shown, or before them', () => {
  assert.equal(prPlace(pr(0), flow()), 'linked before the steps shown');
  assert.equal(prPlace(pr(1), flow()), 'linked during step 1');
  assert.equal(prPlace(pr(5), flow({ omittedSteps: 5 })), 'linked before the steps shown');
  assert.equal(prPlace(pr(6), flow({ omittedSteps: 5 })), 'linked during step 6');
});

test('flowNotes: only what applies', () => {
  assert.deepEqual(flowNotes(flow()), []);
  assert.deepEqual(flowNotes(flow({ omittedSteps: 5, omittedTokens: 1500, unattributedTokens: 20, sharedSteps: 2 })), [
    '5 earlier steps (1.5K tokens) are not shown.',
    '20 tokens were used before the first step in this range.',
    'This session continues a copy of another one. 2 shared steps, and tokens used before its own first step, are shown there.',
  ]);
  assert.deepEqual(flowNotes(flow({ omittedSteps: 1, omittedTokens: 5 })), ['1 earlier step (5 tokens) is not shown.']);
});

test('insights: per prompt and skipped lines', () => {
  const got = usageInsights(report({ total: 3000, promptCount: 2, messages: 5, skippedLines: 1 }), []);
  assert.deepEqual(got.map((i) => i.title), ['About 1.5K tokens per prompt', '1 transcript line could not be read']);
  assert.match(got[0].detail, /2\.5 replies/);
});

const contexts = (...sizes: number[]) => sizes.map((context) => ({ context })) as UsagePrompt[];

test('clampIndex: a remembered step survives fewer steps', () => {
  assert.deepEqual([-1, 0, 4, 5, 99].map((i) => clampIndex(i, 5)), [0, 0, 4, 4, 4]);
  assert.equal(clampIndex(61, 1), 0);
  assert.equal(clampIndex(3, 0), 0);
});

test('contextHeadline', () => {
  const cases: [number[], string][] = [
    [[], 'No context size recorded'],
    [[0, 0], 'No context size recorded'],
    [[0, 54_000, 0], 'Reached 54K tokens'],
    [[0, 54_000, 300_000, 578_000, 0], 'Grew from 54K to 578K tokens'],
    [[300_000, 60_000], 'Shrank from 300K to 60K tokens'],
    [[100_000, 104_000, 95_000], 'Stayed around 95K tokens'],
    [[54_000, 881_000, 59_000], 'Grew from 54K to 881K tokens, then fell to 59K'],
    [[500_000, 300_000, 510_000], 'Started at 500K tokens and ended at 510K'],
    [[500_000, 60_000, 510_000], 'Dropped from 500K to 60K tokens, then grew to 510K'],
    [[881_000, 54_000, 700_000], 'Dropped from 881K to 54K tokens, then grew to 700K'],
    [[881_000, 500_000, 700_000], 'Shrank from 881K to 700K tokens'],
  ];
  for (const [sizes, want] of cases) {
    assert.equal(contextHeadline(flow({ steps: contexts(...sizes) })), want);
    assert.equal(contextHeadline(flow({ steps: contexts(...sizes), omittedSteps: 3 })), `${want} in the steps shown`);
  }
  assert.equal(contextHeadline(flow({ steps: [{} as UsagePrompt] })), 'No context size recorded');
});

test('insights: large context', () => {
  const large = (tokens: number, o = {}) => usageInsights(report({ total: 1000, largeContextTokens: tokens, ...o }), []);
  assert.deepEqual([99, 100, 299, 300].map((n) => large(n)[0]?.level), [undefined, 'info', 'info', 'warn']);
  assert.equal(large(450)[0].title, '45% of tokens were used with 200K of context or more');

  const small = flow({ sessionId: 'small', steps: contexts(150_000) });
  const known = large(450, { sessionFlows: [small, flow({ sessionId: 'big', title: 'Big one', steps: contexts(5, 420_000) })] })[0];
  assert.deepEqual(known.link, { label: 'Open session', view: 'sessions', sessionId: 'big' });
  assert.match(known.detail, /“Big one” reached 420K\./);
  assert.deepEqual(large(450, { sessionFlows: [small] })[0].link, { label: 'View sessions', view: 'sessions' });
});

test('insights: links', () => {
  const bySession = [bucket('top', 90), bucket('rest', 10)];
  assert.equal(usageInsights(report({ bySession }), [])[0].link, undefined);
  assert.deepEqual(usageInsights(report({ bySession, sessionFlows: [flow({ sessionId: 'top' })] }), [])[0].link, {
    label: 'Open session', view: 'sessions', sessionId: 'top',
  });
  const [prompts, prs] = usageInsights(report({ heavyPromptCount: 2, heavySessionCount: 2 }), []);
  assert.deepEqual(prompts.link, { label: 'Show heaviest prompts', view: 'prompts', sort: 'tokens' });
  assert.deepEqual(prs.link, { label: 'View sessions', view: 'sessions' });
});

test('insights: warnings first, then a fixed order', () => {
  const two = [bucket('a', 90), bucket('b', 10)];
  const days = series([...Array(23).fill(0), 1, 1, 1, 1, 1, 1, 50]);
  days[20].total = 1;
  const got = titles(
    report({
      totals: tokens({ input: 1, cacheRead: 9 }), promptCount: 1, messages: 1, skippedLines: 2,
      heavyPromptCount: 1, heavyPromptTokens: 5, heavySessionCount: 2, heavySessionPRCount: 1, largeContextTokens: 50, byModel: two, byProject: two, bySession: two,
    }),
    days,
  );
  const order = [/of context or more$/, /^One session/, /^Cache/, /^Usage is/, /^Busiest/, /^1 prompt used/, /^1 of 2/, /^Most usage/, /handles/, /per prompt/, /transcript/];
  assert.equal(got.length, order.length);
  order.forEach((re, i) => assert.match(got[i], re));
});
