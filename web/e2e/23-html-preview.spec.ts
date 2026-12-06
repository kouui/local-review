// The HTML preview: a small site (a page with CSS, an image and a script, by relative paths)
// rendered from the preview server; comments on its elements and text, which follow the page as
// the agent edits it; the page's own scripts on and off; the same threads in the source view.
import { execFileSync } from 'node:child_process';
import { request } from 'node:http';
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { expect, test, type FrameLocator, type Page } from '@playwright/test';
import { shortQuote } from '../src/lib/location';
import { api, cli, env, open, settled } from './helpers';

const PAGE = 'site/index.html';
// A 1×1 transparent PNG.
const png = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII=', 'base64');
const html = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Tip calculator</title>
  <link rel="stylesheet" href="css/site.css">
  <script src="js/app.js"></script>
</head>
<body>
  <header id="top">
    <img src="img/logo.png" alt="Tip calculator logo" width="32" height="32">
    <h1>Tip calculator</h1>
  </header>
  <main>
    <p class="lead">Works out tips and splits bills between friends.</p>
    <section>
      <h2>How it works</h2>
      <p>Enter the bill, pick a percentage, and share the total.</p>
      <p>Rounding is always to the cent.</p>
    </section>
    <p id="js-status">Scripts did not run.</p>
  </main>
</body>
</html>
`;
const files: Record<string, string | Buffer> = {
  [PAGE]: html,
  'site/css/site.css': 'body { font-family: sans-serif; margin: 24px; }\nh1 { color: rgb(0, 100, 0); }\nsection { border: 1px solid #ccc; padding: 4px 12px; }\n',
  'site/js/app.js': "addEventListener('DOMContentLoaded', () => {\n  document.getElementById('js-status').textContent = 'Scripts ran.';\n});\n",
  'site/img/logo.png': png,
  'site/notes.txt': 'Notes on the tip calculator.\n',
};
const ENTER = 'Enter the bill, pick a percentage, and share the total.';

function writeSite(page = html) {
  for (const [p, data] of Object.entries({ ...files, [PAGE]: page })) {
    mkdirSync(dirname(join(env.repo, p)), { recursive: true });
    writeFileSync(join(env.repo, p), data);
  }
}

// The tests build on each other's comments.
test.describe.configure({ mode: 'serial' });
const ids: string[] = [];
let previewOrigin = '';

test.beforeAll(async () => {
  writeSite();
  previewOrigin = (await api<{ preview: string }>('/api/meta')).preview;
});

test.afterAll(async () => {
  rmSync(join(env.repo, 'site'), { recursive: true, force: true });
  const { comments } = await api<{ comments: { id: string; status: string }[] }>('/api/comments');
  for (const c of comments.filter((x) => ids.includes(x.id))) {
    if (c.status === 'draft') await api(`/api/comments/${c.id}/delete`, {});
    else if (c.status !== 'resolved') await api(`/api/comments/${c.id}/status`, { status: 'resolved' });
  }
});

/** Opens the page in the Snapshot view, rendered; returns the page's frame. */
async function preview(page: Page): Promise<FrameLocator> {
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.locator(`aside [data-path="${PAGE}"]`).click();
  await expect(page.getByTestId('preview-frame')).toBeVisible();
  const frame = page.frameLocator('[data-testid=preview-frame]');
  await expect(frame.locator('h1')).toHaveText('Tip calculator');
  return frame;
}

const card = (page: Page, id: string) => page.getByTestId('preview-cards').locator(`[data-card="${id}"]`);
const mark = (frame: FrameLocator, id: string) => frame.locator(`local-review-layer [data-mark="${id}"]`).first();

async function addComment(page: Page, body: string): Promise<string> {
  const form = page.getByTestId('preview-cards').getByTestId('comment-form');
  await form.locator('textarea').fill(body);
  await form.getByRole('button', { name: '添加 review 评论' }).click();
  await expect(form).toHaveCount(0);
  const id = (await page.getByTestId('preview-cards').locator('[data-card]').filter({ hasText: body }).getAttribute('data-card'))!;
  ids.push(id);
  return id;
}

/**
 * Whether a mark's box sits on the element (the box is drawn over it). Marks are drawn once the
 * page and its anchors have loaded, and can move while the page settles: check with expect.poll.
 */
async function markOn(frame: FrameLocator, id: string, target: string) {
  const m = await mark(frame, id).boundingBox();
  const el = await frame.locator(target).boundingBox();
  return !!m && !!el && Math.abs(m.x - el.x) < 2 && Math.abs(m.y - el.y) < 2 && Math.abs(m.width - el.width) < 2;
}

test('the page renders with its CSS, image and script, and takes element comments', async ({ page }) => {
  const responses: { url: string; status: number }[] = [];
  const failed: string[] = [];
  page.on('response', (r) => r.url().startsWith(previewOrigin) && responses.push({ url: r.url(), status: r.status() }));
  page.on('requestfailed', (r) => failed.push(r.url()));
  const frame = await preview(page);
  await expect(frame.locator('#js-status')).toHaveText('Scripts ran.');
  await expect(frame.locator('h1')).toHaveCSS('color', 'rgb(0, 100, 0)');
  expect(await frame.locator('img').evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth)).toBe(1);
  const loaded = responses.map((r) => r.url.slice(r.url.indexOf('/site/') + 1)).sort();
  expect(loaded).toEqual(['site/css/site.css', 'site/img/logo.png', 'site/index.html', 'site/js/app.js']);
  expect(responses.filter((r) => r.status !== 200)).toEqual([]);
  expect(failed).toEqual([]);

  // Pick an element: the one under the mouse is outlined, a click picks it; then its parent and back.
  await page.getByTestId('pick-element').click();
  const target = frame.locator('section p').first();
  await target.hover();
  await expect(frame.locator('local-review-layer .hover')).toHaveCount(1);
  await target.click();
  const where = page.getByTestId('preview-cards').getByTestId('form-where');
  await expect(where).toHaveText(`元素 body > main > section > p:nth-of-type(1) "${shortQuote(ENTER)}"`);
  await page.getByTestId('pick-parent').click();
  await expect(where).toHaveText(`元素 body > main > section "${shortQuote(`How it works ${ENTER}`)}"`);
  await page.getByTestId('pick-child').click();
  await expect(where).toHaveText('元素 body > main > section > h2 "How it works"');
  await target.click();
  await expect(frame.locator('local-review-layer [data-picked]')).toHaveCount(1);
  const id = await addComment(page, 'Say what the percentage is');
  await expect(card(page, id).locator('.num')).toHaveText('1');
  await expect.poll(() => markOn(frame, id, 'section p >> nth=0')).toBe(true);
  await expect(frame.locator(`local-review-layer [data-badge="${id}"]`)).toHaveText('1');
  // A draft's number is white on purple, on the page and on its card (src/preview/badges.ts).
  for (const num of [frame.locator(`local-review-layer [data-badge="${id}"]`), card(page, id).locator('.num')]) {
    await expect(num).toHaveCSS('background-color', 'rgb(130, 80, 223)');
    await expect(num).toHaveCSS('color', 'rgb(255, 255, 255)');
  }

  await page.getByRole('button', { name: /提交 review（\d+）/ }).click();
  await page.getByTestId('submit-dialog').getByRole('button', { name: '提交 review' }).click();
  await expect(page.getByText('review 已提交。')).toBeVisible();
  expect(cli(['list'])).toContain(`## ${id} · open · ${PAGE} body > main > section > p:nth-of-type(1) "${shortQuote(ENTER)}"\n`);
  expect(cli(['list'])).toContain(`> 18 |       <p>${ENTER}</p>`);
  // A published comment's number is dark on gold.
  for (const num of [frame.locator(`local-review-layer [data-badge="${id}"]`), card(page, id).locator('.num')]) {
    await expect(num).toHaveCSS('background-color', 'rgb(212, 167, 44)');
    await expect(num).toHaveCSS('color', 'rgb(31, 35, 40)');
  }

  // A click on its card shows it on the page; a click on its badge shows its card.
  await frame.locator('h1').evaluate(() => scrollTo(0, 0));
  await card(page, id).locator('.thead').click();
  await expect(mark(frame, id)).toHaveClass(/flash/);
  await frame.locator(`local-review-layer [data-badge="${id}"]`).click();
  await expect(card(page, id)).toHaveClass(/flash/);
  // The badge is a button with a name, for the keyboard and screen readers.
  await expect(card(page, id)).not.toHaveClass(/flash/);
  const badge = frame.getByRole('button', { name: '评论 1：显示它的卡片' });
  await badge.focus();
  await badge.press('Enter');
  await expect(card(page, id)).toHaveClass(/flash/);
  // The card's number is a button, for the keyboard.
  await expect(mark(frame, id)).not.toHaveClass(/flash/);
  const show = card(page, id).getByRole('button', { name: '在页面上显示评论 1' });
  await show.focus();
  await page.keyboard.press('Enter');
  await expect(mark(frame, id)).toHaveClass(/flash/);
});

test('selected text takes a comment, and is highlighted on the page', async ({ page }) => {
  const frame = await preview(page);
  await page.getByTestId('pick-text').click();
  // Select "splits bills" in the lead paragraph, as a mouse drag would.
  await frame.locator('p.lead').evaluate((p) => {
    const text = p.firstChild as Text;
    const at = text.data.indexOf('splits bills');
    const r = document.createRange();
    r.setStart(text, at);
    r.setEnd(text, at + 'splits bills'.length);
    getSelection()!.removeAllRanges();
    getSelection()!.addRange(r);
    p.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
  });
  await frame.locator('local-review-layer button[data-comment]').click();
  await expect(page.getByTestId('preview-cards').getByTestId('form-where')).toHaveText('文字 "splits bills"');
  const id = await addComment(page, 'Between how many?');
  const box = await mark(frame, id).boundingBox();
  expect(box && box.width > 20 && box.height > 5).toBe(true);
  await expect(mark(frame, id)).toHaveClass(/text/);
  const lead = (await frame.locator('p.lead').boundingBox())!;
  expect(box!.y >= lead.y - 1 && box!.y + box!.height <= lead.y + lead.height + 1).toBe(true);
  const { comments } = await api<{ comments: { id: string; selector: { type: string; exact: string } }[] }>('/api/comments');
  expect(comments.find((c) => c.id === id)?.selector).toMatchObject({ type: 'text-quote', exact: 'splits bills' });
});

test('text selected with the keyboard takes a comment', async ({ page }) => {
  const frame = await preview(page);
  await page.getByTestId('pick-text').click();
  const p = frame.locator('main > section > p').nth(1);
  await expect(p).toHaveText('Rounding is always to the cent.');
  // The keys go to the frame. Chromium's Shift+arrow extends a selection in text that isn't
  // editable, but doesn't start one from a caret: select the "R" of "Rounding", then the keyboard
  // selects the rest.
  const select = async (from: number, to: number, key: string) => {
    await p.evaluate((el, [a, b]) => getSelection()!.setBaseAndExtent(el.firstChild!, a, el.firstChild!, b), [from, to]);
    for (let i = 1; i < 'Rounding'.length; i++) await page.keyboard.press(key);
    await expect.poll(() => p.evaluate(() => getSelection()!.toString())).toBe('Rounding');
  };
  await p.click();
  await select(0, 1, 'Shift+ArrowRight');
  const button = frame.locator('local-review-layer button[data-comment]');
  await expect(button).toHaveCount(1);
  // A selection made empty takes its button away; selecting from the other end brings it back.
  await p.evaluate(() => getSelection()!.collapseToEnd());
  await expect(button).toHaveCount(0);
  await select(8, 7, 'Shift+ArrowLeft');
  await expect(button).toHaveCount(1);
  await button.click();
  await expect(page.getByTestId('preview-cards').getByTestId('form-where')).toHaveText('文字 "Rounding"');
  await expect(button).toHaveCount(0);
  const id = await addComment(page, 'Up or down?');
  await expect(mark(frame, id)).toHaveClass(/text/);
  const { comments } = await api<{ comments: { id: string; selector: { type: string; exact: string } }[] }>('/api/comments');
  expect(comments.find((c) => c.id === id)?.selector).toMatchObject({ type: 'text-quote', exact: 'Rounding' });
  // The tests after this one count the page's comments without it.
  await api(`/api/comments/${id}/delete`, {});
  ids.splice(ids.indexOf(id), 1);
});

test('an element comment follows its element when a sibling is inserted before it', async ({ page }) => {
  const frame = await preview(page);
  const id = ids[0];
  await expect.poll(() => markOn(frame, id, 'section p >> nth=0')).toBe(true);
  writeSite(html.replace('      <p>Enter', '      <p>A new first paragraph.</p>\n      <p>Enter'));
  try {
    await page.locator('body').press('r');
    await expect(frame.locator('section p').first()).toHaveText('A new first paragraph.');
    await expect.poll(() => markOn(frame, id, 'section p >> nth=1')).toBe(true);
    expect(cli(['list'])).toContain(`## ${id} · open · ${PAGE} body > main > section > p:nth-of-type(2) "Enter the bill`);
  } finally {
    writeSite();
  }
});

test("the page's own scripts can be turned off; annotating still works", async ({ page }) => {
  const frame = await preview(page);
  await expect(frame.locator('#js-status')).toHaveText('Scripts ran.');
  await page.getByTestId('page-js').uncheck();
  try {
    await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', /\/nojs\/site\/index\.html$/);
    await expect(frame.locator('#js-status')).toHaveText('Scripts did not run.');
    await expect(mark(frame, ids[0])).toBeVisible();
    await page.getByTestId('pick-element').click();
    await frame.locator('h1').click();
    await expect(page.getByTestId('preview-cards').getByTestId('form-where')).toHaveText('元素 #top > h1 "Tip calculator"');
    await page.getByTestId('preview-cards').getByTestId('comment-form').getByRole('button', { name: '取消' }).click();
    await page.getByTestId('page-js').check();
    await expect(frame.locator('#js-status')).toHaveText('Scripts ran.');
  } finally {
    await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':snapJS')).forEach((k) => localStorage.removeItem(k)));
  }
});

test("a page without its scripts can't get one with them to reach into it", async ({ page }) => {
  // A page that frames a page with a script that writes into its parent: by a relative path to
  // the js mode, and by the js origin itself.
  const FRAMES = 'site/frames.html';
  const child = '<!doctype html><script>try { parent.document.body.dataset.reached = location.href; } catch {}</script>\n';
  const frames = (jsOrigin: string) => `<!doctype html>\n<html><body><h1>Frames</h1>\n<iframe src="../../js/site/child.html"></iframe>\n`
    + `<iframe src="${jsOrigin}/tipcalc/worktree/js/site/child.html"></iframe>\n</body></html>\n`;
  writeFileSync(join(env.repo, 'site/child.html'), child);
  writeFileSync(join(env.repo, FRAMES), frames(previewOrigin));
  const show = async () => {
    await open(page);
    await page.getByRole('button', { name: '快照', exact: true }).click();
    await settled(page);
    await page.locator(`aside [data-path="${FRAMES}"]`).click();
    await expect(page.frameLocator('[data-testid=preview-frame]').locator('h1')).toHaveText('Frames');
  };
  const top = page.frameLocator('[data-testid=preview-frame]').locator('body');
  try {
    // With scripts, a page of the same origin does reach in: the test can see it.
    await show();
    await expect(top).toHaveAttribute('data-reached', /\/js\/site\/child\.html$/);
    // Without them, neither frame does.
    await page.getByTestId('page-js').uncheck();
    await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', /\/nojs\/site\/frames\.html$/);
    await expect(page.frameLocator('[data-testid=preview-frame]').locator('h1')).toHaveText('Frames');
    const kids = () => page.frames().filter((f) => f.parentFrame()?.url().includes('/nojs/site/frames.html'));
    await expect.poll(() => kids().length).toBe(2);
    for (const f of kids()) await f.waitForLoadState();
    await page.waitForTimeout(300);
    await expect(top).not.toHaveAttribute('data-reached');
  } finally {
    rmSync(join(env.repo, FRAMES), { force: true });
    rmSync(join(env.repo, 'site/child.html'), { force: true });
    await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':snapJS')).forEach((k) => localStorage.removeItem(k)));
  }
});

test('marks follow a box that scrolls, and keep flashing', async ({ page }) => {
  const frame = await preview(page);
  const id = ids[0];
  await expect.poll(() => markOn(frame, id, 'main > section p >> nth=0')).toBe(true);
  // The section becomes a box that scrolls its own content.
  await frame.locator('main > section').evaluate((s: HTMLElement) => {
    s.style.height = '60px';
    s.style.overflow = 'auto';
  });
  await expect.poll(() => markOn(frame, id, 'main > section p >> nth=0')).toBe(true);
  await card(page, id).locator('.thead').click();
  await expect(mark(frame, id)).toHaveClass(/flash/);
  const before = (await frame.locator('main > section p').first().boundingBox())!;
  await frame.locator('main > section').evaluate((s) => s.scrollBy(0, 30));
  await expect.poll(async () => (await frame.locator('main > section p').first().boundingBox())!.y).toBeLessThan(before.y - 20);
  await expect.poll(() => markOn(frame, id, 'main > section p >> nth=0')).toBe(true);
  await expect(mark(frame, id)).toHaveClass(/flash/);
});

test('the source view shows the same threads, an element under its lines', async ({ page }) => {
  await preview(page);
  const cards = page.getByTestId('preview-cards').locator('[data-card]');
  await expect(cards).toHaveCount(2);
  const inPreview = (await cards.evaluateAll((els) => els.map((e) => e.getAttribute('data-card')))).sort();
  await page.getByTestId('render-toggle').getByRole('button', { name: '源码' }).click();
  const threads = page.getByTestId('snap-file').getByTestId('thread');
  await expect(threads).toHaveCount(2);
  expect((await threads.evaluateAll((els) => els.map((e) => e.getAttribute('data-id')))).sort()).toEqual(inPreview);
  const line = html.split('\n').findIndex((l) => l.includes(ENTER)) + 1;
  const under = page.locator(`[data-testid=viewer] tr.ln[data-line="${line}"] + tr.thread-row [data-id="${ids[0]}"]`);
  await expect(under.locator('.loc')).toHaveText(`body > main > section > p:nth-of-type(1) "${shortQuote(ENTER)}"`);
  await page.getByTestId('render-toggle').getByRole('button', { name: '渲染' }).click();
  await expect(cards).toHaveCount(2);
});

test('a link to another file of the tree opens that file, whatever its kind', async ({ page }) => {
  const frame = await preview(page);
  const link = async (href: string) => {
    await frame.locator('body').evaluate((b, h) => {
      const a = document.createElement('a');
      a.href = h;
      a.id = 'lr-link';
      a.textContent = 'link';
      b.prepend(a);
    }, href);
    await frame.locator('#lr-link').click();
  };
  const file = page.getByTestId('snap-file');
  await link('notes.txt');
  await expect(file).toHaveAttribute('data-path', 'site/notes.txt');
  await expect(page.getByTestId('viewer')).toContainText('Notes on the tip calculator.');
  await expect(page.getByTestId('preview-frame')).toHaveCount(0);

  await page.locator(`aside [data-path="${PAGE}"]`).click();
  await expect(frame.locator('h1')).toHaveText('Tip calculator');
  await link('img/logo.png');
  await expect(file).toHaveAttribute('data-path', 'site/img/logo.png');

  // A file the tree doesn't have: the page stays, and says so.
  await page.locator(`aside [data-path="${PAGE}"]`).click();
  await expect(frame.locator('h1')).toHaveText('Tip calculator');
  await link('missing.txt');
  await expect(page.getByTestId('preview-nofile')).toContainText('site/missing.txt');
  await expect(file).toHaveAttribute('data-path', PAGE);
  await expect(frame.locator('h1')).toHaveText('Tip calculator');
});

test('an older revision is a read-only preview', async ({ page }) => {
  // A commit with the site that no branch points to: the repo's refs stay as they are.
  const index = join(env.repo, '.git', 'lr-e2e-index');
  const genv = { ...process.env, GIT_INDEX_FILE: index };
  const git = (...args: string[]) => execFileSync('git', args, { cwd: env.repo, env: genv, encoding: 'utf8' }).trim();
  git('read-tree', 'HEAD');
  git('add', 'site');
  const commit = git('commit-tree', git('write-tree'), '-p', 'HEAD', '-m', 'site');
  rmSync(index, { force: true });
  await open(page);
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.getByTestId('snap-rev').fill(commit);
  await page.getByTestId('snap-rev').press('Enter');
  await page.locator(`aside [data-path="${PAGE}"]`).click();
  await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', new RegExp(`/${commit}/js/site/index\\.html$`));
  const frame = page.frameLocator('[data-testid=preview-frame]');
  await expect(frame.locator('h1')).toHaveCSS('color', 'rgb(0, 100, 0)');
  await expect(page.getByTestId('preview-readonly')).toBeVisible();
  await expect(page.getByTestId('pick-element')).toHaveCount(0);
  // The working tree's comments show on the same content.
  await expect(mark(frame, ids[0])).toBeVisible();
});

test('repeated text with the same surroundings is told apart by where it is', async ({ page }) => {
  // "five" four times; the second and third have the same 32 characters on either side.
  const X = 'one two three four five six seven eight nine ten ';
  const TWICE = 'site/twice.html';
  const head = '<!doctype html>\n<html><body><p id="rep">';
  writeFileSync(join(env.repo, TWICE), `${head}${X.repeat(4)}</p></body></html>\n`);
  try {
    await open(page);
    await page.getByRole('button', { name: '快照', exact: true }).click();
    await page.locator(`aside [data-path="${TWICE}"]`).click();
    const frame = page.frameLocator('[data-testid=preview-frame]');
    await expect(frame.locator('#rep')).toBeVisible();
    await page.getByTestId('pick-text').click();
    const third = 2 * X.length + X.indexOf('five');
    await frame.locator('#rep').evaluate((p, at) => {
      const r = document.createRange();
      r.setStart(p.firstChild!, at);
      r.setEnd(p.firstChild!, at + 4);
      getSelection()!.removeAllRanges();
      getSelection()!.addRange(r);
      p.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
    }, third);
    await frame.locator('local-review-layer button[data-comment]').click();
    const id = await addComment(page, 'Which five?');
    // Stored at the third, in the source.
    const { comments } = await api<{ comments: { id: string; selector: { exact: string; position: number } }[] }>('/api/comments');
    expect(comments.find((c) => c.id === id)?.selector).toMatchObject({ exact: 'five', position: head.length + third });
    // And drawn on the third.
    const want = await frame.locator('#rep').evaluate((p, at) => {
      const r = document.createRange();
      r.setStart(p.firstChild!, at);
      r.setEnd(p.firstChild!, at + 4);
      const b = r.getClientRects()[0];
      return { x: b.x, y: b.y };
    }, third);
    const f = (await page.getByTestId('preview-frame').boundingBox())!;
    await expect.poll(async () => {
      const b = await mark(frame, id).boundingBox();
      return !!b && Math.abs(b.x - (f.x + want.x)) < 2 && Math.abs(b.y - (f.y + want.y)) < 2;
    }).toBe(true);
  } finally {
    rmSync(join(env.repo, TWICE), { force: true });
  }
});

test('elements inside custom and odd tags take comments, which are drawn on them', async ({ page }) => {
  // A custom element with an underscore is named in the path; a tag that isn't a CSS identifier
  // (a:b) is * at its place among its parent's elements.
  const ODD = 'site/odd.html';
  writeFileSync(join(env.repo, ODD), '<!doctype html>\n<html><body>\n<h1>Odd tags</h1>\n'
    + '<my_widget-box><p>Hello from the widget.</p></my_widget-box>\n<a:b><p>Hello from a:b.</p></a:b>\n</body></html>\n');
  try {
    await open(page);
    await page.getByRole('button', { name: '快照', exact: true }).click();
    await page.locator(`aside [data-path="${ODD}"]`).click();
    const frame = page.frameLocator('[data-testid=preview-frame]');
    await expect(frame.locator('h1')).toHaveText('Odd tags');
    await page.getByTestId('pick-element').click();
    const where = page.getByTestId('preview-cards').getByTestId('form-where');
    for (const [target, css, text] of [
      ['p >> nth=0', 'body > my_widget-box > p', 'Hello from the widget.'],
      ['p >> nth=1', 'body > *:nth-child(3) > p', 'Hello from a:b.'],
    ]) {
      await frame.locator(target).click();
      await expect(where).toHaveText(`元素 ${css} "${text}"`);
      const id = await addComment(page, `About ${text}`);
      await expect.poll(() => markOn(frame, id, target)).toBe(true);
      const { comments } = await api<{ comments: { id: string; selector: { css: string } }[] }>('/api/comments');
      expect(comments.find((c) => c.id === id)?.selector).toMatchObject({ type: 'html-element', css });
    }
  } finally {
    rmSync(join(env.repo, ODD), { force: true });
  }
});

test('the preview origin serves files only, and cannot use the review API', async ({ page }) => {
  const frame = await preview(page);
  for (const p of ['/api/meta', '/api/comments', '/w/tipcalc/api/meta', '/tipcalc/api/comments', '/tipcalc/worktree/js/api/comments']) {
    expect((await fetch(previewOrigin + p)).status, p).toBe(404);
  }
  // The main server sends no CORS headers, not even to a preflight.
  const pre = await fetch(`${env.url}/w/tipcalc/api/comments`, { method: 'OPTIONS', headers: {
    Origin: previewOrigin, 'Access-Control-Request-Method': 'POST', 'Access-Control-Request-Headers': 'x-local-review' } });
  expect([...pre.headers.keys()].filter((k) => k.startsWith('access-control-'))).toEqual([]);
  const got = await fetch(`${env.url}/w/tipcalc/api/comments`, { headers: { Origin: previewOrigin } });
  expect([...got.headers.keys()].filter((k) => k.startsWith('access-control-'))).toEqual([]);
  // From the page: a post with the header fails (no preflight answer), and so does reading.
  const before = (await api<{ comments: unknown[] }>('/api/comments')).comments.length;
  const tries = await frame.locator('body').evaluate(async (_, url) => {
    const out: string[] = [];
    for (const init of [
      { method: 'POST', headers: { 'X-Local-Review': '1', 'Content-Type': 'application/json' }, body: '{"body": "from the page"}' },
      { headers: { 'X-Local-Review': '1' } },
      {},
    ] as RequestInit[]) {
      try {
        await (await fetch(`${url}/w/tipcalc/api/comments`, init)).json();
        out.push('ok');
      } catch {
        out.push('failed');
      }
    }
    return out;
  }, env.url);
  expect(tries).toEqual(['failed', 'failed', 'failed']);
  expect((await api<{ comments: unknown[] }>('/api/comments')).comments.length).toBe(before);
});

test('the preview server refuses paths that leave the worktree', async () => {
  const outside = join(env.repo, '..', 'outside-secret.txt');
  writeFileSync(outside, 'secret\n');
  execFileSync('ln', ['-s', outside, join(env.repo, 'site', 'leak.txt')]);
  try {
    const { hostname, port } = new URL(previewOrigin);
    // node's http sends the path as it is: no client-side clean-up of "..".
    const raw = (path: string) => new Promise<{ status: number; body: string }>((ok, fail) => {
      const req = request({ host: hostname, port, path, method: 'GET' }, (res) => {
        let body = '';
        res.on('data', (d) => (body += d));
        res.on('end', () => ok({ status: res.statusCode!, body }));
      });
      req.on('error', fail);
      req.end();
    });
    expect((await raw('/tipcalc/worktree/js/site/index.html')).status).toBe(200);
    for (const p of ['/tipcalc/worktree/js/../../../../etc/passwd', '/tipcalc/worktree/js/site/../../outside-secret.txt',
      '/tipcalc/worktree/js/%2e%2e/outside-secret.txt', '/tipcalc/worktree/js/..%2foutside-secret.txt',
      '/tipcalc/worktree/js/site/leak.txt', '/tipcalc/worktree/js/.git/config', `/tipcalc/${env.main}/js/../../etc/passwd`]) {
      const r = await raw(p);
      expect(r.status, p).toBe(404);
      expect(r.body).not.toContain('secret');
    }
    expect(readFileSync(outside, 'utf8')).toBe('secret\n');
  } finally {
    rmSync(join(env.repo, 'site', 'leak.txt'), { force: true });
    rmSync(outside, { force: true });
  }
});

test('a picked element is saved on the element the page showed, or refused when the file lacks it', async ({ page }) => {
  // The page's script puts a paragraph first in the section, so the paths the page shows are not
  // the source's. The last paragraph's text is long, with whitespace JS's \s and Go read apart.
  const MOVING = 'site/moving.html';
  const LONG = `Long\u00a0text\u0085that\ufeffwraps ${'and goes on '.repeat(10)}`;
  const moving = (extra = '') => '<!doctype html>\n<html><head><meta charset="utf-8"></head><body><main>\n<h1>Moving</h1>\n<section>\n'
    + `${extra}<p>Keep the receipt.</p>\n<p>Tip what you like.</p>\n<p>${LONG}</p>\n</section>\n</main>\n`
    + "<script>document.querySelector('main > section').prepend(Object.assign(document.createElement('p'), "
    + "{ textContent: 'Added by the page script.' }));</script>\n</body></html>\n";
  writeFileSync(join(env.repo, MOVING), moving());
  const frame = page.frameLocator('[data-testid=preview-frame]');
  const paras = frame.locator('main > section > p');
  const form = page.getByTestId('preview-cards').getByTestId('comment-form');
  const stored = async (id: string) => {
    const { comments } = await api<{ comments: { id: string; selector: { css: string; text: string } }[] }>('/api/comments');
    return comments.find((c) => c.id === id)?.selector;
  };
  try {
    await open(page);
    await page.getByRole('button', { name: '快照', exact: true }).click();
    await settled(page);
    await page.locator(`aside [data-path="${MOVING}"]`).click();
    await expect(paras.first()).toHaveText('Added by the page script.');
    await page.getByTestId('pick-element').click();

    // With the page's scripts: "Keep the receipt." is the second paragraph on the page, the
    // first in the file.
    await paras.nth(1).click();
    await expect(form.getByTestId('form-where')).toHaveText('元素 body > main > section > p:nth-of-type(2) "Keep the receipt."');
    const keep = await addComment(page, 'Which receipt?');
    expect(await stored(keep)).toMatchObject({ css: 'body > main > section > p:nth-of-type(1)', text: 'Keep the receipt.' });

    // The paragraph the script made isn't in the file: refused, not put on what its path leads to.
    await paras.first().click();
    await form.locator('textarea').fill('Where does this come from?');
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    await expect(form.locator('.err')).toContainText('not in the file as written');
    await expect(form.locator('.err')).toContainText('page JS off');
    await form.getByRole('button', { name: '取消' }).click();
    expect(cli(['list'])).not.toContain('Where does this come from?');

    // Without the page's scripts, a pick always matches the file, long text and odd spaces too.
    await page.getByTestId('page-js').uncheck();
    await expect(page.getByTestId('preview-frame')).toHaveAttribute('src', /\/nojs\/site\/moving\.html$/);
    await expect(paras.first()).toHaveText('Keep the receipt.');
    await expect(page.getByTestId('pick-element')).toHaveClass(/\bon\b/);
    await paras.nth(2).click();
    const long = await addComment(page, 'Too long');
    expect(await stored(long)).toMatchObject({ css: 'body > main > section > p:nth-of-type(3)' });
    expect((await stored(long))!.text).toMatch(/^Long text that\ufeffwraps and goes on /);

    // The file changes while the form is open: the comment goes where the picked paragraph is now.
    await paras.nth(1).click();
    await expect(form.getByTestId('form-where')).toHaveText('元素 body > main > section > p:nth-of-type(2) "Tip what you like."');
    writeFileSync(join(env.repo, MOVING), moving('<p>A new first paragraph.</p>\n'));
    const tip = await addComment(page, 'How much?');
    expect(await stored(tip)).toMatchObject({ css: 'body > main > section > p:nth-of-type(3)', text: 'Tip what you like.' });
  } finally {
    rmSync(join(env.repo, MOVING), { force: true });
    await page.evaluate(() => Object.keys(localStorage).filter((k) => k.endsWith(':snapJS')).forEach((k) => localStorage.removeItem(k)));
  }
});
