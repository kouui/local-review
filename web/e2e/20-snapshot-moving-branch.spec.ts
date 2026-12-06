// A snapshot of a branch shows that branch as its tree was read: when the branch moves on, the
// files opened afterwards are still the ones of the commit shown, which is also what new comments
// target, until the snapshot is reloaded.
import { execFileSync } from 'node:child_process';
import { expect, test } from '@playwright/test';
import { api, env, open } from './helpers';

const git = (args: string[], extra: NodeJS.ProcessEnv = {}) =>
  execFileSync('git', args, { cwd: env.repo, encoding: 'utf8', env: { ...process.env, ...extra } }).trim();

const BRANCH = 'e2e-moving';
const README = 'README.md';

interface Comment { id: string; body: string; target: { rev: string } | null }

test('files opened after the branch moves come from the commit shown', async ({ page }) => {
  git(['branch', '-f', BRANCH, 'HEAD']);
  const before = git(['rev-parse', BRANCH]);
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  try {
    const rev = page.getByTestId('snap-rev');
    await rev.fill(BRANCH);
    await rev.press('Enter');
    await expect(page.getByTestId('snap-meta')).toContainText(before.slice(0, 8));
    await page.locator('aside [data-path="settings.gradle.kts"]').click();
    await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', 'settings.gradle.kts');

    // The branch moves on: a commit on it rewrites the README (the working tree is left alone).
    const index = `${env.repo}/.git/e2e-moving-index`;
    const blob = execFileSync('git', ['hash-object', '-w', '--stdin'], { cwd: env.repo, input: '# Moved on\n', encoding: 'utf8' }).trim();
    git(['read-tree', BRANCH], { GIT_INDEX_FILE: index });
    git(['update-index', '--cacheinfo', `100644,${blob},${README}`], { GIT_INDEX_FILE: index });
    const tree = git(['write-tree'], { GIT_INDEX_FILE: index });
    git(['update-ref', `refs/heads/${BRANCH}`, git(['commit-tree', tree, '-p', before, '-m', 'Move on'])]);

    await page.locator(`aside [data-path="${README}"]`).click();
    const viewer = page.getByTestId('viewer');
    await expect(viewer).toContainText('Works out tips and splits bills.');
    await expect(viewer).not.toContainText('Moved on');

    // A comment made here is on the commit shown.
    const row = viewer.locator('tr.ln[data-line="1"]');
    await row.hover();
    await row.locator('.addc').click();
    const form = page.getByTestId('snap-file').getByTestId('comment-form');
    await form.locator('textarea').fill('Pinned to the commit shown');
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    await expect(form).toHaveCount(0);
    const { comments } = await api<{ comments: Comment[] }>('/api/comments');
    const c = comments.find((x) => x.body === 'Pinned to the commit shown')!;
    expect(c.target!.rev).toBe(before);
    await api(`/api/comments/${c.id}/delete`, {});
  } finally {
    await page.getByTestId('snap-working').click();
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
    git(['branch', '-D', BRANCH]);
  }
});
