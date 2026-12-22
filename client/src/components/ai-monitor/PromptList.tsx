import { useLayoutEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, Flame, Search } from 'lucide-react';

import { Badge } from '@/components/ui/Badge';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { flowTitle, formatTimes, formatTokens, projectName, promptsByTokens, type UsagePrompt, type UsageReport } from '@/lib/claudeUsage';
import type { PromptSort, ViewLink } from '@/lib/monitorView';
import { cn } from '@/lib/utils';
import { PROMPT_LEVELS, formatCount, formatDate, timeAgo } from './format';

const PAGE = 20;

/** Searchable prompt history with the tokens each prompt led to; expensive prompts are highlighted. */
export default function PromptList({
  report,
  sort,
  onSort,
  onOpen,
}: {
  report: UsageReport;
  sort: PromptSort;
  onSort: (sort: PromptSort) => void;
  onOpen: (link: ViewLink) => void;
}) {
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);
  const prompts = useMemo(() => (sort === 'tokens' ? promptsByTokens(report) : report.recentPrompts), [report, sort]);

  const sessions = useMemo(() => new Map(report.sessionFlows.map((f) => [f.sessionId, flowTitle(f)])), [report]);

  const q = query.trim().toLowerCase();
  const rows = useMemo(
    () => (q ? prompts.filter((p) => p.text.toLowerCase().includes(q) || p.project.toLowerCase().includes(q)) : prompts),
    [prompts, q],
  );
  const visible = rows.slice(0, limit);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="relative w-full sm:w-72">
          <Search className="text-muted-foreground absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
          <Input
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setLimit(PAGE);
            }}
            placeholder="Search prompts or projects…"
            aria-label="Search prompts or projects"
            className="h-8 pl-8 text-sm"
          />
        </div>
        <Tabs
          value={sort}
          onValueChange={(v) => {
            onSort(v as PromptSort);
            setLimit(PAGE);
          }}
        >
          <TabsList aria-label="Sort prompts">
            <TabsTrigger value="newest" className="px-3 text-xs">
              Newest
            </TabsTrigger>
            <TabsTrigger value="tokens" className="px-3 text-xs">
              Most tokens
            </TabsTrigger>
          </TabsList>
        </Tabs>
      </div>

      {visible.length === 0 ? (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {prompts.length ? 'No prompts match.' : 'No prompts in this range.'}
        </p>
      ) : (
        <ul className="divide-y overflow-hidden rounded-lg border">
          {visible.map((p, i) => (
            // While searching, show the whole text so the match is never hidden.
            <PromptRow
              key={`${p.sessionId}:${p.time}:${i}`}
              prompt={p}
              median={report.medianPromptTokens}
              showAll={q !== ''}
              session={sessions.get(p.sessionId)}
              onOpen={() => onOpen({ view: 'sessions', sessionId: p.sessionId })}
            />
          ))}
        </ul>
      )}

      <div className="text-muted-foreground flex items-center justify-between text-xs">
        <span>
          Showing {visible.length} of {rows.length}
          {report.promptCount > prompts.length &&
            ` (${sort === 'tokens' ? 'heaviest and latest' : 'latest'} ${prompts.length} of ${report.promptCount} prompts loaded)`}
        </span>
        {rows.length > limit && (
          <Button size="sm" variant="ghost" onClick={() => setLimit((l) => l + PAGE)}>
            Show more
          </Button>
        )}
      </div>
    </div>
  );
}

function PromptRow({
  prompt: p,
  median,
  showAll,
  session,
  onOpen,
}: {
  prompt: UsagePrompt;
  median: number;
  showAll: boolean;
  /** Title of the prompt's session, when that session can be opened. */
  session?: string;
  onOpen: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [clipped, setClipped] = useState(false);
  const text = useRef<HTMLParagraphElement>(null);
  const expanded = open || showAll;
  const level = p.level && PROMPT_LEVELS[p.level];

  useLayoutEffect(() => {
    const el = text.current;
    if (!el || expanded) return;
    const measure = () => setClipped(el.scrollHeight > el.clientHeight + 1);
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(el);
    return () => observer.disconnect();
  }, [p.text, expanded]);

  return (
    <li className={cn('px-3 py-2.5', level && level.row)}>
      <div className="flex items-start justify-between gap-3">
        <p
          ref={text}
          className={cn('min-w-0 text-sm [overflow-wrap:anywhere] whitespace-pre-wrap', !expanded && 'line-clamp-3')}
        >
          {p.text}
        </p>
        {level && (
          <Tooltip>
            <TooltipTrigger asChild>
              <Badge variant={level.badge} tabIndex={0} className="shrink-0 cursor-default gap-1 px-2 py-0.5 text-[0.65rem]">
                <Flame aria-hidden /> {level.label}
              </Badge>
            </TooltipTrigger>
            <TooltipContent side="top">
              {formatTimes(p.total / median)} your typical prompt ({formatTokens(median)} tokens)
            </TooltipContent>
          </Tooltip>
        )}
      </div>
      <div className="text-muted-foreground mt-1 flex flex-wrap items-center gap-x-2 text-xs">
        <span className="text-foreground font-semibold tabular-nums" title="Tokens used after this prompt, until your next prompt or command in the session">
          {formatTokens(p.total)} tokens
        </span>
        <span>
          {formatCount(p.replies)} {p.replies === 1 ? 'reply' : 'replies'}
        </span>
        <span title={p.project}>{projectName(p.project)}</span>
        <span title={formatDate(p.time)}>{timeAgo(p.time)}</span>
        {p.truncated && <span>Shortened to 500 characters</span>}
        {clipped && !showAll && (
          <button type="button" className="hover:text-foreground underline" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            {open ? 'Show less' : 'Show full text'}
          </button>
        )}
        {session !== undefined && (
          <Button size="xs" variant="ghost" className="ml-auto" aria-label={`Open session ${session}`} onClick={onOpen}>
            Open session <ArrowRight />
          </Button>
        )}
      </div>
    </li>
  );
}
