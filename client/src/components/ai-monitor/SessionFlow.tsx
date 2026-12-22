import { lazy, Suspense, useState } from 'react';

import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  flowNotes,
  formatTokens,
  openedPRs,
  projectName,
  type SessionFlow as Flow,
  type SessionPR,
  type UsageReport,
} from '@/lib/claudeUsage';
import LoadingState from '../layout/LoadingState';
import { formatCount } from './format';

// React Flow is only needed once a session is drawn.
const FlowGraph = lazy(() => import('./FlowGraph'));

const flowTitle = (f: Flow) => f.title || f.sessionId.slice(0, 8);

/** Picks a session and draws it: prompts and commands, the tokens used between them, and the PRs it opened. */
export default function SessionFlow({ report }: { report: UsageReport }) {
  const [selected, setSelected] = useState<string | null>(null);
  const flows = report.sessionFlows;
  const flow = flows.find((f) => f.sessionId === selected) ?? flows[0];

  if (!flow) return <p className="text-muted-foreground py-6 text-center text-sm">No prompts in this range.</p>;

  const count = flow.omittedSteps + flow.steps.length;
  const notes = flowNotes(flow);
  if (report.heavySessionCount === 0) {
    notes.unshift('No token-heavy steps in this range. Showing the sessions that used the most.');
  } else if (report.heavySessionCount > flows.length) {
    notes.unshift(`The list has the ${flows.length} heaviest of ${report.heavySessionCount} token-heavy sessions.`);
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2">
        <Select value={flow.sessionId} onValueChange={setSelected}>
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
      <Suspense fallback={<LoadingState label="Drawing session…" />}>
        <FlowGraph key={flow.sessionId} flow={flow} title={flowTitle(flow)} median={report.medianPromptTokens} />
      </Suspense>
    </div>
  );
}

function prLabel(prs: SessionPR[]): string {
  if (prs.length === 0) return 'No PR';
  return prs.length === 1 ? `PR #${prs[0].number}` : `${prs.length} PRs`;
}
