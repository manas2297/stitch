import { useMemo, type Ref } from 'react';
import { DatabaseZap, FolderSearch, MessageSquareText, PenLine, Sigma } from 'lucide-react';

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/EmptyState';
import { StatCard } from '@/components/ui/StatCard';
import {
  SESSION_CAP,
  cacheHitRate,
  fillDays,
  formatTokens,
  projectName,
  usageInsights,
  type UsageBucket,
  type UsageReport,
} from '@/lib/claudeUsage';
import type { PromptSort, UsageView, ViewLink } from '@/lib/monitorView';
import { cn } from '@/lib/utils';
import LoadingState, { ErrorMessage } from '../layout/LoadingState';
import BarList, { type BarItem } from './BarList';
import { formatCount } from './format';
import InsightList from './InsightList';
import PromptList from './PromptList';
import SessionFlow from './SessionFlow';
import UsageChart from './UsageChart';
import type useClaudeUsage from './useClaudeUsage';
import type { LoadedUsage } from './useClaudeUsage';
import ViewHeading from './ViewHeading';

const toItem = (b: UsageBucket, label: BarItem['label'], sub?: BarItem['sub']): BarItem => ({
  key: b.key,
  label,
  bytes: b.total,
  files: b.messages,
  sub,
});

/** One view of Claude token usage, read from local Claude Code transcripts. */
export default function UsagePanel({
  view,
  usage: { data, loading, error },
  sessionId,
  onSession,
  sort,
  onSort,
  onOpen,
  headingRef,
}: {
  view: UsageView;
  usage: ReturnType<typeof useClaudeUsage>;
  sessionId: string | null;
  onSession: (sessionId: string) => void;
  sort: PromptSort;
  onSort: (sort: PromptSort) => void;
  onOpen: (link: ViewLink) => void;
  headingRef: Ref<HTMLHeadingElement>;
}) {
  const report = data?.report;
  const active = report && (report.total > 0 || report.promptCount > 0);

  return (
    <div className="flex flex-col gap-6">
      {error && <ErrorMessage>{error}</ErrorMessage>}
      {loading && !report && <LoadingState label="Reading transcripts…" />}

      {report && !active && (
        <Card>
          <EmptyState
            icon={report.exists ? MessageSquareText : FolderSearch}
            title={report.exists ? `No Claude activity in the last ${data.range} days` : 'No Claude Code transcripts found'}
            description={
              report.exists ? 'Try a longer range.' : 'Usage appears here after you use Claude Code on this machine.'
            }
          />
        </Card>
      )}

      {report && active && (
        <div className={cn('flex flex-col gap-6 transition-opacity', loading && 'opacity-60')}>
          {view === 'overview' && <Overview data={data} onOpen={onOpen} />}
          {view === 'sessions' && (
            <SessionFlow report={report} selected={sessionId} onSelect={onSession} headingRef={headingRef} />
          )}
          {view === 'prompts' && (
            <Card>
              <CardHeader>
                <ViewHeading ref={headingRef}>Prompts</ViewHeading>
                <CardDescription>What you asked Claude, and the tokens used after each prompt</CardDescription>
              </CardHeader>
              <CardContent>
                <PromptList report={report} sort={sort} onSort={onSort} onOpen={onOpen} />
              </CardContent>
            </Card>
          )}
        </div>
      )}

      <p className="text-muted-foreground text-xs">Read from Claude Code transcripts on this machine.</p>
    </div>
  );
}

function Overview({ data: { report, range }, onOpen }: { data: LoadedUsage; onOpen: (link: ViewLink) => void }) {
  const days = useMemo(() => fillDays(report.byDay, range), [report, range]);
  const insights = useMemo(() => usageInsights(report, days), [report, days]);
  return (
    <>
      <UsageStats report={report} />

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-5">
        <div className="flex min-w-0 flex-col gap-6 lg:col-span-3">
          <Card>
            <CardHeader>
              <CardTitle>Daily usage</CardTitle>
              <CardDescription>Total includes cache reads, which repeat on every turn</CardDescription>
            </CardHeader>
            <CardContent>
              <UsageChart days={days} />
            </CardContent>
          </Card>
          <TokenTypes report={report} />
        </div>
        <Card className="lg:col-span-2">
          <CardHeader>
            <CardTitle>Insights</CardTitle>
            <CardDescription>Patterns in how you use Claude</CardDescription>
          </CardHeader>
          <CardContent>
            {insights.length > 0 ? (
              <InsightList insights={insights} onOpen={onOpen} />
            ) : (
              <p className="text-muted-foreground text-sm">Not enough activity for insights yet.</p>
            )}
          </CardContent>
        </Card>
      </div>

      <UsageBreakdowns report={report} onOpen={onOpen} />
    </>
  );
}

function UsageStats({ report }: { report: UsageReport }) {
  const hit = cacheHitRate(report.totals);
  const cacheShare = report.total > 0 ? Math.round((report.totals.cacheRead / report.total) * 100) : 0;
  const sessions = report.bySession.length;
  return (
    <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
      <StatCard
        icon={Sigma}
        variant="blue"
        value={formatTokens(report.total)}
        label="Total tokens"
        sublabel={`${cacheShare}% are cache reads`}
      />
      <StatCard
        icon={PenLine}
        variant="purple"
        value={formatTokens(report.totals.output)}
        label="Output tokens"
        sublabel={`${formatCount(report.messages)} replies`}
      />
      <StatCard
        icon={MessageSquareText}
        variant="orange"
        value={formatCount(report.promptCount)}
        label="Prompts"
        sublabel={`${sessions >= SESSION_CAP ? `${SESSION_CAP}+` : sessions} ${sessions === 1 ? 'session' : 'sessions'}`}
      />
      <StatCard
        icon={DatabaseZap}
        variant="green"
        value={hit === null ? '—' : `${Math.round(hit * 100)}%`}
        label="Cache hit rate"
        sublabel="Input tokens served from cache"
      />
    </div>
  );
}

function BreakdownCard({
  title,
  description,
  items,
  total,
  unit,
  className,
}: {
  title: string;
  description: string;
  items: BarItem[];
  total: number;
  unit?: string;
  className?: string;
}) {
  return (
    <Card className={cn('min-w-0', className)}>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{description}</CardDescription>
      </CardHeader>
      <CardContent>
        <BarList total={total} items={items} empty="No token usage in this range." format={formatTokens} unit={unit} />
      </CardContent>
    </Card>
  );
}

/** Sits under the daily chart, where it fills the height the insights card needs. */
function TokenTypes({ report: { totals, total } }: { report: UsageReport }) {
  const types: [string, number, string][] = [
    ['Cache read', totals.cacheRead, 'Context reused from earlier turns'],
    ['Cache write', totals.cacheCreation, 'Context saved so later turns can reuse it'],
    ['Output', totals.output, 'What Claude wrote'],
    ['Input', totals.input, 'New input that was not cached'],
  ];
  return (
    <BreakdownCard
      className="flex-1"
      title="Token types"
      description="What the total is made of"
      total={total}
      items={types.map(([label, value, hint]) => ({ key: label, label, bytes: value, hint }))}
    />
  );
}

function UsageBreakdowns({ report, onOpen }: { report: UsageReport; onOpen: (link: ViewLink) => void }) {
  const canOpen = new Set(report.sessionFlows.map((f) => f.sessionId));
  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      <BreakdownCard
        title="By model"
        description="Tokens and replies per model"
        total={report.total}
        unit="replies"
        items={report.byModel.map((b) => toItem(b, b.key))}
      />
      <BreakdownCard
        title="By project"
        description="Top 10, by the folder each session started in"
        total={report.total}
        unit="replies"
        items={report.byProject.slice(0, 10).map((b) => toItem(b, <span title={b.key}>{projectName(b.key)}</span>))}
      />
      <BreakdownCard
        className="lg:col-span-2"
        title="Heaviest sessions"
        description="Top 10, named by their title or first prompt"
        total={report.total}
        unit="replies"
        items={report.bySession.slice(0, 10).map((b) => ({
          ...toItem(
            b,
            <span title={b.title || b.key}>{b.title || b.key.slice(0, 8)}</span>,
            b.project && <span title={b.project}>{projectName(b.project)}</span>,
          ),
          onOpen: canOpen.has(b.key) ? () => onOpen({ view: 'sessions', sessionId: b.key }) : undefined,
        }))}
      />
    </div>
  );
}
