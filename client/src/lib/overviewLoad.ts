/** The independent requests behind the Overview page, and the store field each one fills. */
export const OVERVIEW_REQUESTS = {
  recents: { url: '/api/recents', field: 'overviewRecents' },
  contributions: { url: '/api/contributions', field: 'overviewContributions' },
  local: { url: '/api/contributions/local', field: 'overviewLocalContributions' },
  delivery: { url: '/api/overview/delivery', field: 'overviewDelivery' },
  goals: { url: '/api/overview/goals', field: 'overviewGoals' },
} as const;

export type OverviewRequest = keyof typeof OVERVIEW_REQUESTS;

export interface OverviewLoadState {
  /** Why the last attempt failed. Stays set during a retry, so a card never falls back to its placeholder. */
  overviewErrors: Partial<Record<OverviewRequest, string>>;
  overviewPending: Partial<Record<OverviewRequest, boolean>>;
}

type Json = Record<string, any>;
type Fetch = (url: string) => Promise<{ ok: boolean; json: () => Promise<any> }>;

/**
 * Some endpoints gather several GitHub lists and name the ones that failed in `failed`, sending null
 * for them. Keep what an earlier load had for those; without one they stay null, meaning "not loaded".
 */
export function keepFailedParts(previous: Json | null, data: Json): Json {
  const failed: string[] = data.failed ?? [];
  if (!previous || failed.length === 0) return data;
  const merged = { ...data };
  for (const key of failed) {
    // CI runs of a different focus repo are not an older version of this one's.
    if (key === 'focus' && previous.focus?.repo !== data.focus?.repo) continue;
    merged[key] = previous[key] ?? data[key];
  }
  return merged;
}

/** Returns a function that runs one Overview request and records its data, or why it failed, in the store. */
export function createOverviewLoader(
  fetchFn: Fetch,
  get: () => Json,
  set: (update: (state: Json) => Json) => void,
) {
  const latest: Partial<Record<OverviewRequest, number>> = {};

  return async (key: OverviewRequest): Promise<void> => {
    const { url, field } = OVERVIEW_REQUESTS[key];
    const attempt = (latest[key] ?? 0) + 1;
    latest[key] = attempt;
    set((s) => ({ overviewPending: { ...s.overviewPending, [key]: true } }));

    let data: Json | null = null;
    let error: string | undefined;
    try {
      const res = await fetchFn(url);
      const body = await res.json().catch(() => null);
      if (res.ok && body) data = body;
      else error = body?.error || 'The request failed.';
    } catch {
      error = 'Stitch did not respond.';
    }
    if (data?.failed?.length) error = 'Some GitHub requests failed.';

    if (data) {
      const merged = keepFailedParts(get()[field], data);
      set(() => ({ [field]: merged }));
    }
    // A slow older attempt must not report on, or end, a newer one.
    if (latest[key] !== attempt) return;
    set((s) => ({
      overviewErrors: { ...s.overviewErrors, [key]: error },
      overviewPending: { ...s.overviewPending, [key]: false },
    }));
  };
}
