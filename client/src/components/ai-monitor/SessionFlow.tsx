import { useState } from 'react';
import { CircleDashed, Flame, GitPullRequest, MessageSquareText, SquareTerminal } from 'lucide-react';

import { Badge } from '@/components/ui/Badge';
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover';
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select';
import {
  edgeWidth,
  flowNotes,
  formatTimes,
  formatTokens,
  openedPRs,
  prPlace,
  projectName,
  type SessionFlow as Flow,
  type SessionPR,
  type UsagePrompt,
  type UsageReport,
} from '@/lib/claudeUsage';
import { cn } from '@/lib/utils';
import { PROMPT_LEVELS, formatCount, formatDate, formatShortDate } from './format';

const NODE = 'flex min-w-0 flex-1 flex-col gap-1.5 rounded-lg border px-3 py-2.5 text-left';

const EDGE = { heavy: 'bg-warning', veryHeavy: 'bg-destructive' };

const flowTitle = (f: Flow) => f.title || f.sessionId.slice(0, 8);

/** One session as a chain: prompts and commands, the tokens used between them, and the PRs it opened. */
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
      <Chain key={flow.sessionId} flow={flow} median={report.medianPromptTokens} />
    </div>
  );
}

function prLabel(prs: SessionPR[]): string {
  if (prs.length === 0) return 'No PR';
  return prs.length === 1 ? `PR #${prs[0].number}` : `${prs.length} PRs`;
}

function Chain({ flow, median }: { flow: Flow; median: number }) {
  const largest = Math.max(...flow.steps.map((s) => s.total));
  const opened = openedPRs(flow);
  return (
    <div className="@container">
      <ol
        aria-label={`Steps of ${flowTitle(flow)}`}
        className="grid grid-cols-1 @2xl:grid-cols-[repeat(auto-fill,minmax(16rem,1fr))] @2xl:gap-y-4"
      >
        {flow.steps.map((step, i) => {
          const number = flow.omittedSteps + i + 1;
          return (
            <li key={number} className="flex min-w-0 flex-col @2xl:flex-row">
              <StepNode step={step} number={number} median={median} prs={opened.filter((pr) => pr.step === number)} />
              <Edge step={step} largest={largest} last={i === flow.steps.length - 1} />
            </li>
          );
        })}
        <li className="flex min-w-0 flex-col @2xl:flex-row @2xl:pr-20">
          <Outcome flow={flow} />
        </li>
      </ol>
    </div>
  );
}

function LevelBadge({ level }: { level: NonNullable<UsagePrompt['level']> }) {
  const { badge, label } = PROMPT_LEVELS[level];
  return (
    <Badge variant={badge} className="gap-1 px-2 py-0.5 text-[0.65rem]">
      <Flame aria-hidden /> {label}
    </Badge>
  );
}

function StepNode({ step, number, median, prs }: { step: UsagePrompt; number: number; median: number; prs: SessionPR[] }) {
  const Icon = step.command ? SquareTerminal : MessageSquareText;
  const kind = step.command ? 'Command' : 'Prompt';
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={cn(
            NODE,
            'hover:border-ring focus-visible:border-ring focus-visible:ring-ring/50 cursor-pointer transition-colors outline-none focus-visible:ring-[3px]',
            step.level && PROMPT_LEVELS[step.level].row,
            step.level === 'heavy' && 'border-warning/40',
            step.level === 'veryHeavy' && 'border-destructive/40',
          )}
        >
          <span className="text-muted-foreground flex items-center gap-1.5 text-xs">
            <span className="text-foreground font-semibold tabular-nums">
              <span className="sr-only">Step </span>
              {number}
            </span>
            <Icon aria-hidden className="size-3.5 shrink-0" />
            <span className="sr-only">{kind}</span>
            <span className="truncate">{formatShortDate(step.time)}</span>
          </span>
          <span className={cn('line-clamp-2 text-sm [overflow-wrap:anywhere]', step.command && 'font-mono text-xs')}>{step.text}</span>
          {(step.level || prs.length > 0) && (
            <span className="flex flex-wrap gap-1">
              {step.level && <LevelBadge level={step.level} />}
              {prs.map((pr) => (
                <Badge key={pr.url} variant="green" className="gap-1 px-2 py-0.5 text-[0.65rem]">
                  <GitPullRequest aria-hidden /> PR #{pr.number}
                </Badge>
              ))}
            </span>
          )}
        </button>
      </PopoverTrigger>
      <PopoverContent
        aria-label={`Step ${number} details`}
        collisionPadding={16}
        className="flex max-h-(--radix-popover-content-available-height) w-96 max-w-[calc(100vw-2rem)] flex-col gap-3 overflow-y-auto text-sm"
      >
        <StepDetail step={step} kind={kind} number={number} median={median} prs={prs} />
      </PopoverContent>
    </Popover>
  );
}

function StepDetail({
  step,
  kind,
  number,
  median,
  prs,
}: {
  step: UsagePrompt;
  kind: string;
  number: number;
  median: number;
  prs: SessionPR[];
}) {
  const rows: [string, string][] = [
    ['Tokens', step.level ? `${formatTokens(step.total)} (${formatTimes(step.total / median)} your typical prompt)` : formatTokens(step.total)],
    ['Cache read', formatTokens(step.tokens.cacheRead)],
    ['Cache write', formatTokens(step.tokens.cacheCreation)],
    ['Output', formatTokens(step.tokens.output)],
    ['Input', formatTokens(step.tokens.input)],
    ['Replies', formatCount(step.replies)],
  ];
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-muted-foreground text-xs">
          {kind} {number} · {formatDate(step.time)}
        </p>
        {step.level && <LevelBadge level={step.level} />}
      </div>
      <div>
        <p className={cn('[overflow-wrap:anywhere] whitespace-pre-wrap', step.command && 'font-mono text-xs')}>{step.text}</p>
        {step.truncated && <p className="text-muted-foreground mt-1 text-xs">Shortened to 500 characters</p>}
      </div>
      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1 text-xs">
        {rows.map(([label, value]) => (
          <div key={label} className="contents">
            <dt className="text-muted-foreground">{label}</dt>
            <dd className="text-right tabular-nums">{value}</dd>
          </div>
        ))}
        <dt className="text-muted-foreground">Project</dt>
        <dd className="text-right [overflow-wrap:anywhere]">{step.project}</dd>
      </dl>
      {prs.length > 0 && (
        <p className="flex flex-wrap gap-x-2 text-xs">
          First linked here:
          {prs.map((pr) => (
            <PRLink key={pr.url} pr={pr} />
          ))}
        </p>
      )}
    </>
  );
}

/** Tokens used after a step. Points down in one column, right when the chain runs across. */
function Edge({ step, largest, last }: { step: UsagePrompt; largest: number; last: boolean }) {
  const width = edgeWidth(step.total, largest);
  const color = step.level ? EDGE[step.level] : 'bg-primary';
  // The head is always wider than the line, so the direction shows on thick edges too.
  const size = { '--edge': `${width}px`, '--head': `${width + 8}px`, '--tip': `${width / 2 + 5}px` } as React.CSSProperties;
  return (
    <div className="flex shrink-0 items-center gap-2 py-1 pl-3 @2xl:w-20 @2xl:flex-col-reverse @2xl:justify-center @2xl:gap-0.5 @2xl:px-1 @2xl:py-0">
      <div aria-hidden style={size} className="flex w-6 flex-col items-center @2xl:w-full @2xl:flex-row">
        <span
          className={cn(
            'h-6 @2xl:h-auto @2xl:flex-1',
            width > 0
              ? cn('w-(--edge) @2xl:h-(--edge) @2xl:w-auto', color)
              : 'border-muted-foreground/60 border-l border-dashed @2xl:border-t @2xl:border-l-0',
          )}
        />
        <span
          className={cn(
            'h-(--tip) w-(--head) shrink-0 [clip-path:polygon(0_0,100%_0,50%_100%)]',
            '@2xl:h-(--head) @2xl:w-(--tip) @2xl:[clip-path:polygon(0_0,100%_50%,0_100%)]',
            width > 0 ? color : 'bg-muted-foreground',
          )}
        />
      </div>
      <span className="text-xs font-semibold tabular-nums">
        {formatTokens(step.total)}
        <span className="sr-only"> tokens until the {last ? 'result' : 'next step'}</span>
      </span>
    </div>
  );
}

function PRLink({ pr }: { pr: SessionPR }) {
  return (
    <a
      href={pr.url}
      target="_blank"
      rel="noreferrer"
      title={pr.repository}
      className="text-primary font-semibold underline-offset-4 hover:underline"
    >
      #{pr.number}
    </a>
  );
}

function Outcome({ flow }: { flow: Flow }) {
  const opened = openedPRs(flow);
  const elsewhere = flow.prs.filter((pr) => pr.openedElsewhere);
  const alsoLinked = elsewhere.length > 0 && (
    <p className="text-muted-foreground flex flex-wrap gap-x-1.5 text-xs">
      Also linked, opened in another session:
      {elsewhere.map((pr) => (
        <PRLink key={pr.url} pr={pr} />
      ))}
    </p>
  );
  if (opened.length === 0) {
    return (
      <div className={cn(NODE, 'text-muted-foreground border-dashed')}>
        <span className="text-foreground flex items-center gap-1.5 text-sm font-semibold">
          <CircleDashed aria-hidden className="size-4" /> No PR
        </span>
        {alsoLinked || <span className="text-xs">None linked to this session</span>}
      </div>
    );
  }
  return (
    <div className={cn(NODE, 'border-success/40 bg-success/5')}>
      <span className="flex items-center gap-1.5 text-sm font-semibold">
        <GitPullRequest aria-hidden className="text-success size-4" /> {opened.length === 1 ? 'PR' : `${opened.length} PRs`}
      </span>
      <ul className="flex flex-col gap-0.5 text-xs">
        {opened.map((pr) => (
          <li key={pr.url} className="flex flex-wrap gap-x-1.5">
            <PRLink pr={pr} />
            <span className="text-muted-foreground">{prPlace(pr, flow)}</span>
          </li>
        ))}
      </ul>
      {alsoLinked}
    </div>
  );
}
