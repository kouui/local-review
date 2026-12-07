// The JSON Schema of `local-review list --json` (docs/schema/comments-v2.schema.json) accepts each
// kind of comment and refuses version 1 shapes. e2e/18-snapshot-comments.spec.ts checks the real
// output against it.
import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import Ajv2020 from 'ajv/dist/2020.js';
import { describe, expect, it } from 'vitest';

const schema = JSON.parse(readFileSync(resolve(__dirname, '../../docs/schema/comments-v2.schema.json'), 'utf8'));
const validate = new Ajv2020({ allErrors: true, strict: true }).compile(schema);
const sha = 'a25f5accc43d15aacd19738341b66d2f85d747ed';

const base = {
  id: 'c578a4f', status: 'open', review_id: 'rb70b9c', created_at: '2026-12-06T06:39:37+00:00', author: 'reviewer',
  body: 'Name this constant', replies: [{ author: 'agent', body: 'Done', at: '2026-12-06T06:40:00+00:00' }],
  head: sha, branch: null, submitted_at: '2026-12-06T06:39:37+00:00',
};
const lines = { type: 'lines', line: 6, line_text: '    return 42', before: ['}', '', 'fun b() {'], after: ['}'] };
const ok = [
  { ...base, target: null, selector: null, current_line: null, current_start: null, outdated: false },
  { ...base, target: { path: 'Foo.kt', rev: 'worktree', side: 'new' }, selector: lines, current_line: 8, current_start: 8, outdated: false },
  { ...base, target: { path: 'Foo.kt', rev: 'worktree', side: null },
    selector: { ...lines, span: 2, range_text: ['fun b() {', '    return 42'] }, current_line: null, current_start: null, outdated: true },
  { ...base, target: { path: 'Gone.txt', rev: sha, side: 'old' }, selector: lines, current_line: 6, current_start: 6, outdated: false },
  { ...base, target: { path: 'logo.png', rev: 'worktree', side: null }, selector: { type: 'file' }, current_line: null, current_start: null, outdated: false },
  { ...base, target: { path: 'a.md', rev: sha, side: null }, selector: { type: 'text-quote', exact: 'a\nb', prefix: 'x', suffix: '', position: 3 },
    current_line: 2, current_start: 1, outdated: false },
  { ...base, target: { path: 'site/index.html', rev: 'worktree', side: null },
    selector: { type: 'html-element', css: 'body > main > p:nth-of-type(2)', tag: 'p', text: 'Enter the bill below.',
      fallback: { exact: 'Enter the bill below.', prefix: '<p>', suffix: '</p>', position: 120 } },
    current_line: 14, current_start: 14, outdated: false },
  { ...base, target: { path: 'site/index.html', rev: 'worktree', side: null },
    selector: { type: 'html-element', css: 'body > img', tag: 'img', text: 'logo.png' }, current_line: null, current_start: null, outdated: true },
];

describe('comments-v2 schema', () => {
  it('accepts every kind of comment', () => {
    const valid = validate(ok);
    expect(validate.errors ?? []).toEqual([]);
    expect(valid).toBe(true);
  });

  it('refuses version 1 comments and broken ones', () => {
    const bad: unknown[] = [
      { ...base, file: 'Foo.kt', side: 'new', anchor: lines, old_rev: null, current_line: 6, current_start: 6, outdated: false },
      { ...ok[1], target: { path: 'Foo.kt', rev: 'main', side: 'new' } }, // a rev is "worktree" or a full sha
      { ...ok[1], selector: null }, // a target needs a selector
      { ...ok[1], selector: { ...lines, span: 2 } }, // span without range_text
      { ...ok[4], selector: { type: 'file', line: 1 } },
      { ...ok[5], selector: { type: 'text-quote', exact: '' , prefix: '', suffix: '', position: 0 } },
      { ...ok[5], selector: { type: 'text-quote', exact: 'a', prefix: '', suffix: '', position: 0, line: 1 } },
      { ...ok[1], selector: { type: 'html-element', css: 'p' } }, // no tag and text
      { ...ok[6], selector: { ...ok[6].selector, css: '' } },
      { ...ok[6], selector: { ...ok[6].selector, fallback: { exact: 'x' } } },
      { ...ok[0], current_line: 3 },
      { ...ok[1], status: 'done' },
    ];
    for (const c of bad) expect(validate([c]), JSON.stringify(c)).toBe(false);
  });
});

// archive.json (docs/schema/archive-v2.schema.json): the threads and chat messages `clean` took
// out of state.json. e2e/30-clean-chat.spec.ts checks a real one against it.
const archiveSchema = JSON.parse(readFileSync(resolve(__dirname, '../../docs/schema/archive-v2.schema.json'), 'utf8'));
const archiveAjv = new Ajv2020({ allErrors: true, strict: true });
archiveAjv.addSchema(schema);
const validateArchive = archiveAjv.compile(archiveSchema);
const archived = '2026-12-07T10:00:00+00:00';
const strip = ({ current_line: _l, current_start: _s, outdated: _o, ...c }: Record<string, unknown>) => ({ ...c, archived_at: archived });

describe('archive-v2 schema', () => {
  const at = '2026-12-06T06:41:00+00:00';
  const chat = [
    { kind: 'chat', id: 'm1a2b3c', author: 'reviewer', body: 'Why 42?', at, branch: null,
      ref: { target: { path: 'Foo.kt', rev: 'worktree', side: 'new' }, selector: lines, branch: null }, archived_at: archived },
    { kind: 'chat', id: 'm4d5e6f', author: 'agent', body: 'The answer.', at, suggestions: ['Name it'], archived_at: archived },
    { kind: 'chat', id: 'm7a8b9c', author: 'reviewer', body: 'Thanks', at, branch: 'feature/a', ref: null, archived_at: archived },
  ];

  it('accepts archived threads, from an archive written before chat was archived, and chat messages', () => {
    const entries = [...ok.map(strip), ...chat];
    const valid = validateArchive(entries);
    expect(validateArchive.errors ?? []).toEqual([]);
    expect(valid).toBe(true);
    expect(validateArchive(ok.map(strip))).toBe(true); // threads only, as before
  });

  it('refuses what clean never writes', () => {
    const bad: unknown[] = [
      { ...ok[1] }, // no archived_at, and where it is now is not archived
      { ...strip(ok[1]), kind: 'comment' }, // a thread has no kind
      { ...chat[0], archived_at: undefined },
      { ...chat[0], kind: 'note' },
      { ...chat[1], current_line: 3 },
      { ...chat[0], ref: { ...chat[0].ref, current_line: 8 } }, // a ref is kept as state.json has it
      { ...chat[1], suggestions: 'Name it' },
    ];
    for (const e of bad) expect(validateArchive([JSON.parse(JSON.stringify(e))]), JSON.stringify(e)).toBe(false);
  });
});
