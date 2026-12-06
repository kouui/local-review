// Side by side, whitespace (for the whole view and one file) and the kind filter.
import { expect, test } from '@playwright/test';
import { CALC, SPLIT, TEST, expectFiles, file, open, setMode } from './helpers';

test('side by side, with the s key and the option', async ({ page }) => {
  await open(page);
  await setMode(page, 'working');
  const table = file(page, SPLIT).getByTestId('diff-table');
  await expect(table).not.toHaveClass(/sbs/);
  await page.locator('body').press('s');
  await expect(table).toHaveClass(/sbs/);
  // Old on the left, new on the right; a change with no old line leaves the left blank.
  await expect(table.locator('tr.ln.change').first().locator('td.code.blank')).toHaveCount(1);
  await page.reload();
  await expect(file(page, SPLIT).getByTestId('diff-table')).toHaveClass(/sbs/); // remembered
  await page.getByText('选项').click();
  await page.getByTestId('sbs').uncheck();
  await expect(file(page, SPLIT).getByTestId('diff-table')).not.toHaveClass(/sbs/);
});

test('hide whitespace for the view', async ({ page }) => {
  await open(page);
  await setMode(page, 'working');
  await expectFiles(page, ['notes/Read Me.md', 'stack.conf', SPLIT, CALC]);
  await page.getByText('选项').click();
  await page.getByTestId('ws').check();
  // The re-indent is the only change to TipCalculator.kt, so it drops out.
  await expectFiles(page, ['notes/Read Me.md', 'stack.conf', SPLIT]);
  await page.getByTestId('ws').uncheck();
  await expectFiles(page, ['notes/Read Me.md', 'stack.conf', SPLIT, CALC]);
});

test('hide whitespace for one file', async ({ page }) => {
  await open(page);
  await setMode(page, 'working');
  const calc = file(page, CALC);
  await expect(calc.locator('tr.ln.add')).toHaveCount(1);
  await calc.getByRole('button', { name: '隐藏空白' }).click();
  await expect(calc.getByText('只有空白改动')).toBeVisible();
  await expect(calc.locator('tr.ln')).toHaveCount(0);
  await expect(file(page, SPLIT).locator('tr.ln.add')).not.toHaveCount(0); // other files keep theirs
  await calc.getByRole('button', { name: '显示空白' }).click();
  await expect(calc.locator('tr.ln.add')).toHaveCount(1);
});

test('kind filter', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const filter = page.locator('.kind-filter');
  await expect(filter.locator('button')).toHaveText(['全部 8', '代码 4', '测试 1', '资源 1', '项目 2']);
  await filter.getByRole('button', { name: '测试 1' }).click();
  await expectFiles(page, [TEST]);
  await expect(page.locator('section.file')).toHaveCount(1);
  await expect(page.getByTestId('totals')).toContainText('1 个文件');
  await page.reload();
  await expectFiles(page, [TEST]); // remembered
  await page.locator('.kind-filter').getByRole('button', { name: '全部 8' }).click();
  await expect(page.locator('section.file')).toHaveCount(8);
});

test('collapse, viewed and the file tree', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const split = file(page, SPLIT);
  await split.locator('[data-act=viewed]').check();
  await expect(split.getByTestId('diff-table')).toHaveCount(0);
  await expect(page.locator(`aside a[data-path="${SPLIT}"]`)).toHaveClass(/viewed/);
  // Picking it in the tree opens it again and clears the mark.
  await page.locator(`aside a[data-path="${SPLIT}"]`).click();
  await expect(split.getByTestId('diff-table')).toBeVisible();
  await expect(split.locator('[data-act=viewed]')).not.toBeChecked();
  await page.locator('body').press('f');
  await expect(page.getByTestId('files')).toHaveCount(0);
  await page.locator('body').press('f');
  await expect(page.getByTestId('files')).toBeVisible();
});
