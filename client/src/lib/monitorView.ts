/** What the AI Monitor shows for Claude. */
export type UsageView = 'overview' | 'sessions' | 'prompts';
export type MonitorView = UsageView | 'storage';

export type PromptSort = 'newest' | 'tokens';

/** Where a button outside the view tabs leads. */
export type ViewLink = { view: 'sessions'; sessionId?: string } | { view: 'prompts'; sort: PromptSort };

export const VIEWS: { id: MonitorView; label: string }[] = [
  { id: 'overview', label: 'Overview' },
  { id: 'sessions', label: 'Sessions' },
  { id: 'prompts', label: 'Prompts' },
  { id: 'storage', label: 'Storage' },
];

/** Usage ranges in days. */
export const RANGES = [7, 30, 90];

/** Reads a saved view. Older versions saved "usage", which is the overview now. */
export const parseView = (saved: string | null): MonitorView => VIEWS.find((v) => v.id === saved)?.id ?? 'overview';

export const parseRange = (saved: string | null): number => RANGES.find((r) => String(r) === saved) ?? 30;
