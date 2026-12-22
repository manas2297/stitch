import { useState, type KeyboardEvent } from 'react';
import { FoldVertical } from 'lucide-react';

import { clampIndex, contextHeadline, formatTokens, type SessionFlow } from '@/lib/claudeUsage';
import { cn } from '@/lib/utils';

const times = (n: number) => (n === 1 ? 'once' : `${n} times`);

/** The context size at each step of a session, with the points where it was compacted. */
export default function ContextChart({ flow, threshold }: { flow: SessionFlow; threshold: number }) {
  const [remembered, setRemembered] = useState(0);
  const [open, setOpen] = useState(false);
  const steps = flow.steps.map((s, i) => ({
    number: flow.omittedSteps + i + 1,
    text: s.text.split('\n', 1)[0],
    context: s.context ?? 0,
    total: s.total,
    compactions: s.compactions ?? 0,
  }));
  const last = steps.length - 1;
  const max = Math.max(...steps.map((s) => s.context));
  const peak = steps.find((s) => s.context === max);
  const compactions = steps.reduce((n, s) => n + s.compactions, 0);
  const showThreshold = max >= threshold;
  // Another range or a rescan can leave the session with fewer steps than when this was set.
  const active = clampIndex(remembered, steps.length);
  const step = steps[active];
  const contextText = (context: number) => (context > 0 ? `${formatTokens(context)} tokens of context` : 'No context recorded');

  const show = (i: number) => {
    setRemembered(i);
    setOpen(true);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    const next = { ArrowLeft: active - 1, ArrowDown: active - 1, ArrowRight: active + 1, ArrowUp: active + 1, Home: 0, End: last }[e.key];
    if (e.key === 'Escape') setOpen(false);
    if (next === undefined) return;
    e.preventDefault();
    show(clampIndex(next, steps.length));
  };

  return (
    <div className="flex flex-col gap-4">
      <div>
        <div className="text-lg font-bold tracking-tight">{contextHeadline(flow)}</div>
        <div className="text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs">
          {flow.omittedSteps > 0 && (max > 0 || compactions > 0) && <span>In the steps shown:</span>}
          {max > 0 && steps.length > 1 && (
            <span>
              Largest at step {peak.number}: {formatTokens(max)}
            </span>
          )}
          {compactions > 0 && (
            <span className="flex items-center gap-1">
              <FoldVertical aria-hidden className="text-foreground size-3.5" /> Compacted {times(compactions)}
            </span>
          )}
        </div>
      </div>

      {max > 0 && (
        <div className={cn(showThreshold && 'pr-10')}>
          {/* A slider gives one tab stop, arrow keys, and a spoken value for each step. */}
          <div
            role="slider"
            tabIndex={0}
            aria-label="Context at each step"
            aria-readonly
            aria-valuemin={steps[0].number}
            aria-valuemax={steps[last].number}
            aria-valuenow={step.number}
            aria-valuetext={describe(step)}
            onKeyDown={onKeyDown}
            onFocus={() => setOpen(true)}
            onBlur={() => setOpen(false)}
            onMouseLeave={() => setOpen(false)}
            className="focus-visible:ring-ring/50 relative rounded-sm outline-none focus-visible:ring-[3px]"
          >
            {open && (
              <div
                className="bg-popover text-popover-foreground pointer-events-none absolute top-full z-10 mt-1 w-max max-w-[min(18rem,100%)] rounded-md border px-2.5 py-1.5 text-xs shadow-md"
                // Below the chart, so it hides neither the headline nor a bar. Shifting by its own share of
                // the width keeps it inside the chart.
                style={{ left: `${position(active)}%`, transform: `translateX(-${position(active)}%)` }}
              >
                <div className="font-semibold">Step {step.number}</div>
                <div className="truncate">{step.text}</div>
                <div className="text-muted-foreground">
                  <div>{contextText(step.context)}</div>
                  <div>{formatTokens(step.total)} tokens used</div>
                  {step.compactions > 0 && (
                    <div className="text-foreground flex items-center gap-1">
                      <FoldVertical aria-hidden className="size-3" /> Compacted {times(step.compactions)} during this step
                    </div>
                  )}
                </div>
              </div>
            )}
            {compactions > 0 && (
              <div className="relative h-5">
                {steps.map(
                  (s, i) =>
                    s.compactions > 0 && (
                      <FoldVertical
                        key={s.number}
                        aria-hidden
                        className="absolute top-0.5 size-3.5 -translate-x-1/2"
                        style={{ left: `${position(i)}%` }}
                      />
                    ),
                )}
              </div>
            )}
            <div className="relative flex h-36 border-b">
              {steps.map((s, i) => (
                <div
                  key={s.number}
                  className="flex h-full min-w-0 flex-1 cursor-default items-end justify-center px-[min(1px,12%)]"
                  onMouseEnter={() => show(i)}
                >
                  <div
                    className={cn(
                      'w-full max-w-6 rounded-t-[min(4px,40%)] transition-colors',
                      open && active === i ? 'bg-primary' : 'bg-primary/70',
                      s.context > 0 && 'min-h-0.5',
                    )}
                    style={{ height: `${(s.context / max) * 100}%` }}
                  />
                </div>
              ))}
              {showThreshold && (
                <div
                  aria-hidden
                  className="border-foreground/60 pointer-events-none absolute inset-x-0 border-t border-dashed"
                  style={{ bottom: `${(threshold / max) * 100}%` }}
                >
                  <span className="text-muted-foreground absolute left-full ml-1.5 -translate-y-1/2 text-[0.68rem] tabular-nums">
                    {formatTokens(threshold)}
                  </span>
                </div>
              )}
            </div>
          </div>
          <div className="text-muted-foreground mt-1.5 flex justify-between text-[0.68rem]">
            {last === 0 ? (
              <span className="mx-auto">Step {steps[0].number}</span>
            ) : (
              <>
                <span>Step {steps[0].number}</span>
                <span>Step {steps[last].number}</span>
              </>
            )}
          </div>
        </div>
      )}

      <div className="sr-only">
        <table>
          <caption>Context at each step</caption>
          <thead>
            <tr>
              <th>Step</th>
              <th>Prompt or command</th>
              <th>Context in tokens</th>
              <th>Tokens used</th>
              <th>Compactions</th>
            </tr>
          </thead>
          <tbody>
            {steps.map((s) => (
              <tr key={s.number}>
                <td>{s.number}</td>
                <td>{s.text}</td>
                <td>{s.context || 'Not recorded'}</td>
                <td>{s.total}</td>
                <td>{s.compactions}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );

  /** Centre of a step's column, in percent of the chart width. */
  function position(i: number) {
    return ((i + 0.5) / steps.length) * 100;
  }

  function describe(s: (typeof steps)[number]) {
    const compacted = s.compactions > 0 ? `, compacted ${times(s.compactions)}` : '';
    return `Step ${s.number}, ${s.text}. ${contextText(s.context)}, ${formatTokens(s.total)} tokens used${compacted}`;
  }
}
