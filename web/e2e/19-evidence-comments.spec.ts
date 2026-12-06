// Screenshots of comments outside the diff for a reviewer of this change, plus the agent's view
// of them (list and list --json), taken only when EVIDENCE_DIR is set.
import { readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { api, CALC, cli, env, file, open, setMode } from './helpers';

const dir = process.env.EVIDENCE_DIR;
test.skip(!dir, 'set EVIDENCE_DIR to take screenshots');
test.use({ deviceScaleFactor: 2 });

const TOML = 'gradle/libs.versions.toml';
const PNG = 'logo.png';
const pngBytes = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

async function snapshot(page: Page, path: string) {
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.locator(`aside [data-path="${path}"]`).click();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', path);
}

test('screenshots of comments in Snapshot and Diff', async ({ page }) => {
  const shot = (name: string) => page.screenshot({ path: join(dir!, name) });
  const tomlPath = join(env.repo, TOML);
  const toml = readFileSync(tomlPath, 'utf8');
  const pngPath = join(env.repo, PNG);
  writeFileSync(pngPath, pngBytes);
  const calcLines = readFileSync(join(env.repo, CALC), 'utf8').split('\n');
  const split = calcLines.findIndex((l) => l.includes('fun split(')) + 1;
  const ids: string[] = [];
  try {
    const add = async (data: Record<string, unknown>) => ids.push((await api<{ id: string }>('/api/comments', data)).id);
    await add({ body: 'Pin JUnit 5 instead?', target: { path: TOML }, selector: { type: 'lines', line: 3 } });
    await add({ body: 'Should `split` reject **0** people up front?', target: { path: CALC }, selector: { type: 'lines', start_line: split, line: split + 1 } });
    await add({ body: 'Use an SVG for the logo', target: { path: PNG }, selector: { type: 'file' } });
    await add({ body: 'Say what it splits', target: { path: 'README.md' }, selector: { type: 'text-quote', exact: 'splits bills' } });
    await api('/api/submit', { summary: '' });
    cli(['reply', ids[0], '-m', 'JUnit 4 is what the tests use today; I can move them in a follow-up.']);

    await open(page);
    await snapshot(page, TOML);
    await expect(page.locator('[data-testid=viewer] tr.thread-row')).toContainText('Pin JUnit 5');
    await shot('1-snapshot-line-comment-file-not-in-diff.png');

    await page.getByRole('button', { name: 'Diff', exact: true }).click();
    await setMode(page, 'branch');
    await expect(page.getByTestId('other-threads')).toContainText('Pin JUnit 5');
    await shot('2-diff-same-comment-in-other-files-panel.png');

    const calc = file(page, CALC);
    const row = calc.locator(`tr.ln[data-n="${split + 1}"] + tr.thread-row`);
    await expect(row).toContainText('reject');
    await row.scrollIntoViewIfNeeded();
    await page.evaluate(() => window.scrollBy(0, -200));
    await shot('3a-diff-new-side-comment.png');
    await snapshot(page, CALC);
    const srow = page.locator(`[data-testid=viewer] tr.ln[data-line="${split + 1}"] + tr.thread-row`);
    await expect(srow).toContainText('reject');
    await srow.scrollIntoViewIfNeeded();
    await page.evaluate(() => window.scrollBy(0, -200));
    await shot('3b-snapshot-same-comment.png');

    writeFileSync(tomlPath, toml.replace('junit = "4.13.2"', 'junit = "5.11.0"'));
    await snapshot(page, TOML);
    await page.locator('body').press('r');
    await expect(page.getByTestId('file-threads').locator('.badge.outdated')).toBeVisible();
    await shot('4-snapshot-outdated-original-context.png');

    await snapshot(page, PNG);
    await expect(page.getByTestId('file-threads')).toContainText('SVG');
    await shot('5-snapshot-png-whole-file-comment.png');

    await snapshot(page, 'README.md');
    await expect(page.getByTestId('file-threads')).toContainText('splits bills');
    await shot('6-snapshot-text-quote-comment.png');

    writeFileSync(join(dir!, 'list.txt'), cli(['list', '--all']));
    writeFileSync(join(dir!, 'list.json'), cli(['list', '--all', '--json']));
  } finally {
    writeFileSync(tomlPath, toml);
    rmSync(pngPath, { force: true });
    for (const id of ids) await api(`/api/comments/${id}/status`, { status: 'resolved' }).catch(() => {});
  }
});
