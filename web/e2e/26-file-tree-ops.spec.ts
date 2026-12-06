// The file tree's operations in the working tree: copying a folder and pasting it with the
// keyboard (a taken name gets " (copy)"), dragging a file onto a folder to move it, a rename onto
// a taken name refused, an empty new folder shown, and Del deleting after a confirmation.
import { existsSync, mkdirSync, readFileSync, readdirSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test } from '@playwright/test';
import { env, open, snapshotView, TRASH } from './helpers';

const DIR = 'p4tree';
const files: Record<string, string> = { 'src/a.txt': 'aaa\n', 'src/sub/b.txt': 'bbb\n', 'dest/keep.txt': 'keep\n', 'loose.txt': 'loose\n' };
const disk = (p: string) => readFileSync(join(env.repo, DIR, p), 'utf8');
const row = (page: import('@playwright/test').Page, p: string) => page.locator(`aside [data-path="${DIR}/${p}"]`);
const dirRow = (page: import('@playwright/test').Page, p: string) => page.locator(`aside [data-dir="${DIR}/${p}"]`);

test.beforeAll(() => {
  for (const [p, text] of Object.entries(files)) {
    mkdirSync(join(env.repo, DIR, p, '..'), { recursive: true });
    writeFileSync(join(env.repo, DIR, p), text);
  }
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
});

test('a folder is copied and pasted with the keyboard; a taken name gets " (copy)"', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await dirRow(page, 'src').focus();
  await page.keyboard.press('Control+c');
  await dirRow(page, 'dest').focus();
  await page.keyboard.press('Control+v');
  await expect(row(page, 'dest/src/a.txt')).toBeVisible();
  await expect(row(page, 'dest/src/sub/b.txt')).toBeVisible();
  expect(disk('dest/src/a.txt')).toBe('aaa\n');
  expect(disk('dest/src/sub/b.txt')).toBe('bbb\n');
  expect(disk('src/a.txt')).toBe('aaa\n'); // a copy, not a move
  // The page's own change isn't flagged as one made on disk by someone else.
  expect(await page.getByTestId('tree-changed').count()).toBe(0);

  // Pasted where its name is taken (next to itself, from a file's row: into the file's folder).
  await row(page, 'loose.txt').focus();
  await page.keyboard.press('Control+v');
  await expect(row(page, 'src (copy)/sub/b.txt')).toBeVisible();
  expect(disk('src (copy)/a.txt')).toBe('aaa\n');
  // A file pasted from the menu next to itself keeps its extension last.
  await row(page, 'loose.txt').click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="copy"]').click();
  await row(page, 'loose.txt').click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="paste"]').click();
  await expect(row(page, 'loose (copy).txt')).toBeVisible();
  expect(disk('loose (copy).txt')).toBe('loose\n');
});

test('a file dragged onto a folder moves there; a rename onto a taken name is refused', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await row(page, 'loose.txt').dragTo(dirRow(page, 'dest'));
  await expect(row(page, 'dest/loose.txt')).toBeVisible();
  await expect(row(page, 'loose.txt')).toHaveCount(0);
  expect(disk('dest/loose.txt')).toBe('loose\n');
  expect(existsSync(join(env.repo, DIR, 'loose.txt'))).toBe(false);

  await row(page, 'dest/loose.txt').focus();
  await page.keyboard.press('F2');
  const dialog = page.getByTestId('fs-dialog');
  await dialog.locator('input').fill(`${DIR}/dest/keep.txt`);
  await dialog.locator('input').press('Enter');
  await expect(dialog.getByTestId('fs-error')).toHaveText('已经有同名的文件或文件夹。');
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  expect(disk('dest/loose.txt')).toBe('loose\n');
  expect(disk('dest/keep.txt')).toBe('keep\n');
});

test('a new folder shows while empty, and Del deletes it after asking', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await dirRow(page, 'dest').click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="new-folder"]').click();
  const dialog = page.getByTestId('fs-dialog');
  await expect(dialog.locator('input')).toHaveValue(`${DIR}/dest/`);
  await dialog.locator('input').fill(`${DIR}/empty`);
  await dialog.locator('input').press('Enter');
  await expect(dirRow(page, 'empty')).toBeVisible();
  expect(readdirSync(join(env.repo, DIR, 'empty'))).toEqual([]);

  await dirRow(page, 'empty').focus();
  await page.keyboard.press('Delete');
  await expect(dialog).toContainText(`${DIR}/empty`);
  await page.keyboard.press('Escape'); // asked, not done
  await expect(dialog).toBeHidden();
  expect(existsSync(join(env.repo, DIR, 'empty'))).toBe(true);
  await dirRow(page, 'empty').focus();
  await page.keyboard.press('Delete');
  await dialog.locator('button[type=submit]').click();
  await expect(dirRow(page, 'empty')).toHaveCount(0);
  expect(existsSync(join(env.repo, DIR, 'empty'))).toBe(false);
});
