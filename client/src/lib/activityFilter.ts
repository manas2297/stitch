export interface ActivityItem {
  title?: string | null;
  number?: number | null;
  createdAt?: string | null;
  repository?: { name?: string | null } | null;
  author?: { login?: string | null } | null;
}

export type SortKey = 'title' | 'repo' | 'created';
export type SortDir = 'asc' | 'desc';
export interface SortState {
  key: SortKey;
  dir: SortDir;
}

/**
 * Whitespace-separated terms, all of which must match (AND):
 *   @name  author login contains name
 *   #123   issue/PR number equals 123 (numeric, so #012 matches 12)
 *   word   title contains word (case-insensitive)
 */
export function matchesSearch(item: ActivityItem, query: string): boolean {
  const terms = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
  if (terms.length === 0) return true;
  const title = (item.title ?? '').toLowerCase();
  const author = (item.author?.login ?? '').toLowerCase();
  return terms.every((t) => {
    if (t.startsWith('@')) {
      const name = t.slice(1);
      return name === '' || author.includes(name);
    }
    if (t.startsWith('#')) {
      const n = t.slice(1);
      if (n === '') return true;
      return /^\d+$/.test(n) && item.number != null && Number(n) === item.number;
    }
    return title.includes(t);
  });
}

export function filterItems<T extends ActivityItem>(items: T[], query: string): T[] {
  return query.trim() ? items.filter((i) => matchesSearch(i, query)) : items;
}

function time(v?: string | null): number | null {
  if (!v) return null;
  const t = Date.parse(v);
  return Number.isNaN(t) ? null : t;
}

function compare(a: ActivityItem, b: ActivityItem, key: SortKey): number {
  if (key === 'created') {
    const ta = time(a.createdAt);
    const tb = time(b.createdAt);
    if (ta === tb) return 0;
    if (ta === null) return 1; // missing dates always sort last
    if (tb === null) return -1;
    return ta - tb;
  }
  const sa = ((key === 'title' ? a.title : a.repository?.name) ?? '').toLowerCase();
  const sb = ((key === 'title' ? b.title : b.repository?.name) ?? '').toLowerCase();
  return sa.localeCompare(sb);
}

/** Returns a new array; null sort keeps the original order. Stable. */
export function sortItems<T extends ActivityItem>(items: T[], sort: SortState | null): T[] {
  if (!sort) return items;
  const sign = sort.dir === 'asc' ? 1 : -1;
  return items
    .map((item, idx) => ({ item, idx }))
    .sort((x, y) => {
      // Missing created dates stay last regardless of direction.
      if (sort.key === 'created') {
        const mx = time(x.item.createdAt) === null;
        const my = time(y.item.createdAt) === null;
        if (mx !== my) return mx ? 1 : -1;
      }
      return sign * compare(x.item, y.item, sort.key) || x.idx - y.idx;
    })
    .map((x) => x.item);
}

/** Header click cycle: none -> asc -> desc -> none. */
export function nextSort(current: SortState | null, key: SortKey): SortState | null {
  if (!current || current.key !== key) return { key, dir: 'asc' };
  return current.dir === 'asc' ? { key, dir: 'desc' } : null;
}
