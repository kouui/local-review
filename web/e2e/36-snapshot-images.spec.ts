// Images in the Snapshot view: PNG, JPG, GIF, WebP, ICO, BMP and SVG files are shown as images,
// loaded from the preview server's origin without scripts, in the working tree and at a commit,
// and with "Ignored files" on. An image fits the width (never enlarged) and a click shows it at its
// actual size; its pixel size and file size are shown. One the preview serves (up to 64 MB) shows
// even when it is too big for the text view; a bigger one, or one that doesn't load, is a notice.
// An SVG is shown rendered or as source, and its scripts never run; a chat reference to one of its
// lines shows the source. Shown as an image, the threads on its lines are listed above it, each
// with a way to its lines in the source.
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync, statSync, truncateSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { randomBytes } from 'node:crypto';
import { deflateSync } from 'node:zlib';
import { expect, test, type Page } from '@playwright/test';
import type { Meta } from '../src/lib/types';
import { api, dropComments, env, open, openFile, snapshotView } from './helpers';

const DIR = 'img36';
const IGNORED = 'shot36.png';
const EXCLUDE = join(env.repo, '.git/info/exclude');
let excludeBefore = '';

// --- Images made here: PNGs (and an ICO, a BMP) by hand, JPG and WebP by the browser's canvas.

const crcTable = Array.from({ length: 256 }, (_, n) => {
  let c = n;
  for (let k = 0; k < 8; k++) c = c & 1 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
  return c >>> 0;
});
function crc32(b: Buffer): number {
  let c = 0xffffffff;
  for (const x of b) c = crcTable[(c ^ x) & 0xff] ^ (c >>> 8);
  return (c ^ 0xffffffff) >>> 0;
}
function chunk(type: string, data: Buffer): Buffer {
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length);
  const body = Buffer.concat([Buffer.from(type, 'latin1'), data]);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(crc32(body));
  return Buffer.concat([len, body, crc]);
}
/** An RGBA PNG: the left half opaque red, the right half transparent; noise makes it big. */
function png(w: number, h: number, noise = false): Buffer {
  const row = w * 4 + 1;
  const raw = noise ? randomBytes(row * h) : Buffer.alloc(row * h);
  for (let y = 0; y < h; y++) {
    raw[y * row] = 0;
    if (!noise) for (let x = 0; x < w / 2; x++) raw.set([220, 30, 30, 255], y * row + 1 + x * 4);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(w, 0);
  ihdr.writeUInt32BE(h, 4);
  ihdr.set([8, 6, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a]), chunk('IHDR', ihdr),
    chunk('IDAT', deflateSync(raw)), chunk('IEND', Buffer.alloc(0))]);
}
/** A 24-bit BMP, all blue. */
function bmp(w: number, h: number): Buffer {
  const stride = Math.ceil((w * 3) / 4) * 4;
  const b = Buffer.alloc(54 + stride * h);
  b.write('BM', 0, 'latin1');
  b.writeUInt32LE(b.length, 2);
  b.writeUInt32LE(54, 10);
  b.writeUInt32LE(40, 14);
  b.writeInt32LE(w, 18);
  b.writeInt32LE(h, 22);
  b.writeUInt16LE(1, 26);
  b.writeUInt16LE(24, 28);
  b.writeUInt32LE(stride * h, 34);
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) b[54 + y * stride + x * 3] = 255;
  return b;
}
/** An ICO with one PNG in it. */
function ico(size: number): Buffer {
  const data = png(size, size);
  const head = Buffer.alloc(22);
  head.writeUInt16LE(1, 2);
  head.writeUInt16LE(1, 4);
  head.set([size, size, 0, 0], 6);
  head.writeUInt16LE(1, 10);
  head.writeUInt16LE(32, 12);
  head.writeUInt32LE(data.length, 14);
  head.writeUInt32LE(22, 18);
  return Buffer.concat([head, data]);
}
const GIF = Buffer.from('R0lGODlhAQABAIAAAP///wAAACH5BAEAAAAALAAAAAABAAEAAAICRAEAOw==', 'base64');
/** An SVG whose script, if it ever ran, would leave its marks: on itself, the UI's title, a message. */
const SVG = '<svg xmlns="http://www.w3.org/2000/svg" width="120" height="80">\n'
  + '<script>document.documentElement.setAttribute("data-ran", "1");\n'
  + 'try { parent.postMessage("svg36-ran", "*"); } catch (e) {}\n'
  + 'try { top.document.title = "svg36-ran"; } catch (e) {}</script>\n'
  + '<rect width="60" height="80" fill="green"/>\n</svg>\n';

/** The formats shown, with the size each is. */
const formats: Record<string, [number, number]> = {
  'pic.png': [30, 20], 'photo.jpg': [64, 48], 'anim.gif': [1, 1], 'pic.webp': [50, 40], 'logo.svg': [120, 80],
  'icon.ico': [16, 16], 'bitmap.BMP': [3, 2],
};
const at = (p: string) => join(env.repo, DIR, p);
let commit = '';

test.beforeAll(async ({ browser }) => {
  const page = await browser.newPage();
  const encoded = await page.evaluate(() => {
    const c = document.createElement('canvas');
    const draw = (w: number, h: number) => {
      c.width = w;
      c.height = h;
      const g = c.getContext('2d')!;
      g.fillStyle = '#3366cc';
      g.fillRect(0, 0, w, h);
      g.fillStyle = '#ffcc00';
      g.fillRect(0, 0, w / 2, h / 2);
    };
    draw(64, 48);
    const jpg = c.toDataURL('image/jpeg');
    draw(50, 40);
    return { jpg, webp: c.toDataURL('image/webp') };
  });
  await page.close();
  const fromURL = (u: string, type: string) => {
    expect(u.startsWith(`data:${type};base64,`), type).toBe(true);
    return Buffer.from(u.slice(u.indexOf(',') + 1), 'base64');
  };
  mkdirSync(join(env.repo, DIR), { recursive: true });
  writeFileSync(at('pic.png'), png(30, 20));
  writeFileSync(at('photo.jpg'), fromURL(encoded.jpg, 'image/jpeg'));
  writeFileSync(at('anim.gif'), GIF);
  writeFileSync(at('pic.webp'), fromURL(encoded.webp, 'image/webp'));
  writeFileSync(at('logo.svg'), SVG);
  writeFileSync(at('icon.ico'), ico(16));
  writeFileSync(at('bitmap.BMP'), bmp(3, 2));
  writeFileSync(at('wide.png'), png(1600, 40));
  writeFileSync(at('big.png'), png(1200, 700, true));
  writeFileSync(at('broken.png'), Buffer.from('\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR damaged', 'latin1'));
  // Bigger than the preview serves: a sparse file, nothing written.
  writeFileSync(at('huge.png'), '');
  truncateSync(at('huge.png'), 64 * 1024 * 1024 + 1);

  // hist.png: 40 wide in a commit that no branch points to (the repo's refs stay as they are), 80
  // in the working tree.
  writeFileSync(at('hist.png'), png(40, 20));
  const index = join(env.repo, '.git', 'lr-e2e36-index');
  const genv = { ...process.env, GIT_INDEX_FILE: index };
  const git = (...args: string[]) => execFileSync('git', args, { cwd: env.repo, env: genv, encoding: 'utf8' }).trim();
  git('read-tree', 'HEAD');
  git('add', `${DIR}/hist.png`);
  commit = git('commit-tree', git('write-tree'), '-p', 'HEAD', '-m', 'hist');
  rmSync(index, { force: true });
  writeFileSync(at('hist.png'), png(80, 20));

  excludeBefore = readFileSync(EXCLUDE, 'utf8');
  writeFileSync(EXCLUDE, `${excludeBefore}\n# 36-snapshot-images\n${IGNORED}\n`);
  writeFileSync(join(env.repo, IGNORED), png(24, 12));
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, IGNORED), { force: true });
  writeFileSync(EXCLUDE, excludeBefore);
});

const image = (page: Page) => page.getByTestId('snap-image');
const naturalSize = (page: Page) => image(page).evaluate((i: HTMLImageElement) => [i.naturalWidth, i.naturalHeight]);
const shownWidth = async (page: Page) => (await image(page).boundingBox())!.width;
/** The file size as the header shows it (SnapshotPane's size). */
function sizeText(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${Math.round(n / 102.4) / 10} KB`;
  return `${Math.round(n / 104857.6) / 10} MB`;
}

async function openImage(page: Page, name: string, size: [number, number]) {
  await openFile(page, `${DIR}/${name}`);
  await expect.poll(() => naturalSize(page), name).toEqual(size);
  await expect(page.getByTestId('snap-notice')).toHaveCount(0);
  await expect(page.getByTestId('image-size')).toHaveText(`${size[0]} × ${size[1]} 像素`);
}

test('each image format is shown as an image, from the preview without scripts', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  const meta = await api<Meta>('/api/meta');
  for (const [name, size] of Object.entries(formats)) {
    await openImage(page, name, size);
    await expect(image(page)).toHaveAttribute('src', `${meta.preview_nojs}/tipcalc/worktree/nojs/${DIR}/${name}?v=${
      encodeURIComponent((await api<{ hash: string }>(`/api/file?path=${DIR}/${name}`)).hash)}`);
    await expect(page.getByTestId('snap-file').locator('.fhead')).toContainText(sizeText(statSync(at(name)).size));
    await expect(page.getByTestId('viewer')).toHaveCount(0);
  }
});

test('an image fits the width, never enlarged, and a click shows its actual size', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await openImage(page, 'wide.png', [1600, 40]);
  const stage = page.locator('.stage');
  const room = await stage.evaluate((e) => e.clientWidth - 32);
  expect(room).toBeLessThan(1600);
  await expect(image(page)).toHaveAttribute('data-fit', '1');
  expect(Math.round(await shownWidth(page))).toBe(room);
  await expect(page.getByTestId('image-mode')).toHaveText('适应宽度 · 点击查看原始尺寸');
  // A checkerboard behind it, for what is transparent (its right half).
  expect(await page.locator('.frame').evaluate((e) => getComputedStyle(e).backgroundImage)).toContain('conic-gradient');

  await image(page).click();
  await expect(image(page)).toHaveAttribute('data-fit', '0');
  expect(await shownWidth(page)).toBe(1600);
  await expect(page.getByTestId('image-mode')).toHaveText('原始尺寸 · 点击适应宽度');
  expect(await stage.evaluate((e) => e.scrollWidth > e.clientWidth)).toBe(true);
  await image(page).click();
  await expect(image(page)).toHaveAttribute('data-fit', '1');
  expect(Math.round(await shownWidth(page))).toBe(room);

  // A small image is at its own size, in the middle, either way.
  await openImage(page, 'pic.png', [30, 20]);
  await expect(page.getByTestId('image-mode')).toHaveCount(0);
  expect(await shownWidth(page)).toBe(30);
  const centred = async () => {
    const s = (await stage.boundingBox())!;
    const i = (await image(page).boundingBox())!;
    return Math.abs(i.x + i.width / 2 - (s.x + s.width / 2)) < 2;
  };
  expect(await centred()).toBe(true);
  await image(page).click();
  expect(await shownWidth(page)).toBe(30);
  expect(await centred()).toBe(true);
});

test('an image of a commit is that commit\'s', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await openImage(page, 'hist.png', [80, 20]);
  const rev = page.getByTestId('snap-rev');
  await rev.fill(commit);
  await rev.press('Enter');
  await expect(page.getByTestId('snap-meta')).toContainText(commit.slice(0, 8));
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', `${DIR}/hist.png`);
  await expect.poll(() => naturalSize(page)).toEqual([40, 20]);
  await expect(image(page)).toHaveAttribute('src', new RegExp(`/tipcalc/${commit}/nojs/${DIR}/hist\\.png\\?`));
  await page.getByTestId('snap-working').click();
  await expect.poll(() => naturalSize(page)).toEqual([80, 20]);
});

test('a big image shows and takes comments; a bigger one or a damaged one is a notice', async ({ page }) => {
  const ids: string[] = [];
  try {
    await open(page);
    await snapshotView(page);
    // Too big for the text view (no hash), still served by the preview.
    const big = statSync(at('big.png')).size;
    expect(big).toBeGreaterThan(2 << 20);
    expect(await api(`/api/file?path=${DIR}/big.png`)).toMatchObject({ too_large: true, hash: '' });
    await openImage(page, 'big.png', [1200, 700]);
    await expect(page.getByTestId('snap-file').locator('.fhead')).toContainText(sizeText(big));
    // Its whole-file comment shows above it.
    await page.getByTestId('snap-file').locator('[data-act=file-comment]').click();
    const form = page.getByTestId('snap-file').getByTestId('comment-form');
    await expect(form.getByTestId('form-where')).toHaveText('整个文件');
    await form.locator('textarea').fill('Compress this one');
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    const thread = page.getByTestId('file-threads').getByTestId('thread');
    await expect(thread).toContainText('Compress this one');
    ids.push((await thread.getAttribute('data-id'))!);
    await expect(image(page)).toBeVisible();
    await page.reload();
    await expect(page.getByTestId('file-threads').getByTestId('thread')).toContainText('Compress this one');
    await expect.poll(() => naturalSize(page)).toEqual([1200, 700]);

    // Over what the preview serves: said so, nothing loaded.
    await openFile(page, `${DIR}/huge.png`);
    await expect(page.getByTestId('snap-notice')).toHaveText('文件太大（64 MB），超过 64 MB 的显示上限。');
    await expect(image(page)).toHaveCount(0);

    // A damaged image: a notice instead of a broken icon.
    await openFile(page, `${DIR}/broken.png`);
    await expect(page.getByTestId('snap-notice')).toHaveText('图片无法显示：文件可能已损坏，或者浏览器不支持这种格式。');
    await expect(image(page)).toHaveCount(0);
    await expect(page.getByTestId('render-toggle')).toHaveCount(0);
  } finally {
    await dropComments(ids);
  }
});

test('an SVG is rendered by default or shown as source, and its script never runs', async ({ page }) => {
  await page.addInitScript(() => {
    const w = window as unknown as { svgMessages: string[] };
    w.svgMessages = [];
    addEventListener('message', (e) => w.svgMessages.push(String(e.data)));
  });
  await open(page);
  await snapshotView(page);
  const title = await page.title();
  await openImage(page, 'logo.svg', [120, 80]);
  const toggle = page.getByTestId('render-toggle');
  await expect(toggle.getByRole('button', { name: '渲染' })).toHaveClass(/on/);
  // Rendered, its script did nothing.
  await page.waitForTimeout(300);
  expect(await page.title()).toBe(title);
  expect(await page.evaluate(() => (window as unknown as { svgMessages: string[] }).svgMessages)).not.toContain('svg36-ran');

  // As source: the highlighted text, and the editor in the working tree.
  await toggle.getByRole('button', { name: '源码' }).click();
  await expect(image(page)).toHaveCount(0);
  const viewer = page.getByTestId('viewer');
  await expect(viewer.locator('tr.ln')).toHaveCount(SVG.split('\n').length - 1);
  await expect(viewer.locator('tr.ln[data-line="1"] .hljs-tag').first()).toBeVisible();
  await expect(page.getByTestId('snap-file').locator('[data-act=edit]')).toBeEnabled();
  await toggle.getByRole('button', { name: '渲染' }).click();
  await expect.poll(() => naturalSize(page)).toEqual([120, 80]);
  expect(await page.title()).toBe(title);

  // Opened by itself from the origin the viewer uses, the script is refused there too; the same
  // file with the page's scripts allowed runs it (so the script would run if anything let it).
  const meta = await api<Meta>('/api/meta');
  const svgDoc = await page.context().newPage();
  await svgDoc.goto(`${meta.preview_nojs}/tipcalc/worktree/nojs/${DIR}/logo.svg`);
  await svgDoc.waitForTimeout(200);
  expect(await svgDoc.evaluate(() => document.documentElement.getAttribute('data-ran'))).toBeNull();
  await svgDoc.goto(`${meta.preview}/tipcalc/worktree/js/${DIR}/logo.svg`);
  await expect.poll(() => svgDoc.evaluate(() => document.documentElement.getAttribute('data-ran'))).toBe('1');
  await svgDoc.close();
});

test('a chat reference to a line of a rendered SVG shows its source and lights the line up', async ({ page }) => {
  const line = SVG.split('\n').findIndex((l) => l.startsWith('<rect')) + 1;
  await api('/api/chat', {
    body: 'This rect in the SVG',
    ref: { target: { path: `${DIR}/logo.svg`, rev: 'worktree', side: null }, selector: { type: 'lines', line } },
  });
  await open(page);
  await snapshotView(page);
  await openImage(page, 'logo.svg', [120, 80]);
  const toggle = page.getByTestId('render-toggle');
  await expect(toggle.getByRole('button', { name: '渲染' })).toHaveClass(/on/);
  try {
    await page.locator('body').press('c');
    const msg = page.getByTestId('chat').getByTestId('chat-msg').filter({ hasText: 'This rect in the SVG' });
    await msg.locator('.ref-chip').click();
    // Quickly: the line is lit for only 2 s, and a jump that never finds its row waits 30 s.
    await expect(page.locator(`[data-testid=viewer] tr.ln[data-line="${line}"]`)).toHaveClass(/\bsel\b/, { timeout: 3000 });
    await expect(toggle.getByRole('button', { name: '源码' })).toHaveClass(/on/);
    await expect(image(page)).toHaveCount(0);
    await expect(page.locator('.banner')).toHaveCount(0);
  } finally {
    await page.getByTestId('render-toggle').getByRole('button', { name: '渲染' }).click();
  }
});

test('an SVG shown as an image shows the threads on its lines, each a way to its line in the source', async ({ page }) => {
  const path = `${DIR}/logo.svg`;
  const rect = SVG.split('\n').findIndex((l) => l.startsWith('<rect')) + 1;
  const add = async (body: string, selector: object) =>
    (await api<{ id: string }>('/api/comments', { body, target: { path, rev: 'worktree', side: null }, selector })).id;
  const ids: string[] = [];
  const toggle = page.getByTestId('render-toggle');
  const threads = page.getByTestId('file-threads').getByTestId('thread');
  const thread = (body: string) => threads.filter({ hasText: body });
  const lit = (n: number) => page.locator(`[data-testid=viewer] tr.ln[data-line="${n}"]`);
  const refresh = async () => {
    await page.locator('header').getByRole('button', { name: '刷新', exact: true }).click();
    await expect(page.getByTestId('file-changed')).toHaveCount(0);
  };
  try {
    ids.push(await add('Whole SVG', { type: 'file' }));
    ids.push(await add('Green rect', { type: 'lines', line: rect }));
    ids.push(await add('Drop the script', { type: 'lines', start_line: 2, line: 4 }));
    await api('/api/submit', { summary: '' });
    await open(page);
    await snapshotView(page);
    await openImage(page, 'logo.svg', [120, 80]);
    await expect(toggle.getByRole('button', { name: '渲染' })).toHaveClass(/on/);

    // Shown as an image: the whole-file thread, then the line threads in the order of the file,
    // each with its line (or range); only those on lines have a way there.
    await expect(threads).toHaveCount(3);
    await expect(threads.nth(0)).toContainText('Whole SVG');
    await expect(threads.nth(1)).toContainText('Drop the script');
    await expect(threads.nth(2)).toContainText('Green rect');
    await expect(thread('Whole SVG').locator('.loc')).toHaveText(`${path}（整个文件）`);
    await expect(thread('Drop the script').locator('.loc')).toHaveText(`${path}:2–4`);
    await expect(thread('Green rect').locator('.loc')).toHaveText(`${path}:${rect}`);
    await expect(thread('Whole SVG').locator('[data-act=goto-line]')).toHaveCount(0);
    await expect(thread('Green rect').locator('[data-act=goto-line]')).toHaveText('在源码中查看');
    await expect(thread('Drop the script').locator('[data-act=goto-line]')).toHaveAttribute('title', '切换到源码，定位到第 2–4 行');
    await expect(image(page)).toBeVisible();

    // A thread there is a thread as anywhere: a reply goes to it.
    await thread('Green rect').locator('textarea').fill('Or blue?');
    await thread('Green rect').getByRole('button', { name: '回复' }).click();
    await expect(thread('Green rect').getByTestId('msg')).toHaveCount(2);
    await expect(thread('Green rect').getByTestId('msg').nth(1)).toContainText('Or blue?');

    // Going to its line shows the source and lights the line up, as a chat reference does; the
    // thread is under its line there, and the whole-file one still above.
    await thread('Green rect').locator('[data-act=goto-line]').click();
    await expect(lit(rect)).toHaveClass(/\bsel\b/, { timeout: 3000 });
    await expect(toggle.getByRole('button', { name: '源码' })).toHaveClass(/on/);
    await expect(image(page)).toHaveCount(0);
    await expect(page.locator(`[data-testid=viewer] tr.ln[data-line="${rect}"] + tr.thread-row`)).toContainText('Green rect');
    await expect(threads).toHaveCount(1);
    await expect(threads).toContainText('Whole SVG');
    await expect(page.locator('.banner')).toHaveCount(0);

    // Lines added above: each thread is at its line as it is now, and goes there (a range lights
    // up whole).
    await toggle.getByRole('button', { name: '渲染' }).click();
    writeFileSync(at('logo.svg'), SVG.replace('\n', '\n<!-- added -->\n'));
    await refresh();
    await expect(thread('Green rect').locator('.loc')).toHaveText(`${path}:${rect + 1}`);
    await expect(thread('Drop the script').locator('.loc')).toHaveText(`${path}:3–5`);
    await thread('Drop the script').locator('[data-act=goto-line]').click();
    for (const n of [3, 4, 5]) await expect(lit(n)).toHaveClass(/\bsel\b/, { timeout: 3000 });
    await expect(lit(2)).not.toHaveClass(/\bsel\b/);

    // Its line changed: outdated, shown above the file (as in the source) with no way to a line.
    await toggle.getByRole('button', { name: '渲染' }).click();
    writeFileSync(at('logo.svg'), SVG.replace('fill="green"', 'fill="blue"'));
    await refresh();
    await expect(thread('Green rect').locator('.badge.outdated')).toBeVisible();
    await expect(thread('Green rect').locator('[data-act=goto-line]')).toHaveCount(0);
    await expect(thread('Drop the script').locator('[data-act=goto-line]')).toHaveCount(1);
    await toggle.getByRole('button', { name: '源码' }).click();
    await expect(thread('Green rect').locator('.badge.outdated')).toBeVisible();
    await expect(threads).toHaveCount(2);
  } finally {
    writeFileSync(at('logo.svg'), SVG);
    await dropComments(ids);
    if (await toggle.count()) await toggle.getByRole('button', { name: '渲染' }).click();
  }
});

test('an ignored image shows only with "Ignored files" on', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  const row = page.locator(`aside [data-path="${IGNORED}"]`);
  await expect(page.locator(`aside [data-path="${DIR}/pic.png"]`)).toBeVisible();
  await expect(row).toHaveCount(0);
  const meta = await api<Meta>('/api/meta');
  // The preview serves it only under the UI's revision for ignored files.
  expect((await fetch(`${meta.preview_nojs}/tipcalc/worktree/nojs/${IGNORED}`)).status).toBe(404);

  await page.getByTestId('show-ignored').check();
  await row.click();
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', IGNORED);
  await expect(page.getByTestId('ignored-tag')).toBeVisible();
  await expect.poll(() => naturalSize(page)).toEqual([24, 12]);
  await expect(image(page)).toHaveAttribute('src', new RegExp(`/tipcalc/${meta.preview_ignored!.replace('+', '\\+')}/nojs/${IGNORED}\\?`));

  await page.getByTestId('show-ignored').uncheck();
  await expect(row).toHaveCount(0);
  await expect(page.getByTestId('snap-file')).toHaveCount(0);
  await expect(image(page)).toHaveCount(0);
});
