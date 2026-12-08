// Where files can't be changed: a history snapshot and the Diff view offer no file operations
// and no editor (a history snapshot's menu only downloads); a file over 2 MB opens read-only with a notice; and the API refuses paths that
// leave the worktree or reach into .git, changing nothing on disk.
import { createHash } from 'node:crypto';
import { mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, symlinkSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { BUILD, env, open, openFile, snapshotView, TRASH } from './helpers';

const DIR = 'p4ro';
const BIG = `${DIR}/big.log.txt`;
let outside = '';

test.beforeAll(() => {
  mkdirSync(join(env.repo, DIR), { recursive: true });
  writeFileSync(join(env.repo, BIG), 'a line of a big log\n'.repeat(120_000)); // 2.4 MB
  writeFileSync(join(env.repo, DIR, 'small.txt'), 'small\n');
  outside = mkdtempSync(join(tmpdir(), 'local-review-outside-'));
  writeFileSync(join(outside, 'secret.txt'), 'SECRET\n');
  symlinkSync(outside, join(env.repo, DIR, 'out'));
  symlinkSync(join(outside, 'secret.txt'), join(env.repo, DIR, 'key'));
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
  rmSync(outside, { recursive: true, force: true });
});

/**
 * No way to change files is offered: no keys, no dragging, no trash, no editor, and a menu with
 * only these items (none: no menu).
 */
async function noFileOperations(page: Page, row: string, menu: string[] = []) {
  const r = page.locator(`aside ${row}`).first();
  await r.click({ button: 'right' });
  if (menu.length) {
    await expect(page.getByTestId('fs-menu').getByRole('menuitem')).toHaveCount(menu.length);
    expect(await page.getByTestId('fs-menu').getByRole('menuitem').evaluateAll((els) => els.map((e) => e.getAttribute('data-act')))).toEqual(menu);
    await page.keyboard.press('Escape');
  }
  await expect(page.getByTestId('fs-menu')).toHaveCount(0);
  await r.focus();
  for (const key of ['F2', 'Delete', 'Control+c', 'Control+v']) await page.keyboard.press(key);
  await expect(page.getByTestId('fs-dialog')).toBeHidden();
  await expect(page.locator('[data-act="trash"]')).toHaveCount(0);
  await expect(page.locator('[data-act="edit"]')).toHaveCount(0);
  await expect(page.getByTestId('editor')).toHaveCount(0);
  await expect(page.locator('aside [draggable="true"]')).toHaveCount(0);
}

test('a history snapshot and the Diff view offer no file operations or editor', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  // The working tree offers them, and the editor holds a file...
  await openFile(page, `${DIR}/small.txt`);
  await page.locator('[data-act="edit"]').click();
  await page.getByTestId('editor-text').fill('small, edited\n');
  await expect(page.locator('[data-act="trash"]')).toBeVisible();

  // ...but not at a revision, where the same file isn't editable either.
  const rev = page.getByTestId('snap-rev');
  await rev.fill(env.main.slice(0, 12));
  await rev.press('Enter');
  await expect(page.getByTestId('snap-meta')).toContainText('只读');
  await openFile(page, BUILD);
  await noFileOperations(page, `[data-path="${BUILD}"]`, ['download']);
  await expect(page.locator('main')).not.toContainText('small, edited');

  // The Diff view's file list has none of it either.
  await page.getByRole('button', { name: 'Diff', exact: true }).click();
  await expect(page.locator('main [data-path]').first()).toBeVisible();
  await noFileOperations(page, '[data-path]');

  // Back in the working tree, the edits are where they were, unsaved.
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.getByTestId('snap-working').click();
  await openFile(page, `${DIR}/small.txt`);
  await expect(page.getByTestId('editor-text')).toHaveValue('small, edited\n');
  await expect(page.getByTestId('dirty')).toBeVisible();
  page.once('dialog', (d) => void d.accept());
  await page.locator('[data-act="stop-edit"]').click();
  expect(readFileSync(join(env.repo, DIR, 'small.txt'), 'utf8')).toBe('small\n');
});

test('a file over 2 MB opens read-only, with a notice', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await openFile(page, BIG);
  await expect(page.getByTestId('snap-notice')).toContainText('文件太大');
  await expect(page.getByTestId('snap-readonly')).toHaveText('文件超过 2 MB，只读');
  await expect(page.locator('[data-act="edit"]')).toBeDisabled();
  await expect(page.getByTestId('editor')).toHaveCount(0);
  // Nor does the server save it.
  const r = await fetch(`${env.url}/w/tipcalc/api/file`, {
    method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1', 'If-Match': '*' },
    body: JSON.stringify({ path: BIG, text: 'small now' }),
  });
  expect(r.status).toBe(403);
  expect(statSync(join(env.repo, BIG)).size).toBeGreaterThan(2 * 1024 * 1024);
});

/** Every file under a directory (links not followed), with a hash of its content. */
function fingerprint(dir: string): string {
  const out: string[] = [];
  const walk = (d: string) => {
    for (const e of readdirSync(d, { withFileTypes: true })) {
      const p = join(d, e.name);
      if (e.isDirectory()) walk(p);
      else out.push(`${p} ${e.isFile() ? createHash('sha1').update(readFileSync(p)).digest('hex') : 'link'}`);
    }
  };
  walk(dir);
  return out.sort().join('\n');
}

test('the API refuses paths outside the worktree or in .git, and nothing on disk changes', async () => {
  const call = async (method: string, path: string, body: unknown) => {
    const r = await fetch(`${env.url}/w/tipcalc${path}`, {
      method, headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1', 'If-Match': '*' }, body: JSON.stringify(body),
    });
    return r.status;
  };
  const before = fingerprint(join(env.repo, '..'));
  const bad = ['../x', '../tipcalc-wt/README.md', '/etc/passwd', join(outside, 'x'), `${DIR}/out/x`, `${DIR}/out/secret.txt`,
    '.git/config', '.git/hooks/pre-commit', 'a\u0000b'];
  for (const p of bad) {
    for (const [what, status] of [
      ['create', await call('POST', '/api/fs/create', { path: p, text: 'pwned' })],
      ['mkdir', await call('POST', '/api/fs/mkdir', { path: p })],
      ['rename to', await call('POST', '/api/fs/rename', { from: `${DIR}/small.txt`, to: p })],
      ['copy to', await call('POST', '/api/fs/copy', { from: `${DIR}/small.txt`, to: p })],
      ['save', await call('PUT', '/api/file', { path: p, text: 'pwned' })],
    ] as const) expect([400, 403], `${what} ${JSON.stringify(p)}`).toContain(status);
    if (!p.endsWith('/x')) {
      expect([400, 403], `delete ${JSON.stringify(p)}`).toContain(await call('POST', '/api/fs/delete', { path: p }));
      expect([400, 403], `rename ${JSON.stringify(p)}`).toContain(await call('POST', '/api/fs/rename', { from: p, to: 'moved' }));
    }
  }
  // A link that leads out is neither written through nor copied (the link itself may be renamed
  // or deleted: that doesn't follow it).
  expect([400, 403]).toContain(await call('PUT', '/api/file', { path: `${DIR}/key`, text: 'pwned' }));
  expect([400, 403]).toContain(await call('POST', '/api/fs/copy', { from: `${DIR}/key`, to: `${DIR}/key2` }));
  expect(fingerprint(join(env.repo, '..'))).toBe(before);
  expect(readFileSync(join(outside, 'secret.txt'), 'utf8')).toBe('SECRET\n');
});
