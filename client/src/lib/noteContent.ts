import { getSchema, type JSONContent } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { TaskList } from '@tiptap/extension-task-list';
import { TaskItem } from '@tiptap/extension-task-item';
import { Highlight } from '@tiptap/extension-highlight';
import { TableKit } from '@tiptap/extension-table';
import { CodeBlockLowlight } from '@tiptap/extension-code-block-lowlight';
import { common, createLowlight } from 'lowlight';

/** Extensions that define the note document format; backend/internal/mcp/pagedoc.go checks the same types. */
export const contentExtensions = [
  StarterKit.configure({
    codeBlock: false,
    link: { openOnClick: false, autolink: true, defaultProtocol: 'https' },
    heading: { levels: [1, 2, 3] },
  }),
  CodeBlockLowlight.configure({ lowlight: createLowlight(common), defaultLanguage: null }),
  TaskList,
  TaskItem.configure({ nested: true }),
  Highlight,
  TableKit.configure({ table: { resizable: true } }),
];

/** Stored content is editor JSON; older pages hold HTML (templates) or plain text (scratchpad). */
export function parseStoredContent(content: string): JSONContent | string {
  const trimmed = content.trim();
  if (!trimmed) return '';
  if (trimmed.startsWith('{')) {
    try {
      const doc = JSON.parse(trimmed);
      if (doc?.type === 'doc') return doc;
    } catch {
      /* fall through to plain text */
    }
  }
  if (trimmed.startsWith('<')) return trimmed;
  return {
    type: 'doc',
    content: content.split('\n').map((line) => (line ? { type: 'paragraph', content: [{ type: 'text', text: line }] } : { type: 'paragraph' })),
  };
}

/** False when the editor would open stored content as an empty page, which the next edit would save. */
export function canOpen(content: string) {
  const parsed = parseStoredContent(content);
  if (typeof parsed === 'string') return true;
  try {
    getSchema(contentExtensions).nodeFromJSON(parsed);
    return true;
  } catch {
    return false;
  }
}

/** Plain text of a stored page, for search and previews. */
export function plainText(content: string) {
  const parsed = parseStoredContent(content);
  if (typeof parsed === 'string') return parsed.replace(/<[^>]+>/g, ' ');
  const out: string[] = [];
  const walk = (n: JSONContent) => {
    if (n?.text) out.push(n.text);
    if (Array.isArray(n?.content)) n.content.forEach(walk);
  };
  walk(parsed);
  return out.join(' ');
}
