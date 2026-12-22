import { useMemo, useState } from 'react';
import { Search } from 'lucide-react';

import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { projectName, type UsagePrompt } from '@/lib/claudeUsage';
import { formatDate, timeAgo } from './format';

const PAGE = 20;

/** Searchable prompt history, newest first. */
export default function PromptList({ prompts, total }: { prompts: UsagePrompt[]; total: number }) {
  const [query, setQuery] = useState('');
  const [limit, setLimit] = useState(PAGE);

  const rows = useMemo(() => {
    const q = query.trim().toLowerCase();
    return q ? prompts.filter((p) => p.text.toLowerCase().includes(q) || p.project.toLowerCase().includes(q)) : prompts;
  }, [prompts, query]);
  const visible = rows.slice(0, limit);

  return (
    <div className="flex flex-col gap-3">
      <div className="relative">
        <Search className="text-muted-foreground absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
        <Input
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setLimit(PAGE);
          }}
          placeholder="Search prompts or projects…"
          aria-label="Search prompts or projects"
          className="h-8 pl-8 text-sm sm:max-w-72"
        />
      </div>

      {visible.length === 0 ? (
        <p className="text-muted-foreground py-6 text-center text-sm">
          {prompts.length ? 'No prompts match.' : 'No prompts in this range.'}
        </p>
      ) : (
        <ul className="divide-y rounded-lg border">
          {visible.map((p, i) => (
            <li key={`${p.sessionId}:${p.time}:${i}`} className="px-3 py-2.5">
              <p className="line-clamp-3 text-sm break-words whitespace-pre-wrap">{p.text}</p>
              <div className="text-muted-foreground mt-1 flex flex-wrap gap-x-2 text-xs">
                <span title={p.project}>{projectName(p.project)}</span>
                <span title={formatDate(p.time)}>{timeAgo(p.time)}</span>
                {p.truncated && <span>Shortened to 500 characters</span>}
              </div>
            </li>
          ))}
        </ul>
      )}

      <div className="text-muted-foreground flex items-center justify-between text-xs">
        <span>
          Showing {visible.length} of {rows.length}
          {total > prompts.length && ` (latest ${prompts.length} of ${total} prompts loaded)`}
        </span>
        {rows.length > limit && (
          <Button size="sm" variant="ghost" onClick={() => setLimit((l) => l + PAGE)}>
            Show more
          </Button>
        )}
      </div>
    </div>
  );
}
