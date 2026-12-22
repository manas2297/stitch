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

type RepoKey = { path?: string; owner?: string; name?: string; isPrivate?: boolean };

const sameRepo = (a: RepoKey, b: RepoKey) =>
  (!!a.path && a.path === b.path) || (!!a.owner && a.owner === b.owner && a.name === b.name);

/**
 * Overlays only isPrivate from a fresh server list onto the current rows (matched by path or owner/name),
 * so a silent refetch never clobbers local edits such as an optimistic major/star toggle.
 * Returns the same array when nothing changed.
 */
export function mergeFreshVisibility<T extends RepoKey>(current: T[], fresh: RepoKey[]): T[] {
  let changed = false;
  const next = current.map((r) => {
    if (r.isPrivate !== undefined) return r;
    const f = fresh.find((x) => sameRepo(r, x));
    if (!f || f.isPrivate === undefined) return r;
    changed = true;
    return { ...r, isPrivate: f.isPrivate };
  });
  return changed ? next : current;
}
