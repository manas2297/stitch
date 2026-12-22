import { useEffect, useMemo, useState } from 'react';
import { DatabaseZap, FolderSearch, MessageSquareText, PenLine, Sigma } from 'lucide-react';

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { EmptyState } from '@/components/ui/EmptyState';
import { StatCard } from '@/components/ui/StatCard';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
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
import { cn } from '@/lib/utils';
import { apiFetch } from '../../store/useAppStore';
import LoadingState, { ErrorMessage } from '../layout/LoadingState';
import BarList, { type BarItem } from './BarList';
import { formatCount } from './format';
import InsightList from './InsightList';
import PromptList from './PromptList';
import SessionFlow from './SessionFlow';
import UsageChart from './UsageChart';

const RANGES = [7, 30, 90];

const toItem = (b: UsageBucket, label: BarItem['label'], sub?: BarItem['sub']): BarItem => ({
  key: b.key,
  label,
  bytes: b.total,
  files: b.messages,
  sub,
});

/** Claude token usage, insights and prompt history, read from local Claude Code transcripts. */
export default function UsagePanel({ refreshKey }: { refreshKey: number }) {
  const [range, setRange] = useState(30);
  // The range travels with its report, so the chart never mixes a new range with old data.
  const [data, setData] = useState<{ report: UsageReport; range: number } | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let stale = false;
    setLoading(true);
    setError(null);
    (async () => {
      try {
        const res = await apiFetch(`/api/usage/claude?days=${range}`);
        const json = await res.json();
        if (!res.ok) throw new Error(json.error || 'Failed to read Claude usage');
        if (!stale) setData({ report: json, range });
      } catch (e) {
        if (stale) return;
        setError(e.message);
        setData(null);
      } finally {
        if (!stale) setLoading(false);
      }
    })();
    return () => {
      stale = true;
    };
  }, [range, refreshKey]);

  const days = useMemo(() => (data ? fillDays(data.report.byDay, data.range) : []), [data]);
  const insights = useMemo(() => (data ? usageInsights(data.report, days) : []), [data, days]);
  const report = data?.report;
  const active = report && (report.total > 0 || report.promptCount > 0);

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-muted-foreground text-xs">Read from Claude Code transcripts on this machine.</p>
        <Tabs value={String(range)} onValueChange={(v) => setRange(Number(v))}>
          <TabsList aria-label="Usage range">
            {RANGES.map((r) => (
              <TabsTrigger key={r} value={String(r)} className="px-3 text-xs">
                {r} days
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
      </div>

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
                  <InsightList insights={insights} />
                ) : (
                  <p className="text-muted-foreground text-sm">Not enough activity for insights yet.</p>
                )}
              </CardContent>
            </Card>
          </div>

          <Card className="min-w-0">
            <CardHeader>
              <CardTitle>Session flow</CardTitle>
              <CardDescription>
                Each step is a prompt or command. The line after it is the tokens used until the next one.
              </CardDescription>
            </CardHeader>
            <CardContent>
              <SessionFlow report={report} />
            </CardContent>
          </Card>

          <UsageBreakdowns report={report} />

          <Card>
            <CardHeader>
              <CardTitle>Prompts</CardTitle>
              <CardDescription>What you asked Claude, and the tokens used after each prompt</CardDescription>
            </CardHeader>
            <CardContent>
              <PromptList report={report} />
            </CardContent>
          </Card>
        </div>
      )}
    </div>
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

function UsageBreakdowns({ report }: { report: UsageReport }) {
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
        description="Top 10, named by their first prompt in this range"
        total={report.total}
        unit="replies"
        items={report.bySession.slice(0, 10).map((b) =>
          toItem(
            b,
            <span title={b.title || b.key}>{b.title || b.key.slice(0, 8)}</span>,
            b.project && <span title={b.project}>{projectName(b.project)}</span>,
          ),
        )}
      />
    </div>
  );
}
