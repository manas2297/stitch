import { CloudOff, RefreshCw } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { EmptyState } from '@/components/ui/EmptyState';
import { cn } from '@/lib/utils';

interface LoadErrorProps {
  title: string;
  detail?: string;
  retrying: boolean;
  onRetry: () => void;
  /** One row for use beside data that did load, instead of filling the card. */
  inline?: boolean;
  className?: string;
}

/** Says that a request failed and offers to run it again. */
export default function LoadError({ title, detail, retrying, onRetry, inline = false, className }: LoadErrorProps) {
  const retry = (
    <Button size="xs" variant="outline" disabled={retrying} onClick={onRetry} className="shrink-0">
      <RefreshCw className={cn(retrying && 'animate-spin')} /> {retrying ? 'Retrying…' : 'Retry'}
    </Button>
  );

  if (!inline) {
    return (
      <div role="status" className={className}>
        <EmptyState icon={CloudOff} title={title} description={detail} action={retry} className="gap-2 py-4" />
      </div>
    );
  }
  return (
    <div role="status" className={cn('flex items-center justify-between gap-3 text-sm', className)}>
      <span className="text-muted-foreground flex min-w-0 items-center gap-2">
        <CloudOff className="size-4 shrink-0" />
        <span>
          <span className="text-foreground font-medium">{title}.</span> {detail}
        </span>
      </span>
      {retry}
    </div>
  );
}
