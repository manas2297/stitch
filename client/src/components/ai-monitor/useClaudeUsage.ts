import { useEffect, useRef, useState } from 'react';

import type { UsageReport } from '@/lib/claudeUsage';
import { apiFetch } from '../../store/useAppStore';

/** The range travels with its report, so a chart never mixes a new range with old data. */
export type LoadedUsage = { report: UsageReport; range: number };

/**
 * Loads Claude usage the first time it is shown, then only when the range or refreshKey changes.
 * A change made while it is hidden is picked up when it is shown again.
 */
export default function useClaudeUsage(shown: boolean, range: number, refreshKey: number) {
  const [data, setData] = useState<LoadedUsage | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const latest = useRef<{ range: number; refreshKey: number } | null>(null);

  useEffect(() => {
    if (!shown || (latest.current?.range === range && latest.current.refreshKey === refreshKey)) return;
    const request = { range, refreshKey };
    latest.current = request;
    setLoading(true);
    setError(null);
    (async () => {
      try {
        const res = await apiFetch(`/api/usage/claude?days=${range}`);
        const json = await res.json();
        if (!res.ok) throw new Error(json.error || 'Failed to read Claude usage');
        if (latest.current === request) setData({ report: json, range });
      } catch (e) {
        if (latest.current !== request) return;
        setError(e.message);
        setData(null);
      } finally {
        if (latest.current === request) setLoading(false);
      }
    })();
  }, [shown, range, refreshKey]);

  return { data, loading, error };
}
