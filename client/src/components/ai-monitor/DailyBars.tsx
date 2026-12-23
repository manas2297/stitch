import { useState, type ReactNode } from 'react';

import { cn } from '@/lib/utils';

/** Formats a YYYY-MM-DD calendar day without shifting it across timezones. */
export function shortDate(iso: string) {
  const [y, m, d] = iso.split('-').map(Number);
  return new Date(y, m - 1, d).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

/** One bar per day, oldest first and ending today, with a hover tooltip. */
export default function DailyBars({
  dates,
  values,
  label,
  tooltip,
}: {
  dates: string[];
  values: number[];
  label: string;
  tooltip: (index: number) => ReactNode;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(...values, 1);

  return (
    <div className="relative" role="img" aria-label={label}>
      {hover !== null && dates[hover] && (
        <div
          className="bg-popover text-popover-foreground pointer-events-none absolute -top-2 z-10 -translate-x-1/2 -translate-y-full rounded-md border px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md"
          style={{ left: `${((hover + 0.5) / dates.length) * 100}%` }}
        >
          <div className="font-semibold">{shortDate(dates[hover])}</div>
          <div className="text-muted-foreground">{tooltip(hover)}</div>
        </div>
      )}
      <div className="flex h-36 items-end border-b" onMouseLeave={() => setHover(null)}>
        {dates.map((date, i) => (
          <div
            key={date}
            className="flex h-full flex-1 cursor-default items-end px-px"
            onMouseEnter={() => setHover(i)}
          >
            <div
              className={cn(
                'w-full rounded-t-[4px] transition-colors',
                hover === i ? 'bg-primary' : 'bg-primary/70',
                values[i] > 0 && 'min-h-0.5',
              )}
              style={{ height: `${(values[i] / max) * 100}%` }}
            />
          </div>
        ))}
      </div>
      <div className="text-muted-foreground mt-1.5 flex justify-between text-[0.68rem]">
        <span>{shortDate(dates[0])}</span>
        <span>{shortDate(dates[Math.floor(dates.length / 2)])}</span>
        <span>Today</span>
      </div>
    </div>
  );
}
