import type { ReactNode } from 'react';

import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip';
import { formatShare } from '@/lib/claudeUsage';
import { cn } from '@/lib/utils';
import { formatBytes, formatCount } from './format';

export interface BarItem {
  key: string;
  label: ReactNode;
  bytes: number;
  files?: number;
  hint?: string;
  extra?: ReactNode;
  /** Second line under the label. */
  sub?: ReactNode;
  /** Native hover text for the whole row; the click area covers any title set inside it. */
  title?: string;
  /** Makes the row a button named by its label. */
  onOpen?: () => void;
}

/** Ranked horizontal bars sized relative to the largest item, labelled with size and share of total. */
export default function BarList({
  items,
  total,
  empty,
  format = formatBytes,
  unit = 'files',
}: {
  items: BarItem[];
  total: number;
  empty: string;
  /** Formats `bytes`, for lists that rank something other than storage. */
  format?: (n: number) => string;
  /** What `files` counts. */
  unit?: string;
}) {
  if (items.length === 0) return <p className="text-muted-foreground py-4 text-sm">{empty}</p>;
  const max = Math.max(...items.map((i) => i.bytes), 1);

  return (
    <ul className="flex flex-col gap-3">
      {items.map((item) => {
        const row = (
          <li
            key={item.key}
            title={item.title}
            className={cn('flex flex-col gap-1.5', item.onOpen && 'hover:bg-accent/60 relative -mx-2 -my-1.5 rounded-md px-2 py-1.5')}
          >
            <div className="flex items-baseline justify-between gap-3 text-sm">
              <span className="flex min-w-0 items-center gap-2">
                {item.onOpen ? (
                  // The button's ::after covers the row, so all of it can be clicked.
                  <button
                    type="button"
                    onClick={item.onOpen}
                    className="focus-visible:after:ring-ring/50 cursor-pointer truncate text-left font-medium outline-none after:absolute after:inset-0 after:rounded-md focus-visible:after:ring-[3px]"
                  >
                    {item.label}
                  </button>
                ) : (
                  <span className="truncate font-medium">{item.label}</span>
                )}
                {item.extra}
              </span>
              <span className="text-muted-foreground shrink-0 text-xs tabular-nums">
                <span className="text-foreground font-semibold">{format(item.bytes)}</span> · {formatShare(item.bytes, total)}
                {item.files !== undefined && ` · ${formatCount(item.files)} ${unit}`}
              </span>
            </div>
            {item.sub && <div className="text-muted-foreground -mt-1 truncate text-xs">{item.sub}</div>}
            <div className="bg-muted h-1.5 overflow-hidden rounded-full">
              <div className="bg-primary/80 h-full rounded-full" style={{ width: `${(item.bytes / max) * 100}%` }} />
            </div>
          </li>
        );
        if (!item.hint) return row;
        return (
          <Tooltip key={item.key}>
            <TooltipTrigger asChild>{row}</TooltipTrigger>
            <TooltipContent side="top" align="start">
              {item.hint}
            </TooltipContent>
          </Tooltip>
        );
      })}
    </ul>
  );
}
