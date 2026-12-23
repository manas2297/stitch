/** The version of a page that an open editor is based on. */
export interface PageVersion {
  content: string;
  updatedAt: string;
}

export interface PageSyncIO<Patch> {
  /** Saves and returns the stored page; rejects with status 409 if it changed since expectedUpdatedAt. */
  update: (patch: Patch, expectedUpdatedAt?: string) => Promise<PageVersion>;
  /** Stores text that cannot be saved to the page, then loads the page's current version. */
  keepCopy: (content: string) => Promise<void>;
  onStatus: (status: 'saving' | 'saved' | 'idle' | 'error', err?: Error) => void;
}

/** Keeps a page's open editor and its saves consistent with changes made elsewhere (e.g. by Claude over MCP). */
export function createPageSync<Patch extends { content?: string }>(page: PageVersion, io: PageSyncIO<Patch>) {
  let loaded: PageVersion = { content: page.content, updatedAt: page.updatedAt };
  // Saves run one at a time, so each knows the version the previous one produced.
  let queue: Promise<unknown> = Promise.resolve();

  const run = async (patch: Patch, base?: PageVersion) => {
    io.onStatus('saving');
    const before = base?.content;
    try {
      if (base) base.content = patch.content;
      const saved = await io.update(patch, base?.updatedAt);
      if (saved.content === loaded.content) loaded.updatedAt = saved.updatedAt;
      io.onStatus('saved');
      return true;
    } catch (err) {
      if (base) base.content = before;
      // A replaced editor cannot retry, so its text goes to a copy too.
      if (!base || (err.status !== 409 && base === loaded)) {
        io.onStatus('error', err);
        return false;
      }
    }
    try {
      await io.keepCopy(patch.content);
      io.onStatus('idle');
      return true;
    } catch (err) {
      io.onStatus('error', err);
      return false;
    }
  };

  return {
    /** The loaded version. An editor passes the one it was opened with to its saves, even after a newer one loads. */
    version: () => loaded,

    /** Takes a page from the server; true means its content changed elsewhere and the editor must reopen. */
    receive(next: PageVersion) {
      if (Date.parse(next.updatedAt) <= Date.parse(loaded.updatedAt)) return false;
      if (next.content === loaded.content) {
        loaded.updatedAt = next.updatedAt;
        return false;
      }
      loaded = { content: next.content, updatedAt: next.updatedAt };
      return true;
    },

    /** Content saves pass the editor's version as base. Resolves to whether the change is stored, in the page or a copy. */
    save(patch: Patch, base?: PageVersion): Promise<boolean> {
      const result = queue.then(() => run(patch, base));
      queue = result;
      return result;
    },
  };
}

/** Debounces saves of a document. One that fails is kept and retried by the next flush. */
export function createAutosave<T>(save: (doc: T) => Promise<boolean>, delay = 600) {
  let latest: { doc: T } | null = null;
  let pending: { doc: T } | null = null;
  let timer: ReturnType<typeof setTimeout>;

  const flush = async () => {
    clearTimeout(timer);
    if (!pending) return;
    const sent = pending;
    pending = null;
    if (!(await save(sent.doc)) && latest === sent) pending = sent;
  };
  return {
    change(doc: T) {
      latest = pending = { doc };
      clearTimeout(timer);
      timer = setTimeout(flush, delay);
    },
    flush,
  };
}
