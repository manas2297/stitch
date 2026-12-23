import type { ComponentProps } from 'react';

import { cn } from '@/lib/utils';

/** Heading of a usage view. It takes the focus when a link elsewhere opens the view. */
export default function ViewHeading({ className, ...props }: ComponentProps<'h2'>) {
  return (
    <h2
      tabIndex={-1}
      className={cn('focus-visible:ring-ring/50 w-fit rounded-sm leading-none font-semibold outline-none focus-visible:ring-[3px]', className)}
      {...props}
    />
  );
}
