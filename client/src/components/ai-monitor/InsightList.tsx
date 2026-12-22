import { AlertOctagon, AlertTriangle, CheckCircle2, Info, Trash2 } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';
import type { ActionRef, Insight } from './types';

const LEVELS: Record<Insight['level'], { icon: typeof Info; className: string; label: string }> = {
  critical: { icon: AlertOctagon, className: 'text-destructive', label: 'Critical' },
  warn: { icon: AlertTriangle, className: 'text-warning', label: 'Warning' },
  info: { icon: Info, className: 'text-primary', label: 'Note' },
  good: { icon: CheckCircle2, className: 'text-success', label: 'OK' },
};

/** Insights with a level icon, and a cleanup button on those that carry an action. */
export default function InsightList({ insights, onAction }: { insights: Insight[]; onAction?: (ref: ActionRef) => void }) {
  return (
    <ul className="flex flex-col divide-y">
      {insights.map((ins) => {
        const lvl = LEVELS[ins.level];
        const Icon = lvl.icon;
        return (
          <li key={ins.title} className="flex gap-3 py-3 first:pt-0 last:pb-0">
            <Icon className={cn('mt-0.5 size-4 shrink-0', lvl.className)} aria-label={lvl.label} />
            <div className="min-w-0 flex-1 [overflow-wrap:anywhere]">
              <div className="text-sm font-semibold">{ins.title}</div>
              <p className="text-muted-foreground mt-0.5 text-xs leading-relaxed">{ins.detail}</p>
              {ins.action && onAction && (
                <Button size="xs" variant="outline" className="mt-2" onClick={() => onAction(ins.action!)}>
                  <Trash2 /> Review cleanup
                </Button>
              )}
            </div>
          </li>
        );
      })}
    </ul>
  );
}
