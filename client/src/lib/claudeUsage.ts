import type { Insight } from '@/components/ai-monitor/types';

// Shapes returned by GET /api/usage/claude (backend/internal/server/usage).
export interface Tokens {
  input: number;
  output: number;
  cacheCreation: number;
  cacheRead: number;
}

export interface UsageBucket {
  key: string;
  tokens: Tokens;
  total: number;
  messages: number;
  prompts: number;
  /** Session buckets only. */
  project?: string;
  title?: string;
}

export interface UsagePrompt {
  time: string;
  sessionId: string;
  project: string;
  text: string;
  truncated: boolean;
  /** Usage after this prompt, until the next prompt or command in its session. */
  tokens: Tokens;
  total: number;
  replies: number;
  /** Rated by the backend against the median prompt. */
  level?: 'heavy' | 'veryHeavy';
  /** A slash or shell command; only session flows contain these. */
  command?: boolean;
  /** Largest context, in tokens, of a main-conversation reply after this step. */
  context?: number;
  /** Times the conversation was compacted between this step and the next. */
  compactions?: number;
}

/** A pull request Claude Code linked to a session. The backend only passes on http(s) URLs. */
export interface SessionPR {
  number: number;
  url: string;
  repository: string;
  time: string;
  /** 1-based step during which it was first linked, counting omitted steps; 0 is before the first step. */
  step: number;
  /** Another session linked it first, so this one is not taken to have opened it. */
  openedElsewhere: boolean;
}

/** One session as an ordered chain of prompts and commands. Totals include omitted steps. */
export interface SessionFlow {
  sessionId: string;
  project: string;
  title: string;
  steps: UsagePrompt[];
  total: number;
  heavySteps: number;
  heavyTokens: number;
  omittedSteps: number;
  omittedTokens: number;
  /** Used before the session's first step in the range. */
  unattributedTokens: number;
  /** Steps copied from another session, which shows them. */
  sharedSteps: number;
  prs: SessionPR[];
}

export interface UsageReport {
  exists: boolean;
  since: string;
  totals: Tokens;
  total: number;
  messages: number;
  promptCount: number;
  byDay: UsageBucket[];
  byModel: UsageBucket[];
  byProject: UsageBucket[];
  bySession: UsageBucket[];
  recentPrompts: UsagePrompt[];
  skippedLines: number;
  /** The most expensive prompts, including ones too old for recentPrompts. */
  topPrompts: UsagePrompt[];
  medianPromptTokens: number;
  heavyPromptCount: number;
  heavyPromptTokens: number;
  /** Up to 20 sessions: most token-heavy usage first, then most tokens. */
  sessionFlows: SessionFlow[];
  /** Not limited to the sessions in sessionFlows. */
  heavySessionCount: number;
  heavySessionPRCount: number;
  /** Tokens and count of main-conversation replies whose context was at or above the threshold. */
  largeContextTokens: number;
  largeContextReplies: number;
  largeContextThreshold: number;
}

export interface UsageDay {
  /** Local calendar day, YYYY-MM-DD. */
  date: string;
  total: number;
  output: number;
  prompts: number;
}

/** The backend returns at most this many sessions. */
export const SESSION_CAP = 200;

// Fixed locale: token counts read as K/M/B everywhere, including locales that group in lakhs.
const compact = new Intl.NumberFormat('en-US', { notation: 'compact', maximumFractionDigits: 1 });

export const formatTokens = (n: number): string => compact.format(n);

/** Every loaded prompt, most tokens first: the newest ones plus any older expensive ones. */
export function promptsByTokens({ topPrompts, recentPrompts }: UsageReport): UsagePrompt[] {
  const byKey = new Map([...topPrompts, ...recentPrompts].map((p) => [JSON.stringify([p.sessionId, p.time, p.text]), p]));
  return [...byKey.values()].sort((a, b) => b.total - a.total);
}

/** Share of a total as a whole percentage; a share too small to round up reads "<1%", not "0%". */
export function formatShare(part: number, total: number): string {
  const ratio = total > 0 ? part / total : 0;
  return ratio > 0 && ratio < 0.01 ? '<1%' : `${Math.round(ratio * 100)}%`;
}

/** A multiple such as "2.5×", "3×" or "71×". */
export const formatTimes = (n: number): string => `${n < 10 ? Number(n.toFixed(1)) : Math.round(n)}×`;

/** Last path segment, enough to recognise a project; show the full path in a title. */
export const projectName = (path: string): string => path.split(/[\\/]/).filter(Boolean).pop() ?? path;

/** Thickness in px of a flow edge, relative to the largest one shown. */
export const edgeWidth = (total: number, max: number): number => (total > 0 && max > 0 ? 2 + 12 * Math.min(total / max, 1) : 0);

export const flowTitle = (flow: SessionFlow): string => flow.title || flow.sessionId.slice(0, 8);

/** Keeps a remembered position valid for a list that may have become shorter. */
export const clampIndex = (i: number, length: number): number => Math.max(0, Math.min(i, length - 1));

/** One sentence on how the context changed over a session's steps. */
export function contextHeadline({ steps, omittedSteps }: Pick<SessionFlow, 'steps' | 'omittedSteps'>): string {
  return contextChange(steps) + (omittedSteps > 0 ? ' in the steps shown' : '');
}

function contextChange(steps: UsagePrompt[]): string {
  const sizes = steps.map((s) => s.context ?? 0).filter((n) => n > 0);
  if (sizes.length === 0) return 'No context size recorded';
  const first = sizes[0];
  const last = sizes[sizes.length - 1];
  const peak = Math.max(...sizes);
  const low = Math.min(...sizes);
  const similar = (a: number, b: number) => Math.abs(a - b) <= 0.1 * Math.max(a, b);
  if (sizes.length === 1) return `Reached ${formatTokens(first)} tokens`;
  if (similar(peak, low)) return `Stayed around ${formatTokens(last)} tokens`;
  if (!similar(peak, Math.max(first, last))) {
    return `Grew from ${formatTokens(first)} to ${formatTokens(peak)} tokens, then fell to ${formatTokens(last)}`;
  }
  if (low <= Math.min(first, last) / 2) {
    return `Dropped from ${formatTokens(first)} to ${formatTokens(low)} tokens, then grew to ${formatTokens(last)}`;
  }
  if (similar(first, last)) return `Started at ${formatTokens(first)} tokens and ended at ${formatTokens(last)}`;
  return `${last > first ? 'Grew' : 'Shrank'} from ${formatTokens(first)} to ${formatTokens(last)} tokens`;
}

/** The pull requests that count as a session's result. */
export const openedPRs = (flow: SessionFlow): SessionPR[] => flow.prs.filter((pr) => !pr.openedElsewhere);

/** Where in a session a pull request was first linked. */
export const prPlace = (pr: SessionPR, flow: SessionFlow): string =>
  pr.step <= flow.omittedSteps ? 'linked before the steps shown' : `linked during step ${pr.step}`;

/** What a flow leaves out, in full sentences. */
export function flowNotes(flow: SessionFlow): string[] {
  const out: string[] = [];
  if (flow.omittedSteps > 0) {
    const one = flow.omittedSteps === 1;
    out.push(`${flow.omittedSteps} earlier ${one ? 'step' : 'steps'} (${formatTokens(flow.omittedTokens)} tokens) ${one ? 'is' : 'are'} not shown.`);
  }
  if (flow.unattributedTokens > 0) {
    out.push(`${formatTokens(flow.unattributedTokens)} tokens were used before the first step in this range.`);
  }
  if (flow.sharedSteps > 0) {
    out.push(
      `This session continues a copy of another one. ${flow.sharedSteps} shared ${flow.sharedSteps === 1 ? 'step' : 'steps'}, and tokens used before its own first step, are shown there.`,
    );
  }
  return out;
}

function dayKey(d: Date): string {
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
}

/** One entry per calendar day, oldest first and ending today; days without activity are zero. */
export function fillDays(byDay: UsageBucket[], days: number, today = new Date()): UsageDay[] {
  const found = new Map(byDay.map((b) => [b.key, b]));
  return Array.from({ length: days }, (_, i) => {
    const date = dayKey(new Date(today.getFullYear(), today.getMonth(), today.getDate() - (days - 1 - i)));
    const b = found.get(date);
    return { date, total: b?.total ?? 0, output: b?.tokens.output ?? 0, prompts: b?.prompts ?? 0 };
  });
}

/** Share of input tokens served from cache, or null when there was no input. */
export function cacheHitRate(t: Tokens): number | null {
  const input = t.input + t.cacheCreation + t.cacheRead;
  return input > 0 ? t.cacheRead / input : null;
}

const pct = (ratio: number) => `${Math.round(ratio * 100)}%`;
const sum = (days: UsageDay[]) => days.reduce((a, d) => a + d.total, 0);

function dayLabel(date: string): string {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

/** The session whose shown steps reached the largest context, if any passed the threshold. */
function largestContext(report: UsageReport): { flow: SessionFlow; context: number } | null {
  const all = report.sessionFlows.map((flow) => ({ flow, context: Math.max(0, ...flow.steps.map((s) => s.context ?? 0)) }));
  const top = all.reduce((a, b) => (b.context > a.context ? b : a), { flow: null, context: 0 });
  return top.flow && top.context >= report.largeContextThreshold ? top : null;
}

const URGENCY: Record<Insight['level'], number> = { critical: 0, warn: 1, info: 2, good: 2 };

/**
 * Plain-language observations about a report, warnings first. `days` is the filled series for the
 * same range.
 */
export function usageInsights(report: UsageReport, days: UsageDay[]): Insight[] {
  if (report.total === 0) return [];
  const out: Insight[] = [];

  const hit = cacheHitRate(report.totals);
  if (hit !== null) {
    if (hit >= 0.8) {
      out.push({ level: 'good', title: 'Cache is working well', detail: `${pct(hit)} of input tokens came from cache.` });
    } else if (hit >= 0.5) {
      out.push({ level: 'info', title: `Cache hit rate is ${pct(hit)}`, detail: 'The rest of the input was sent fresh or written to cache.' });
    } else {
      out.push({
        level: 'warn',
        title: 'Low cache reuse',
        detail: `Only ${pct(hit)} of input tokens came from cache. Long gaps between prompts or frequent new sessions may be resending context.`,
      });
    }
  }

  if (days.length >= 30) {
    const last = sum(days.slice(-7));
    const previous = sum(days.slice(-14, -7));
    if (last > 0 && previous > 0) {
      const change = (last - previous) / previous;
      if (Math.abs(change) >= 0.25) {
        out.push({
          level: 'info',
          title:
            last >= 2 * previous
              ? `Usage is ${formatTimes(last / previous)} the previous week`
              : `Usage is ${change > 0 ? 'up' : 'down'} ${pct(Math.abs(change))} week on week`,
          detail: `${formatTokens(last)} tokens in the last 7 days, ${formatTokens(previous)} in the 7 before.`,
        });
      }
    }
  }

  const active = days.filter((d) => d.total > 0);
  if (active.length >= 3) {
    const mean = sum(active) / active.length;
    const peak = active.reduce((a, d) => (d.total > a.total ? d : a));
    if (peak.total >= 2 * mean) {
      out.push({
        level: 'info',
        title: `Busiest day was ${dayLabel(peak.date)}`,
        detail: `${formatTokens(peak.total)} tokens, ${(peak.total / mean).toFixed(1)}× your average active day.`,
      });
    }
  }

  const largeShare = report.largeContextTokens / report.total;
  if (largeShare >= 0.1) {
    const top = largestContext(report);
    out.push({
      level: largeShare >= 0.3 ? 'warn' : 'info',
      title: `${pct(largeShare)} of tokens were used with ${formatTokens(report.largeContextThreshold)} of context or more`,
      detail: `Every reply resends the conversation so far. A fresh session per task, or /compact, keeps the context smaller.${
        top ? ` “${flowTitle(top.flow)}” reached ${formatTokens(top.context)}.` : ''
      }`,
      link: top ? { label: 'Open session', view: 'sessions', sessionId: top.flow.sessionId } : { label: 'View sessions', view: 'sessions' },
    });
  }

  const session = report.bySession[0];
  if (report.bySession.length >= 2 && session.total / report.total >= 0.3) {
    out.push({
      level: 'warn',
      title: `One session used ${pct(session.total / report.total)} of your tokens`,
      detail: `“${session.title || session.key.slice(0, 8)}”. Long sessions resend their history each turn, so a fresh session per task may use less.`,
      ...(report.sessionFlows.some((f) => f.sessionId === session.key) && {
        link: { label: 'Open session', view: 'sessions', sessionId: session.key },
      }),
    });
  }

  if (report.heavyPromptCount > 0) {
    const n = report.heavyPromptCount;
    out.push({
      level: 'info',
      title: `${n} ${n === 1 ? 'prompt' : 'prompts'} used ${formatShare(report.heavyPromptTokens, report.total)} of your tokens`,
      detail: `${n === 1 ? 'It' : 'Each'} used at least 3× your typical prompt (${formatTokens(report.medianPromptTokens)}).`,
      link: { label: n === 1 ? 'Show prompt' : 'Show heaviest prompts', view: 'prompts', sort: 'tokens' },
    });
  }

  if (report.heavySessionCount > 0) {
    const n = report.heavySessionCount;
    out.push({
      level: 'info',
      title: `${report.heavySessionPRCount} of ${n} token-heavy ${n === 1 ? 'session has' : 'sessions have'} a linked PR`,
      detail:
        'These sessions have a step that used at least 3× your typical prompt. The PR may be older than that step or this range, and counts only for the first session linked to it.',
      link: { label: 'View sessions', view: 'sessions' },
    });
  }

  const project = report.byProject[0];
  if (report.byProject.length >= 2 && project.total / report.total >= 0.5) {
    out.push({
      level: 'info',
      title: `Most usage is in ${projectName(project.key)}`,
      detail: `It accounts for ${pct(project.total / report.total)} of tokens across ${report.byProject.length} projects.`,
    });
  }

  const model = report.byModel[0];
  if (report.byModel.length >= 2 && model.total / report.total >= 0.8) {
    out.push({
      level: 'info',
      title: `${model.key} handles most of the work`,
      detail: `It used ${pct(model.total / report.total)} of tokens. A smaller model may suit simpler tasks.`,
    });
  }

  if (report.promptCount > 0) {
    out.push({
      level: 'info',
      title: `About ${formatTokens(report.total / report.promptCount)} tokens per prompt`,
      detail: `Each prompt led to ${(report.messages / report.promptCount).toFixed(1)} replies on average, counting tool steps and subagents.`,
    });
  }

  if (report.skippedLines > 0) {
    const one = report.skippedLines === 1;
    out.push({
      level: 'info',
      title: `${report.skippedLines} transcript ${one ? 'line' : 'lines'} could not be read`,
      detail: 'Totals may be slightly low.',
    });
  }

  return out.sort((a, b) => URGENCY[a.level] - URGENCY[b.level]);
}
