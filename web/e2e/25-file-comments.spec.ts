// Comments follow the file operations: a renamed or moved file (or folder) takes its comments to
// the new path, which `local-review list` shows; a deleted file goes to the trash with its
// comments outdated, and both come back on restore; lines inserted above a comment in the editor
// move it down once saved.
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { api, cli, dropComments, env, open, openFile, snapshotView, TRASH } from './helpers';

const DIR = 'p4cmt';
const DOC = 'fun main() {\n    val tip = 15\n    println(tip)\n    return\n}\n';
const GONE = '# Gone soon\n\nThis file is deleted and restored.\n';
const LINES = 'alpha\nbeta\ngamma\ndelta\nepsilon\n';
const ids: string[] = [];

interface Comment { id: string; status: string; target: { path: string }; selector: { line?: number }; outdated: boolean; current_line: number | null }

async function comment(path: string, selector: Record<string, unknown>, body: string): Promise<string> {
  const c = await api<{ id: string }>('/api/comments', { target: { path }, selector, body });
  ids.push(c.id);
  return c.id;
}

async function get(id: string): Promise<Comment> {
  const { comments } = await api<{ comments: Comment[] }>('/api/comments');
  return comments.find((c) => c.id === id)!;
}

/** The thread row under line n of the snapshot viewer. */
const underLine = (page: Page, n: number) => page.locator(`[data-testid=viewer] tr.ln[data-line="${n}"] + tr.thread-row`);

test.describe.configure({ mode: 'serial' });

test.beforeAll(() => {
  for (const [p, text] of Object.entries({ 'Doc.kt': DOC, 'Gone.md': GONE, 'Lines.txt': LINES, 'other/keep.txt': 'keep\n' })) {
    mkdirSync(join(env.repo, DIR, p, '..'), { recursive: true });
    writeFileSync(join(env.repo, DIR, p), text);
  }
});

test.afterAll(async () => {
  await dropComments(ids);
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
});

test('a renamed or moved file takes its comments along, and `list` shows the new path', async ({ page }) => {
  const id = await comment(`${DIR}/Doc.kt`, { type: 'lines', line: 3 }, 'print it with a currency sign');
  await api('/api/submit', { summary: '' });
  expect(cli(['list'])).toContain(`${DIR}/Doc.kt:3`);

  await open(page);
  await snapshotView(page);
  await openFile(page, `${DIR}/Doc.kt`);
  await expect(underLine(page, 3)).toContainText('print it with a currency sign');

  // F2 on the file: rename and move it into another folder in one go.
  await page.locator(`aside [data-path="${DIR}/Doc.kt"]`).focus();
  await page.keyboard.press('F2');
  const input = page.getByTestId('fs-dialog').locator('input');
  await expect(input).toHaveValue(`${DIR}/Doc.kt`);
  await input.fill(`${DIR}/other/Moved.kt`);
  await input.press('Enter');
  await expect(page.locator(`aside [data-path="${DIR}/other/Moved.kt"]`)).toBeVisible();
  await expect(page.locator(`aside [data-path="${DIR}/Doc.kt"]`)).toHaveCount(0);
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', `${DIR}/other/Moved.kt`);
  await expect(underLine(page, 3)).toContainText('print it with a currency sign');
  expect(existsSync(join(env.repo, DIR, 'Doc.kt'))).toBe(false);
  expect(readFileSync(join(env.repo, DIR, 'other/Moved.kt'), 'utf8')).toBe(DOC);
  expect((await get(id)).target.path).toBe(`${DIR}/other/Moved.kt`);
  expect(cli(['list'])).toContain(`${DIR}/other/Moved.kt:3`);

  // Renaming the folder takes what is in it along.
  await page.locator(`aside [data-dir="${DIR}/other"]`).click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="rename"]').click();
  await expect(input).toHaveValue(`${DIR}/other`);
  await input.fill(`${DIR}/renamed`);
  await input.press('Enter');
  await expect(page.locator(`aside [data-path="${DIR}/renamed/Moved.kt"]`)).toBeVisible();
  const c = await get(id);
  expect(c.target.path).toBe(`${DIR}/renamed/Moved.kt`);
  expect(c.outdated).toBe(false);
  const listed = cli(['list']);
  expect(listed).toContain(`${DIR}/renamed/Moved.kt:3`);
  expect(listed).not.toContain(`${DIR}/other/Moved.kt`);
  await expect(underLine(page, 3)).toContainText('print it with a currency sign');
});

test('a deleted file goes to the trash with its comments outdated; restoring brings both back', async ({ page }) => {
  const onFile = await comment(`${DIR}/Gone.md`, { type: 'file' }, 'is this file needed?');
  const onLine = await comment(`${DIR}/Gone.md`, { type: 'lines', line: 3 }, 'reword this');

  await open(page);
  await snapshotView(page);
  await openFile(page, `${DIR}/Gone.md`);
  await page.locator(`aside [data-path="${DIR}/Gone.md"]`).click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="delete"]').click();
  const dialog = page.getByTestId('fs-dialog');
  await expect(dialog).toContainText(`${DIR}/Gone.md`);
  await dialog.locator('button[type=submit]').click();
  await expect(dialog).toBeHidden();
  await expect(page.locator(`aside [data-path="${DIR}/Gone.md"]`)).toHaveCount(0);
  expect(existsSync(join(env.repo, DIR, 'Gone.md'))).toBe(false);
  expect((await get(onFile)).outdated).toBe(true);
  expect((await get(onLine)).outdated).toBe(true);

  await page.locator('[data-act="trash"]').click();
  const trash = page.getByTestId('trash-dialog');
  const item = trash.locator(`[data-trash="${DIR}/Gone.md"]`);
  await expect(item).toBeVisible();
  await item.locator('[data-act="restore"]').click();
  await expect(item).toHaveCount(0);
  await expect(trash.getByTestId('trash-empty')).toBeVisible();
  await trash.getByRole('button', { name: '关闭' }).click();

  await expect(page.locator(`aside [data-path="${DIR}/Gone.md"]`)).toBeVisible();
  expect(readFileSync(join(env.repo, DIR, 'Gone.md'), 'utf8')).toBe(GONE);
  expect((await get(onFile)).outdated).toBe(false);
  const line = await get(onLine);
  expect(line.outdated).toBe(false);
  expect(line.current_line).toBe(3);
  await openFile(page, `${DIR}/Gone.md`);
  await expect(underLine(page, 3)).toContainText('reword this');
  await expect(page.getByTestId('file-threads')).toContainText('is this file needed?');
});

test('lines inserted above a comment in the editor move it down once saved', async ({ page }) => {
  const id = await comment(`${DIR}/Lines.txt`, { type: 'lines', line: 4 }, 'delta is the one');
  await open(page);
  await snapshotView(page);
  await openFile(page, `${DIR}/Lines.txt`);
  await expect(underLine(page, 4)).toContainText('delta is the one');

  await page.getByTestId('snap-file').locator('[data-act="edit"]').click();
  await page.getByTestId('editor-text').fill(`new one\nnew two\nnew three\n${LINES}`);
  await page.keyboard.press('Control+s');
  await expect(page.getByTestId('dirty')).toBeHidden();
  await page.locator('[data-act="stop-edit"]').click();
  await expect(underLine(page, 7)).toContainText('delta is the one');
  await expect(underLine(page, 4)).toHaveCount(0);
  const c = await get(id);
  expect(c.current_line).toBe(7);
  expect(c.selector.line).toBe(7); // re-anchored where it is now, not just found there
});
