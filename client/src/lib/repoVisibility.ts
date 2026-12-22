export type VisibilityFilter = 'all' | 'public' | 'private';

/**
 * Merges the visibility of a row's tracked entries (local clone + GitHub entry):
 * private if any entry says so, public if some entry says public, undefined if none know.
 */
export function mergeVisibility(entries: { isPrivate?: boolean | null }[]): boolean | undefined {
  let known = false;
  for (const e of entries) {
    if (e.isPrivate === true) return true;
    if (e.isPrivate === false) known = true;
  }
  return known ? false : undefined;
}

/** Unknown-visibility rows (local-only, offline) only appear under "all". */
export function matchesVisibility(isPrivate: boolean | undefined, filter: VisibilityFilter): boolean {
  if (filter === 'all') return true;
  if (isPrivate === undefined) return false;
  return filter === 'private' ? isPrivate : !isPrivate;
}

export function visibilityCounts(rows: { isPrivate?: boolean }[]) {
  let pub = 0;
  let priv = 0;
  for (const r of rows) {
    if (r.isPrivate === true) priv++;
    else if (r.isPrivate === false) pub++;
  }
  return { public: pub, private: priv };
}
