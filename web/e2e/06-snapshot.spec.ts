// Snapshot mode: the working tree and a historic commit.
import { expect, test } from '@playwright/test';
import { BUILD, CALC, SPLIT, STRINGS, TEST, env, expectFiles, open } from './helpers';

test('browse the working tree', async ({ page }) => {
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await expectFiles(page, ['.gitignore', BUILD, 'README.md', 'gradle/libs.versions.toml', 'notes/Read Me.md',
    'settings.gradle.kts', SPLIT, CALC, STRINGS, 'stack.conf', TEST].filter((p) => p !== '.gitignore'));
  await page.locator(`aside [data-path="${CALC}"]`).click();
  const viewer = page.getByTestId('viewer');
  await expect(viewer.locator('tr.ln')).toHaveCount(28);
  // The working tree's content: the uncommitted re-indent is there.
  await expect(viewer.locator('tr.ln[data-line="20"] td.code')).toHaveText('          val share = cents / people');
  await expect(viewer.locator('tr.ln[data-line="1"] .hljs-keyword')).toHaveText('package');
  // The untracked file opens too.
  await page.locator('aside [data-path="notes/Read Me.md"]').click();
  await expect(viewer.locator('tr.ln')).toHaveText(['1Remember to update the README.']);
  // The filter narrows the tree.
  await page.getByTestId('snap-filter').fill('kotlin/tips/T');
  await expectFiles(page, [CALC, TEST]);
});

test('browse a historic commit', async ({ page }) => {
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  const rev = page.getByTestId('snap-rev');
  await rev.fill(env.main.slice(0, 12));
  await rev.press('Enter');
  await expectFiles(page, [BUILD, 'gradle/libs.versions.toml', 'settings.gradle.kts', CALC, TEST, STRINGS]);
  await expect(page.getByTestId('snap-meta')).toContainText(env.main.slice(0, 12));
  await page.locator(`aside [data-path="${CALC}"]`).click();
  const viewer = page.getByTestId('viewer');
  await expect(viewer.locator('tr.ln')).toHaveCount(15);
  await expect(viewer).toContainText('require(percent >= 0) { "percent must not be negative" }');
  await expect(viewer).not.toContainText('split');
  // Back to the working tree.
  await page.getByTestId('snap-working').click();
  await expect(viewer).toContainText('fun split(');
});

test('binary files and bad revisions get a notice', async ({ page }) => {
  await open(page, 'tipcalc-wt');
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.locator('aside [data-path="assets/logo.bin"]').click();
  await expect(page.getByTestId('snap-notice')).toHaveText('二进制文件，无法显示。');
  await page.getByTestId('snap-rev').fill('nope');
  await page.getByTestId('snap-rev').press('Enter');
  await expect(page.getByText('unknown revision: nope').first()).toBeVisible();
});
