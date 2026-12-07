import { execFileSync } from 'node:child_process';
import { expect, type Page } from '@playwright/test';
import type { E2E } from './global-setup';

export const env: E2E = JSON.parse(process.env.LR_E2E ?? '{}');

/** Runs the local-review CLI in a worktree, the way an agent would. */
export function cli(args: string[], cwd = env.repo): string {
  return execFileSync(env.bin, args, { cwd, encoding: 'utf8', env: { ...process.env, LOCAL_REVIEW_HOME: env.home } });
}

export async function api<T = unknown>(path: string, body?: unknown, prefix = '/w/tipcalc'): Promise<T> {
  const r = await fetch(env.url + prefix + path, body === undefined ? {} : {
    method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1' }, body: JSON.stringify(body),
  });
  const j = await r.json();
  if (!r.ok) throw new Error(JSON.stringify(j));
  return j as T;
}

/**
 * Opens a worktree's page and waits for the diff (or snapshot) to load.
 *
 * E2E_CPU_THROTTLE=4 (any rate above 1) slows the page's CPU down that many times, to try the
 * specs as on a slow machine: `E2E_CPU_THROTTLE=4 npx playwright test`. Off unless set.
 */
export async function open(page: Page, id = 'tipcalc') {
  const rate = Number(process.env.E2E_CPU_THROTTLE);
  if (rate > 1) await (await page.context().newCDPSession(page)).send('Emulation.setCPUThrottlingRate', { rate });
  await page.goto(`${env.url}/w/${id}/`);
  await expect(page.locator('header h1')).toBeVisible();
  await settled(page);
}

/** The paths in the file tree, sorted. */
export async function treePaths(page: Page): Promise<string[]> {
  return (await page.locator('aside [data-path]').evaluateAll((els) => els.map((e) => e.getAttribute('data-path')!))).sort();
}

/** Shows a diff mode and waits for its view: a click on the view being replaced would be lost. */
export async function setMode(page: Page, mode: string) {
  await page.getByTestId('mode').selectOption(mode);
  await settled(page);
}

/** Waits until the view shown has loaded (it shows something, and isn't loading anything). */
export async function settled(page: Page) {
  await expect(page.locator('main[aria-busy="false"] > :not(:empty)').first()).toBeVisible();
}

/** Waits until the file tree lists exactly these paths. */
export async function expectFiles(page: Page, paths: string[]) {
  await expect.poll(() => treePaths(page)).toEqual([...paths].sort());
}

export const CALC = 'src/main/kotlin/tips/TipCalculator.kt';
export const SPLIT = 'src/main/kotlin/tips/Split.kt';
export const TEST = 'src/test/kotlin/tips/TipCalculatorTest.kt';
export const STRINGS = 'src/main/res/values/strings.xml';
export const BUILD = 'build.gradle.kts';

export function file(page: Page, path: string) {
  return page.locator(`section.file[data-path="${path}"]`);
}

/** Shows the Snapshot view of the working tree. */
export async function snapshotView(page: Page) {
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await expect(page.getByTestId('snap-meta')).toContainText('可编辑');
}

/** Opens a file of the snapshot's tree. */
export async function openFile(page: Page, path: string) {
  await page.locator(`aside [data-path="${path}"]`).click();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', path);
}

/** The trash of the example repo's review state, which file operations' specs must leave empty. */
export const TRASH = '.git/local-review/trash';

/** Drops the comments a spec made: deletes the drafts, resolves the rest. */
export async function dropComments(ids: string[]) {
  const { comments } = await api<{ comments: { id: string; status: string }[] }>('/api/comments');
  for (const c of comments.filter((x) => ids.includes(x.id))) {
    if (c.status === 'draft') await api(`/api/comments/${c.id}/delete`, {});
    else if (c.status !== 'resolved') await api(`/api/comments/${c.id}/status`, { status: 'resolved' });
  }
}

/** Picks the interface language with the switcher in the header. */
export async function pickLang(page: Page, lang: 'zh' | 'en' | 'ja') {
  await page.getByTestId('lang').click();
  await page.getByTestId(`lang-${lang}`).click();
  await expect(page.getByTestId(`lang-${lang}`)).toBeHidden(); // the menu closed
}
