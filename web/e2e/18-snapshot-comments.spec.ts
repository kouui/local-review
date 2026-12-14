// Comments in the Snapshot view: lines of a file that isn't in the diff, following the code as the
// agent edits it, going outdated with the original context; the same comment in Snapshot and Diff;
// a whole-file comment on an image; and `list --json` against the version 2 JSON Schema.
import { readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import Ajv2020 from 'ajv/dist/2020.js';
import { expect, test, type Locator, type Page } from '@playwright/test';
import { api, CALC, cli, env, file, open, setMode } from './helpers';

const TOML = 'gradle/libs.versions.toml';
const PNG = 'logo.png';
// A 1×1 transparent PNG.
const pngBytes = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');

interface Comment { id: string; status: string }

async function snapshot(page: Page, path: string) {
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.locator(`aside [data-path="${path}"]`).click();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', path);
}

/** The thread row under line n of the snapshot viewer. */
const underLine = (page: Page, n: number) => page.locator(`[data-testid=viewer] tr.ln[data-line="${n}"] + tr.thread-row`);

async function commentOnViewerLine(page: Page, n: number, body: string) {
  const row = page.locator(`[data-testid=viewer] tr.ln[data-line="${n}"]`);
  await row.hover();
  await row.locator('.addc').click();
  const form = page.getByTestId('snap-file').getByTestId('comment-form');
  await form.locator('textarea').fill(body);
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form).toHaveCount(0);
}

async function submitAll(page: Page) {
  await page.getByRole('button', { name: /提交 review（\d+）/ }).click();
  await page.getByTestId('submit-dialog').getByRole('button', { name: '提交 review' }).click();
  await expect(page.getByText('review 已提交。')).toBeVisible();
}

async function cleanUp(ids: string[]) {
  const { comments } = await api<{ comments: Comment[] }>('/api/comments');
  for (const c of comments.filter((x) => ids.includes(x.id))) {
    if (c.status === 'draft') await api(`/api/comments/${c.id}/delete`, {});
    else if (c.status !== 'resolved') await api(`/api/comments/${c.id}/status`, { status: 'resolved' });
  }
}

const idOf = async (t: Locator) => (await t.getAttribute('data-id'))!;

test('a line comment on a file outside the diff follows the code, then goes outdated', async ({ page }) => {
  const path = join(env.repo, TOML);
  const original = readFileSync(path, 'utf8');
  const line = original.split('\n').indexOf('junit = "4.13.2"') + 1;
  const ids: string[] = [];
  try {
    await open(page);
    await setMode(page, 'branch');
    await expect(file(page, CALC)).toBeVisible();
    await expect(file(page, TOML)).toHaveCount(0); // not in the diff

    await snapshot(page, TOML);
    await commentOnViewerLine(page, line, 'Pin JUnit 5 instead?');
    const thread = underLine(page, line).getByTestId('thread');
    await expect(thread).toHaveAttribute('data-status', 'draft');
    ids.push(await idOf(thread));
    await submitAll(page);
    await expect(thread).toHaveAttribute('data-status', 'open');
    expect(cli(['list'])).toContain(`${ids[0]} · open · ${TOML}:${line} · project\n`);

    // The agent inserts three lines above it and replies: the page moves the thread by itself.
    const lines = original.split('\n');
    lines.splice(1, 0, '# one', '# two', '# three');
    writeFileSync(path, lines.join('\n'));
    cli(['reply', ids[0], '-m', 'Added a header; JUnit stays at 4 for now.']);
    await expect(underLine(page, line + 3).getByTestId('thread')).toHaveAttribute('data-status', 'replied', { timeout: 4000 });
    await expect(underLine(page, line)).toHaveCount(0);
    await expect(page.locator(`[data-testid=viewer] tr.ln[data-line="${line + 3}"] td.code`)).toHaveText('junit = "4.13.2"');
    expect(cli(['list', '--all'])).toContain(`${ids[0]} · replied · ${TOML}:${line + 3} · project\n`);

    // The agent changes the commented line itself: outdated, shown above the file with its
    // original context.
    writeFileSync(path, lines.join('\n').replace('junit = "4.13.2"', 'junit = "5.11.0"'));
    await page.locator('body').press('r');
    const outdated = page.getByTestId('file-threads').locator(`[data-id="${ids[0]}"]`);
    await expect(outdated.locator('.badge.outdated')).toBeVisible();
    await expect(outdated.locator('.loc')).toContainText(`原第 ${line} 行`);
    await expect(outdated.getByTestId('thread-context')).toContainText('[versions]');
    await expect(outdated.getByTestId('thread-context')).toContainText('junit = "4.13.2"');
    await expect(page.locator('[data-testid=viewer] tr.thread-row')).toHaveCount(0);
    expect(cli(['list', '--all'])).toContain(`${ids[0]} · replied · ${TOML} (OUTDATED: originally line ${line}; that code has since changed)`);
  } finally {
    writeFileSync(path, original);
    await cleanUp(ids);
  }
});

test('the same comment shows in the diff and in the snapshot', async ({ page }) => {
  const text = readFileSync(join(env.repo, CALC), 'utf8').split('\n');
  const inDiff = text.findIndex((l) => l.includes('fun split(')) + 1;
  const inSnap = inDiff + 1;
  const ids: string[] = [];
  try {
    await open(page);
    await setMode(page, 'branch');
    const calc = file(page, CALC);

    // Made in the diff, on the new side...
    const row = calc.locator(`tr.ln[data-n="${inDiff}"]`);
    await row.hover();
    await row.locator('.addc').last().click();
    await calc.getByTestId('comment-form').locator('textarea').fill('Made in the diff');
    await calc.getByTestId('comment-form').getByRole('button', { name: '添加 review 评论' }).click();
    const fromDiff = calc.getByTestId('thread').filter({ hasText: 'Made in the diff' });
    ids.push(await idOf(fromDiff));

    // ...is under the same line of the working tree's snapshot.
    await snapshot(page, CALC);
    await expect(underLine(page, inDiff).getByTestId('thread').filter({ hasText: 'Made in the diff' })).toBeVisible();

    // And the other way round, a range dragged out in the snapshot.
    const a = page.locator(`[data-testid=viewer] tr.ln[data-line="${inSnap - 1}"]`);
    const b = page.locator(`[data-testid=viewer] tr.ln[data-line="${inSnap}"]`);
    await a.hover();
    const btn = await a.locator('.addc').boundingBox();
    await page.mouse.move(btn!.x + 5, btn!.y + 5);
    await page.mouse.down();
    const box = await b.boundingBox();
    await page.mouse.move(box!.x + 200, box!.y + box!.height / 2, { steps: 5 });
    await page.mouse.up();
    const form = page.getByTestId('snap-file').getByTestId('comment-form');
    await expect(form.getByTestId('form-where')).toHaveText(`第 ${inSnap - 1}–${inSnap} 行`);
    await form.locator('textarea').fill('Made in the snapshot');
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    const fromSnap = underLine(page, inSnap).getByTestId('thread').filter({ hasText: 'Made in the snapshot' });
    await expect(fromSnap.locator('.loc')).toHaveText(`第 ${inSnap - 1}–${inSnap} 行`);
    ids.push(await idOf(fromSnap));

    await page.getByRole('button', { name: 'Diff', exact: true }).click();
    await expect(calc.locator(`tr.ln[data-n="${inSnap}"] + tr.thread-row`)).toContainText('Made in the snapshot');
    await expect(calc.locator(`tr.ln[data-n="${inDiff}"] + tr.thread-row`)).toContainText('Made in the diff');
  } finally {
    await cleanUp(ids);
  }
});

test('a whole-file comment on a PNG goes through the whole review', async ({ page }) => {
  const path = join(env.repo, PNG);
  writeFileSync(path, pngBytes);
  const ids: string[] = [];
  try {
    await open(page);
    await snapshot(page, PNG);
    // Shown as the image it is, with its threads above it.
    await expect.poll(() => page.getByTestId('snap-image').evaluate((i: HTMLImageElement) => i.naturalWidth)).toBe(1);
    await expect(page.getByTestId('snap-notice')).toHaveCount(0);
    await page.getByTestId('snap-file').locator('[data-act=file-comment]').click();
    const form = page.getByTestId('snap-file').getByTestId('comment-form');
    await expect(form.getByTestId('form-where')).toHaveText('整个文件');
    await form.locator('textarea').fill('Use an SVG for the logo');
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    const thread = page.getByTestId('file-threads').getByTestId('thread');
    await expect(thread).toHaveAttribute('data-status', 'draft');
    await expect(thread.locator('.loc')).toHaveText(`${PNG}（整个文件）`);
    ids.push(await idOf(thread));
    await expect(page.getByTestId('snap-image')).toBeVisible();

    await submitAll(page);
    await expect(thread).toHaveAttribute('data-status', 'open');
    expect(cli(['list'])).toContain(`## ${ids[0]} · open · ${PNG} (file) · resource\n\n**reviewer:** Use an SVG for the logo`);
    cli(['reply', ids[0], '--addressed', '-m', 'Replaced it with logo.svg.']);
    await expect(thread).toHaveAttribute('data-status', 'addressed', { timeout: 4000 });
    await expect(thread.getByText('Replaced it with logo.svg.')).toBeVisible();
    await thread.getByRole('button', { name: '解决' }).click();
    await expect(thread).toHaveAttribute('data-status', 'resolved');
    expect(cli(['list', '--all'])).toContain(`## ${ids[0]} · resolved · ${PNG} (file) · resource`);

    // It is in the diff too, above the file.
    await page.getByRole('button', { name: 'Diff', exact: true }).click();
    await setMode(page, 'branch');
    await expect(file(page, PNG).locator(`.outside [data-id="${ids[0]}"]`)).toBeVisible();
  } finally {
    rmSync(path, { force: true });
    await cleanUp(ids);
  }
});

test('comments on a commit and on a quote, and list --json against the schema', async ({ page }) => {
  const ids: string[] = [];
  try {
    // A text-quote comment (made through the API: the UI makes them with the HTML preview).
    const quote = await api<{ id: string }>('/api/comments', {
      body: 'Say what it splits', target: { path: 'README.md' }, selector: { type: 'text-quote', exact: 'splits bills' },
    });
    ids.push(quote.id);
    await open(page);
    await snapshot(page, 'README.md');
    const q = page.getByTestId('file-threads').locator(`[data-id="${quote.id}"]`);
    await expect(q.locator('.loc')).toHaveText('README.md "splits bills"');
    await expect(q.getByTestId('thread-context')).toHaveText('splits bills');

    // A line comment on a historic commit stays with that commit.
    await page.getByTestId('snap-rev').fill(env.main.slice(0, 12));
    await page.getByTestId('snap-rev').press('Enter');
    await page.locator(`aside [data-path="${CALC}"]`).click();
    await expect(page.getByTestId('viewer')).toContainText('must not be negative');
    await commentOnViewerLine(page, 3, 'At main');
    const pinned = underLine(page, 3).getByTestId('thread');
    ids.push(await idOf(pinned));
    await page.getByTestId('snap-working').click();
    await expect(page.getByTestId('viewer')).toContainText('fun split(');
    await expect(page.locator(`[data-id="${ids[1]}"]`)).toHaveCount(0);
    await submitAll(page);
    const out = cli(['list']);
    expect(out).toContain(`${ids[0]} · open · README.md "splits bills"\n`);
    expect(out).toContain(`${ids[1]} · open · ${CALC}:3 @${env.main.slice(0, 8)}\n`);

    const schema = JSON.parse(readFileSync(resolve(dirname(fileURLToPath(import.meta.url)), '../../docs/schema/comments-v2.schema.json'), 'utf8'));
    const validate = new Ajv2020({ allErrors: true, strict: true }).compile(schema);
    const listed = JSON.parse(cli(['list', '--all', '--json']));
    const kinds = new Set(listed.map((c: { selector: { type: string } | null }) => c.selector?.type ?? 'general'));
    expect([...kinds].sort()).toEqual(expect.arrayContaining(['file', 'lines', 'text-quote']));
    expect(validate(listed), JSON.stringify(validate.errors)).toBe(true);
    const mine = listed.find((c: { id: string }) => c.id === ids[1]);
    expect(mine.target).toEqual({ path: CALC, rev: env.main, side: null });
    expect(mine.selector).toMatchObject({ type: 'lines', line: 3 });
  } finally {
    await cleanUp(ids);
  }
});
