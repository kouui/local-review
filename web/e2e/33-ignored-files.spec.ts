// "Ignored files" in the Snapshot tree: off, the tree is as it always was; on (remembered per
// repo), the files git ignores are listed muted and the folders it ignores as a whole closed, read
// only when opened (a big one says it lists only so many entries). An ignored file is opened,
// commented on, edited and saved, and an ignored page renders in the preview with its ignored
// stylesheet. Secret-looking files (.env, keys, a link to one) are never listed, nor read by URL
// or through the preview, either way; ignored files are not in the Diff.
import { appendFileSync, mkdirSync, readFileSync, rmSync, symlinkSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import type { Comment, Meta } from '../src/lib/types';
import { api, env, open, setMode, snapshotView, treePaths, TRASH } from './helpers';

const EXCLUDE = join(env.repo, '.git/info/exclude');
let excludeBefore = '';
const BIG = 2005;
const files: Record<string, string> = {
  'debug33.log': 'first line\nsecond line\n',
  'nm33/readme.md': '# vendored\n',
  'nm33/pkg-a/index.js': 'module.exports = 1;\n',
  'out33/page.html': '<!doctype html>\n<html><head><link rel="stylesheet" href="style.css"></head><body><p id="built">built page</p></body></html>\n',
  'out33/style.css': '#built { color: rgb(1, 2, 3); }\n',
  '.env': 'SECRET=e2e\n',
  '.env.example': 'SECRET=\n',
  'keys33/server.key': 'KEY\n',
  'keys33/readme.txt': 'keys go here\n',
};
const made = [...Object.keys(files).map((p) => p.split('/')[0]), 'alias33.txt'];
const disk = (p: string) => readFileSync(join(env.repo, p), 'utf8');
/** The tree's paths with the toggle off, as they were before it was turned on. */
let before: string[] = [];

test.beforeAll(() => {
  excludeBefore = readFileSync(EXCLUDE, 'utf8');
  appendFileSync(EXCLUDE, '\n# 33-ignored-files\n*.log\nnm33/\nout33/\n.env\n');
  for (const [p, text] of Object.entries(files)) {
    mkdirSync(dirname(join(env.repo, p)), { recursive: true });
    writeFileSync(join(env.repo, p), text);
  }
  mkdirSync(join(env.repo, 'nm33/big'), { recursive: true });
  for (let i = 0; i < BIG; i++) writeFileSync(join(env.repo, `nm33/big/m${String(i).padStart(4, '0')}.js`), '');
  symlinkSync('.env', join(env.repo, 'alias33.txt'));
});

test.afterAll(async () => {
  writeFileSync(EXCLUDE, excludeBefore);
  for (const p of new Set(made)) rmSync(join(env.repo, p), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
  const { comments } = await api<{ comments: Comment[] }>('/api/comments');
  for (const c of comments.filter((x) => x.target?.path === 'debug33.log')) await api(`/api/comments/${c.id}/delete`, {});
});

const row = (page: Page, p: string) => page.locator(`aside [data-path="${p}"]`);
const dirRow = (page: Page, p: string) => page.locator(`aside [data-dir="${p}"]`);
const toggle = (page: Page) => page.getByTestId('show-ignored');
const SECRETS = ['.env', 'keys33/server.key', 'alias33.txt'];

async function noSecrets(page: Page) {
  const paths = await treePaths(page);
  for (const s of SECRETS) expect(paths).not.toContain(s);
}

test('ignored files are listed, read, commented on and saved only with the toggle on', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await expect(toggle(page)).not.toBeChecked();
  await expect(row(page, '.env.example')).toBeVisible();
  before = await treePaths(page);
  expect(before).not.toContain('debug33.log');
  expect(before.some((p) => p.startsWith('nm33/') || p.startsWith('out33/'))).toBe(false);
  await expect(dirRow(page, 'nm33')).toHaveCount(0);
  await noSecrets(page);

  // On: ignored files muted, ignored folders closed and not read; it is remembered.
  await toggle(page).check();
  await expect(row(page, 'debug33.log')).toHaveAttribute('data-ignored', '');
  await expect(row(page, '.env.example')).not.toHaveAttribute('data-ignored');
  await expect(dirRow(page, 'nm33')).toHaveAttribute('aria-expanded', 'false');
  await expect(dirRow(page, 'nm33')).toHaveClass(/muted/);
  await expect(page.locator('aside [data-path^="nm33/"]')).toHaveCount(0);
  const tree = await api<{ ignored: string[]; ignored_dirs: string[] }>('/api/tree?ignored=1');
  expect(tree.ignored_dirs).toEqual(expect.arrayContaining(['nm33', 'out33']));
  expect(JSON.stringify(tree)).not.toContain('nm33/');
  await noSecrets(page);
  await page.reload();
  await expect(toggle(page)).toBeChecked();
  await expect(dirRow(page, 'nm33')).toHaveAttribute('aria-expanded', 'false');

  // Opened, a folder is read; a big one lists only so many entries and says so.
  await dirRow(page, 'nm33').click();
  await expect(row(page, 'nm33/readme.md')).toHaveAttribute('data-ignored', '');
  await expect(dirRow(page, 'nm33/pkg-a')).toHaveAttribute('aria-expanded', 'false');
  await dirRow(page, 'nm33/big').click();
  await expect(page.getByTestId('dir-truncated')).toContainText('2,000');
  await expect(page.locator('aside [data-path^="nm33/big/"]')).toHaveCount(2000);
  await dirRow(page, 'nm33/big').click();
  await dirRow(page, 'nm33/pkg-a').click();
  await row(page, 'nm33/pkg-a/index.js').click();
  await expect(page.getByTestId('viewer')).toContainText('module.exports = 1;');
  await expect(page.getByTestId('ignored-tag')).toBeVisible();
  // Closed, a folder hides the folders open in it too, and they are closed when it is opened again.
  await dirRow(page, 'nm33').click();
  await expect(dirRow(page, 'nm33')).toHaveAttribute('aria-expanded', 'false');
  await expect(page.locator('aside [data-path^="nm33/"]')).toHaveCount(0);
  await expect(page.locator('aside [data-dir^="nm33/"]')).toHaveCount(0);
  await dirRow(page, 'nm33').click();
  await expect(row(page, 'nm33/readme.md')).toBeVisible();
  await expect(dirRow(page, 'nm33/pkg-a')).toHaveAttribute('aria-expanded', 'false');
  await expect(row(page, 'nm33/pkg-a/index.js')).toHaveCount(0);

  // An ignored file takes a comment, and is edited and saved.
  await row(page, 'debug33.log').click();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', 'debug33.log');
  const line = page.locator('[data-testid=viewer] tr.ln[data-line="2"]');
  await line.hover();
  await line.locator('.addc').click();
  const form = page.getByTestId('snap-file').getByTestId('comment-form');
  await form.locator('textarea').fill('Why is this logged?');
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(page.locator('[data-testid=viewer] tr.ln[data-line="2"] + tr.thread-row')).toContainText('Why is this logged?');
  await page.getByTestId('snap-file').locator('[data-act="edit"]').click();
  await page.getByTestId('editor-text').fill('first line\nsecond line\nthird line\n');
  await page.keyboard.press('Control+s');
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk('debug33.log')).toBe('first line\nsecond line\nthird line\n');
  await page.locator('[data-act="stop-edit"]').click();
  await expect(page.locator('[data-testid=viewer] tr.ln[data-line="2"] + tr.thread-row')).toContainText('Why is this logged?');

  // A file made in an ignored folder from its menu shows there.
  await row(page, 'nm33/readme.md').click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="new-file"]').click();
  const input = page.getByTestId('fs-dialog').locator('input');
  await input.press('End');
  await input.pressSequentially('made.js');
  await input.press('Enter');
  await expect(row(page, 'nm33/made.js')).toHaveAttribute('data-ignored', '');
  expect(disk('nm33/made.js')).toBe('');

  // An ignored page renders with its ignored stylesheet.
  await dirRow(page, 'out33').click();
  await row(page, 'out33/page.html').click();
  const frame = page.frameLocator('[data-testid=preview-frame]');
  await expect(frame.locator('#built')).toHaveText('built page');
  await expect(frame.locator('#built')).toHaveCSS('color', 'rgb(1, 2, 3)');
});

test('secret-looking files are never listed or served, and ignored files are not in the Diff', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await toggle(page).check();
  await row(page, 'debug33.log').click();
  await expect(page.getByTestId('ignored-tag')).toBeVisible();
  await noSecrets(page);
  await expect(row(page, 'keys33/readme.txt')).toBeVisible();
  // Not by asking for them either: the API and the preview refuse them, toggle on or off.
  for (const q of ['', '&ignored=1']) {
    for (const p of SECRETS) {
      const r = await fetch(`${env.url}/w/tipcalc/api/file?path=${encodeURIComponent(p)}${q}`);
      expect(r.status, `${p}${q}`).toBe(403);
      expect(await r.text()).not.toContain('SECRET=e2e');
    }
  }
  const meta = await api<Meta>('/api/meta');
  for (const rev of ['worktree', meta.preview_ignored!]) {
    for (const p of SECRETS) {
      const r = await fetch(`${meta.preview}/tipcalc/${rev}/js/${p}`);
      expect(r.status, `${rev} ${p}`).toBe(404);
    }
  }
  // Ignored files are served by the preview only under the UI's revision.
  expect((await fetch(`${meta.preview}/tipcalc/worktree/js/out33/style.css`)).status).toBe(404);
  expect((await fetch(`${meta.preview}/tipcalc/${meta.preview_ignored}/js/out33/style.css`)).status).toBe(200);

  // The Diff has no ignored file.
  await page.getByRole('button', { name: 'Diff', exact: true }).click();
  await setMode(page, 'working');
  await expect(page.locator('section.file[data-path=".env.example"]')).toBeVisible();
  for (const p of ['debug33.log', 'nm33/readme.md', 'nm33/made.js', '.env']) {
    await expect(page.locator(`section.file[data-path="${p}"]`)).toHaveCount(0);
  }
  // A link is a change git sees (to where it leads), never what it leads to.
  await expect(page.locator('section.file[data-path="alias33.txt"]')).not.toContainText('SECRET=e2e');
  // A new key that git doesn't ignore is a change to review: listed, without its lines.
  const key = page.locator('section.file[data-path="keys33/server.key"]');
  await expect(key.getByTestId('secret-note')).toBeVisible();
  await expect(key).not.toContainText('KEY');
  await expect(key.locator('[data-act="file-comment"]')).toHaveCount(0);

  // Off again: the tree is what it was before.
  await snapshotView(page);
  await toggle(page).uncheck();
  await expect(row(page, 'debug33.log')).toHaveCount(0);
  await expect(dirRow(page, 'nm33')).toHaveCount(0);
  await noSecrets(page);
  await expect.poll(() => treePaths(page)).toEqual(before);
  // The file being shown was an ignored one: nothing is selected now.
  await expect(page.getByTestId('snap-file')).toHaveCount(0);
  const r = await fetch(`${env.url}/w/tipcalc/api/file?path=debug33.log`);
  expect(r.status).toBe(403);
});
