// Every diff mode, and stepping through commits.
import { expect, test } from '@playwright/test';
import { rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { BUILD, CALC, SPLIT, STRINGS, TEST, api, env, expectFiles, open, setMode } from './helpers';

const BRANCH = [BUILD, 'README.md', 'notes/Read Me.md', 'stack.conf', SPLIT, CALC, TEST, STRINGS];

test('all commits vs base', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  await expectFiles(page, BRANCH);
  await expect(page.getByTestId('view-meta')).toContainText('2 个提交');
  await expect(page.locator('section.file')).toHaveCount(8);
});

test('uncommitted changes', async ({ page }) => {
  await open(page);
  await setMode(page, 'working');
  await expectFiles(page, ['notes/Read Me.md', 'stack.conf', SPLIT, CALC]);
});

test('one commit at a time, stepping with [ and ]', async ({ page }) => {
  await open(page);
  await setMode(page, 'commit');
  const commit = page.getByTestId('commit');
  await expect(commit).toHaveValue(env.commits[0]);
  await expectFiles(page, [BUILD, SPLIT, CALC, TEST, STRINGS]);
  await page.locator('body').press(']');
  await expect(commit).toHaveValue(env.commits[1]);
  await expectFiles(page, ['README.md']);
  await page.locator('body').press(']'); // already the last one
  await expect(commit).toHaveValue(env.commits[1]);
  await page.locator('body').press('[');
  await expect(commit).toHaveValue(env.commits[0]);
  await expectFiles(page, [BUILD, SPLIT, CALC, TEST, STRINGS]);
  // The buttons do the same.
  await page.getByRole('button', { name: '下一个提交 (])' }).click();
  await expectFiles(page, ['README.md']);
});

test('one stack branch at a time', async ({ page }) => {
  await open(page);
  await setMode(page, 'stack');
  await expect(page.getByTestId('stack')).toHaveValue('feature/split-bill');
  await expectFiles(page, BRANCH);
});

test('compare with any commit', async ({ page }) => {
  await open(page);
  await setMode(page, 'compare');
  await expect(page.getByText('输入一个 commit、分支或 tag，与当前工作区对比。')).toBeVisible();
  const rev = page.getByTestId('compare-rev');
  await rev.fill('main');
  await rev.press('Enter');
  await expectFiles(page, BRANCH);
  await expect(page.getByTestId('view-meta')).toContainText(env.main.slice(0, 8));
  await rev.fill(env.commits[0].slice(0, 10));
  await rev.press('Enter');
  await expectFiles(page, ['README.md', 'notes/Read Me.md', 'stack.conf', SPLIT, CALC]);
  await rev.fill('no-such-rev');
  await rev.press('Enter');
  await expect(page.getByText('unknown ref: no-such-rev')).toBeVisible();
});

test('since my last review', async ({ page }) => {
  // Submit a review, then change a file: only that change shows.
  await api('/api/comments', { body: 'A general note for the since view' });
  await api('/api/submit', { summary: '' });
  await open(page);
  await setMode(page, 'since');
  await expect(page.getByText('此视图中没有改动。')).toBeVisible();
  const extra = join(env.repo, 'since.txt');
  writeFileSync(extra, 'after the review\n');
  try {
    await page.locator('body').press('r');
    await expectFiles(page, ['since.txt']);
  } finally {
    rmSync(extra);
  }
});
