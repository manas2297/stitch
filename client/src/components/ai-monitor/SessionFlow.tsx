import { lazy, Suspense, type Ref } from 'react';

import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '@/components/ui/card';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  flowNotes,
  flowTitle,
  formatTokens,
  openedPRs,
  projectName,
  type SessionPR,
  type UsageReport,
} from '@/lib/claudeUsage';
import LoadingState from '../layout/LoadingState';
import ContextChart from './ContextChart';
import { formatCount } from './format';
import ViewHeading from './ViewHeading';

// React Flow is only needed once a session is drawn.
const FlowGraph = lazy(() => import('./FlowGraph'));

/** One session at a time: how its context grew, then its steps, the tokens between them and the PRs it opened. */
export default function SessionFlow({
  report,
  selected,
  onSelect,
  headingRef,
}: {
  report: UsageReport;
  /** Falls back to the first session when it is not in this range. */
  selected: string | null;
  onSelect: (sessionId: string) => void;
  headingRef: Ref<HTMLHeadingElement>;
}) {
  const flows = report.sessionFlows;
  const flow = flows.find((f) => f.sessionId === selected) ?? flows[0];

  if (!flow) {
    return (
      <div className="flex flex-col gap-2">
        <ViewHeading ref={headingRef}>Session</ViewHeading>
        <p className="text-muted-foreground py-6 text-center text-sm">No prompts in this range.</p>
      </div>
    );
  }

  const count = flow.omittedSteps + flow.steps.length;
  const notes = flowNotes(flow);
  if (report.heavySessionCount === 0) {
    notes.unshift('No token-heavy steps in this range. Showing the sessions that used the most.');
  } else if (report.heavySessionCount > flows.length) {
    notes.unshift(`The list has the ${flows.length} heaviest of ${report.heavySessionCount} token-heavy sessions.`);
  }

  return (
    <div className="flex flex-col gap-6">
      <div className="flex flex-col gap-2">
        <ViewHeading ref={headingRef}>Session</ViewHeading>
        <Select value={flow.sessionId} onValueChange={onSelect}>
          <SelectTrigger aria-label="Session" className="w-full *:data-[slot=select-value]:min-w-0 sm:w-96">
            <SelectValue>
              <span className="truncate">{flowTitle(flow)}</span>
            </SelectValue>
          </SelectTrigger>
          <SelectContent position="popper" align="start" className="max-h-[min(20rem,var(--radix-select-content-available-height))] w-(--radix-select-trigger-width)">
            {flows.map((f) => (
              <SelectItem key={f.sessionId} value={f.sessionId} className="*:[span]:last:min-w-0">
                <span className="flex min-w-0 flex-col">
                  <span className="truncate">{flowTitle(f)}</span>
                  <span className="text-muted-foreground truncate text-xs">
                    {projectName(f.project)} · {formatTokens(f.total)} tokens · {prLabel(openedPRs(f))}
                  </span>
                </span>
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <p className="text-muted-foreground flex flex-wrap gap-x-2 text-xs">
          <span title={flow.project}>{projectName(flow.project)}</span>
          <span>
            {formatCount(count)} {count === 1 ? 'step' : 'steps'}
          </span>
          <span className="text-foreground font-semibold tabular-nums">{formatTokens(flow.total)} tokens</span>
          {flow.heavySteps > 0 && <span>{flow.heavySteps} token-heavy</span>}
        </p>
        {notes.map((note) => (
          <p key={note} className="text-muted-foreground text-xs">
            {note}
          </p>
        ))}
      </div>

      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>Context</CardTitle>
          <CardDescription>
            Every reply resends the conversation so far, so a bigger context makes each prompt cost more.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <ContextChart key={flow.sessionId} flow={flow} threshold={report.largeContextThreshold} />
        </CardContent>
      </Card>

      <Card className="min-w-0">
        <CardHeader>
          <CardTitle>Session flow</CardTitle>
          <CardDescription>
            Each step is a prompt or command. The line after it is the tokens used until the next one.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <Suspense fallback={<LoadingState label="Drawing session…" />}>
            <FlowGraph key={flow.sessionId} flow={flow} title={flowTitle(flow)} median={report.medianPromptTokens} />
          </Suspense>
        </CardContent>
      </Card>
    </div>
  );
}

function prLabel(prs: SessionPR[]): string {
  if (prs.length === 0) return 'No PR';
  return prs.length === 1 ? `PR #${prs[0].number}` : `${prs.length} PRs`;
}
