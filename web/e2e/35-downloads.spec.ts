// Downloads from the file tree's menu: a file as it is, a folder (or, from the empty space below
// the tree, all of it) as a zip of what the tree lists, in the working tree and at a history
// revision, where the menu offers nothing else and the files are that commit's.
import { execFileSync } from 'node:child_process';
import { mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { inflateRawSync } from 'node:zlib';
import { expect, test, type Page } from '@playwright/test';
import { env, open, snapshotView } from './helpers';

// Chromium on Linux names a download only in the system's encoding: under the C locale, a name
// with anything but ASCII in it becomes "download". This file's browser runs in a UTF-8 one.
test.use({
  launchOptions: {
    ...(process.env.PW_CHROMIUM ? { executablePath: process.env.PW_CHROMIUM } : {}),
    env: { ...(process.env as Record<string, string>), LC_ALL: 'C.UTF-8' },
  },
});

const DIR = 'dl35';
const BIN = Buffer.from([0x89, 0x50, 0x4e, 0x47, 0, 0xff, 0xfe, 0, 1, 2, 3, 0x0a, 0x80]);
const files: Record<string, Buffer> = {
  'a.txt': Buffer.from('aaa\n'),
  '数据 1.bin': BIN,
  'sub/b.bin': Buffer.concat([BIN, BIN]),
};

test.beforeAll(() => {
  for (const [p, data] of Object.entries(files)) {
    mkdirSync(join(env.repo, DIR, p, '..'), { recursive: true });
    writeFileSync(join(env.repo, DIR, p), data);
  }
  mkdirSync(join(env.repo, DIR, 'empty'));
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
});

const gitShow = (rev: string, path: string) => execFileSync('git', ['show', `${rev}:${path}`], { cwd: env.repo });
const gitFiles = (rev: string, dir?: string) =>
  execFileSync('git', ['ls-tree', '-r', '--name-only', rev, ...(dir ? ['--', dir] : [])], { cwd: env.repo, encoding: 'utf8' }).trim().split('\n');

/**
 * The entries of a zip (folders end in /) with their content: enough of the format for the zips
 * the server writes (stored or deflated, sizes in the central directory).
 */
function unzip(buf: Buffer): Map<string, Buffer> {
  let end = buf.length - 22;
  while (end >= 0 && buf.readUInt32LE(end) !== 0x06054b50) end--;
  if (end < 0) throw new Error('not a zip');
  const out = new Map<string, Buffer>();
  let p = buf.readUInt32LE(end + 16);
  for (let i = buf.readUInt16LE(end + 10); i > 0; i--) {
    if (buf.readUInt32LE(p) !== 0x02014b50) throw new Error('bad central directory');
    const method = buf.readUInt16LE(p + 10);
    const size = buf.readUInt32LE(p + 20);
    const nameLen = buf.readUInt16LE(p + 28);
    const local = buf.readUInt32LE(p + 42);
    const name = buf.toString('utf8', p + 46, p + 46 + nameLen);
    const start = local + 30 + buf.readUInt16LE(local + 26) + buf.readUInt16LE(local + 28);
    const data = buf.subarray(start, start + size);
    out.set(name, method === 8 ? inflateRawSync(data) : Buffer.from(data));
    p += 46 + nameLen + buf.readUInt16LE(p + 30) + buf.readUInt16LE(p + 32);
  }
  return out;
}

/** Right-clicks the target, checks the menu's items, and downloads with its "download". */
async function download(page: Page, click: () => Promise<void>, items: string[], label: string): Promise<{ name: string; data: Buffer }> {
  await click();
  const menu = page.getByTestId('fs-menu');
  expect(await menu.getByRole('menuitem').evaluateAll((els) => els.map((e) => e.getAttribute('data-act')))).toEqual(items);
  await expect(menu.locator('[data-act="download"]')).toHaveText(label);
  const [dl] = await Promise.all([page.waitForEvent('download'), menu.locator('[data-act="download"]').click()]);
  await expect(menu).toHaveCount(0);
  return { name: dl.suggestedFilename(), data: readFileSync(await dl.path()) };
}

const ALL = ['new-file', 'new-folder', 'rename', 'copy', 'paste', 'download', 'delete'];

test('in the working tree, a file downloads as it is and a folder as a zip', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  const row = (p: string) => page.locator(`aside [data-path="${DIR}/${p}"]`);
  for (const p of ['a.txt', '数据 1.bin', 'sub/b.bin']) {
    const got = await download(page, () => row(p).click({ button: 'right' }), ALL, '下载');
    expect(got.name).toBe(p.slice(p.lastIndexOf('/') + 1));
    expect(got.data.equals(files[p])).toBe(true);
  }
  // A folder: what the tree lists in it, by paths relative to it, the empty folder too.
  const zip = await download(page, () => page.locator(`aside [data-dir="${DIR}"]`).click({ button: 'right' }), ALL, '下载（zip）');
  expect(zip.name).toBe(`${DIR}.zip`);
  const entries = unzip(zip.data);
  expect([...entries.keys()].sort()).toEqual(['a.txt', 'empty/', 'sub/b.bin', '数据 1.bin']);
  for (const [p, data] of Object.entries(files)) expect(entries.get(p)!.equals(data)).toBe(true);
  // Nothing on disk changed.
  for (const [p, data] of Object.entries(files)) expect(readFileSync(join(env.repo, DIR, p)).equals(data)).toBe(true);
});

test('at a history revision the menu only downloads, and gets that commit\'s files', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  const rev = page.getByTestId('snap-rev');
  await rev.fill(env.main.slice(0, 12));
  await rev.press('Enter');
  await expect(page.getByTestId('snap-meta')).toContainText('只读');
  await expect(page.locator(`aside [data-dir="${DIR}"]`)).toHaveCount(0);

  // A file: the commit's, not the one on disk (changed since).
  const CALC = 'src/main/kotlin/tips/TipCalculator.kt';
  const file = await download(page, () => page.locator(`aside [data-path="${CALC}"]`).click({ button: 'right' }), ['download'], '下载');
  expect(file.name).toBe('TipCalculator.kt');
  expect(file.data.equals(gitShow(env.main, CALC))).toBe(true);
  expect(file.data.equals(readFileSync(join(env.repo, CALC)))).toBe(false);

  // A folder: its files at that commit.
  const zip = await download(page, () => page.locator('aside [data-dir="src/main"]').click({ button: 'right' }), ['download'], '下载（zip）');
  expect(zip.name).toBe('main.zip');
  const entries = unzip(zip.data);
  const want = gitFiles(env.main, 'src/main');
  expect([...entries.keys()].sort()).toEqual(want.map((p) => p.slice('src/main/'.length)).sort());
  for (const p of want) expect(entries.get(p.slice('src/main/'.length))!.equals(gitShow(env.main, p))).toBe(true);

  // Below the tree: all of it, named after the worktree.
  const tree = page.getByTestId('snap-tree');
  const box = (await tree.boundingBox())!;
  const all = await download(page, () => tree.click({ button: 'right', position: { x: 20, y: box.height - 6 } }), ['download'], '全部下载（zip）');
  expect(all.name).toBe('tipcalc.zip');
  const top = unzip(all.data);
  expect([...top.keys()].sort()).toEqual(gitFiles(env.main).sort());
  expect(top.get(CALC)!.equals(gitShow(env.main, CALC))).toBe(true);
});
