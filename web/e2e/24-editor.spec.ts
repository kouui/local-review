// The plain-text editor of the Snapshot view's working tree: a file made from the tree's menu,
// edited and saved with Ctrl+S (the disk has what the editor had); a save that finds the file
// changed on disk asks whether to reload or overwrite, but not once its editor is discarded for
// another file's; a save that lands after a revision is picked leaves that revision shown; a new
// file made while another has unsaved edits asks before the editor drops them; files that change
// on disk while shown are flagged, and so is the tree when files come and go.
import { existsSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { expect, test, type Page } from '@playwright/test';
import { env, open, openFile, snapshotView, TRASH } from './helpers';

const DIR = 'p4edit';
const disk = (p: string) => readFileSync(join(env.repo, p), 'utf8');

test.beforeAll(() => {
  mkdirSync(join(env.repo, DIR), { recursive: true });
  writeFileSync(join(env.repo, DIR, 'conflict.txt'), 'line one\nline two\n');
  writeFileSync(join(env.repo, DIR, 'crlf.txt'), 'first\r\nsecond\r\n');
});

test.afterAll(() => {
  rmSync(join(env.repo, DIR), { recursive: true, force: true });
  rmSync(join(env.repo, TRASH), { recursive: true, force: true });
});

async function edit(page: Page, path: string) {
  await openFile(page, path);
  await page.getByTestId('snap-file').locator('[data-act="edit"]').click();
  await expect(page.getByTestId('editor')).toBeVisible();
}

test('a new file is edited and saved with Ctrl+S, and the disk has what the editor had', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  // From the menu of a folder: the new file's path starts in it.
  await page.locator(`aside [data-path="${DIR}/conflict.txt"]`).click({ button: 'right' });
  await page.getByTestId('fs-menu').locator('[data-act="new-file"]').click();
  const input = page.getByTestId('fs-dialog').locator('input');
  await expect(input).toHaveValue(`${DIR}/`);
  await input.press('End');
  await input.pressSequentially('notes/todo.md');
  await input.press('Enter');
  await expect(page.getByTestId('fs-dialog')).toBeHidden();
  await expect(page.locator(`aside [data-path="${DIR}/notes/todo.md"]`)).toBeVisible();
  expect(disk(`${DIR}/notes/todo.md`)).toBe('');

  // It opens in the editor; edits are marked unsaved until Ctrl+S.
  const text = page.getByTestId('editor-text');
  await expect(text).toBeFocused();
  const typed = '# Todo\n\n- write the tests\n- 中文也可以\n';
  await text.fill(typed);
  await expect(page.getByTestId('dirty')).toBeVisible();
  await expect(page.locator(`aside [data-path="${DIR}/notes/todo.md"] .dirty`)).toBeVisible();
  await expect(page.getByTestId('editor').locator('.gutter')).toHaveText(/^1\n2\n3\n4\n5$/);
  await page.keyboard.press('Control+s');
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(`${DIR}/notes/todo.md`)).toBe(typed);
  // The page's own save isn't flagged as a change made on disk by someone else.
  expect(await page.getByTestId('file-changed').count()).toBe(0);

  // Another edit, saved with the button; then Done shows the file as the viewer does.
  await text.press('Control+End');
  await text.pressSequentially('- ship it\n');
  await page.locator('[data-act="save"]').click();
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(`${DIR}/notes/todo.md`)).toBe(`${typed}- ship it\n`);
  await page.locator('[data-act="stop-edit"]').click();
  await expect(page.getByTestId('viewer')).toContainText('ship it');
});

test('a file with CRLF line endings keeps them when saved', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await edit(page, `${DIR}/crlf.txt`);
  const text = page.getByTestId('editor-text');
  await expect(text).toHaveValue('first\nsecond\n');
  await text.fill('first\nsecond\nthird\n');
  await page.keyboard.press('Control+s');
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(`${DIR}/crlf.txt`)).toBe('first\r\nsecond\r\nthird\r\n');
});

test('a save that finds the file changed on disk asks: overwrite saves mine, reload takes theirs', async ({ page }) => {
  const path = `${DIR}/conflict.txt`;
  await open(page);
  await snapshotView(page);
  await edit(page, path);
  const text = page.getByTestId('editor-text');
  const dialog = page.getByTestId('conflict-dialog');

  // Overwrite: my text lands on disk.
  await text.fill('mine\n');
  writeFileSync(join(env.repo, path), 'theirs\n');
  await expect(page.getByTestId('file-changed')).toBeVisible(); // the poll noticed
  await page.keyboard.press('Control+s');
  await expect(dialog).toBeVisible();
  expect(disk(path)).toBe('theirs\n');
  await dialog.locator('[data-act="conflict-overwrite"]').click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(path)).toBe('mine\n');
  expect(await page.getByTestId('file-changed').count()).toBe(0);

  // Reload: their text replaces mine in the editor, and the disk keeps theirs.
  await text.fill('mine again\n');
  writeFileSync(join(env.repo, path), 'theirs again\n');
  await page.keyboard.press('Control+s');
  await expect(dialog).toBeVisible();
  await dialog.locator('[data-act="conflict-reload"]').click();
  await expect(dialog).toBeHidden();
  await expect(text).toHaveValue('theirs again\n');
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(path)).toBe('theirs again\n');

  // The editor now holds what is on disk: the next save goes through.
  await text.fill('settled\n');
  await page.keyboard.press('Control+s');
  await expect(page.getByTestId('dirty')).toBeHidden();
  expect(disk(path)).toBe('settled\n');
});

test('overwrite refuses a file changed on disk into one the editor does not open, and says why', async ({ page }) => {
  const path = `${DIR}/latin1.txt`;
  writeFileSync(join(env.repo, path), 'plain\n');
  await open(page);
  await snapshotView(page);
  await edit(page, path);
  const dialog = page.getByTestId('conflict-dialog');

  // The agent rewrites it in Latin-1: no longer text the editor opens, so not one it may write.
  const latin1 = Buffer.from('caf\xe9\n', 'latin1');
  writeFileSync(join(env.repo, path), latin1);
  await page.getByTestId('editor-text').fill('mine\n');
  await page.keyboard.press('Control+s');
  await expect(dialog).toBeVisible();
  await dialog.locator('[data-act="conflict-overwrite"]').click();
  await expect(dialog.getByTestId('conflict-error')).toContainText('read-only');
  await expect(dialog).toBeVisible();
  expect(readFileSync(join(env.repo, path)).equals(latin1)).toBe(true);

  // Reload shows the file as it is, read-only.
  await dialog.locator('[data-act="conflict-reload"]').click();
  await expect(dialog).toBeHidden();
  await expect(page.getByTestId('editor')).toBeHidden();
  await expect(page.getByTestId('snap-file').locator('[data-act="edit"]')).toBeDisabled();
  rmSync(join(env.repo, path));
});

test('reload after a conflict found while another file is shown reloads the edited file, not the one shown', async ({ page }) => {
  const a = `${DIR}/held-a.txt`;
  const b = `${DIR}/held-b.txt`;
  writeFileSync(join(env.repo, a), 'a as read\n');
  writeFileSync(join(env.repo, b), 'b as it is\n');
  // The save waits here until released, so the user can go on to another file meanwhile.
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  await page.route('**/api/file', async (route) => {
    if (route.request().method() !== 'PUT') return route.fallback();
    await held;
    await route.continue();
  });
  await open(page);
  await snapshotView(page);
  await edit(page, a);
  await page.getByTestId('editor-text').fill('a as edited\n');
  const saved = page.waitForResponse((r) => r.url().includes('/api/file') && r.request().method() === 'PUT');
  await page.keyboard.press('Control+s');
  await openFile(page, b);
  await expect(page.getByTestId('viewer')).toContainText('b as it is');

  // A changes on disk before the save gets there: it is refused, and asks about A.
  writeFileSync(join(env.repo, a), 'a as on disk\n');
  release();
  expect((await saved).status()).toBe(409);
  const dialog = page.getByTestId('conflict-dialog');
  await expect(dialog).toBeVisible();
  await expect(dialog).toContainText(a);
  await dialog.locator('[data-act="conflict-reload"]').click();
  await expect(dialog).toBeHidden();

  // Reload is about A: it is shown again, in the editor, with what is on disk and no edits.
  await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', a);
  await expect(page.getByTestId('editor-text')).toHaveValue('a as on disk\n');
  await expect(page.getByTestId('dirty')).toBeHidden();
  await expect(page.locator(`aside [data-path="${a}"] .dirty`)).toHaveCount(0);
  expect(disk(a)).toBe('a as on disk\n');
  // B is as it was.
  expect(disk(b)).toBe('b as it is\n');
  await openFile(page, b);
  await expect(page.getByTestId('viewer')).toContainText('b as it is');

  await page.unroute('**/api/file');
  rmSync(join(env.repo, a));
  rmSync(join(env.repo, b));
});

test('a save refused after its editor was discarded leaves the next file in the editor alone', async ({ page }) => {
  const a = `${DIR}/gone-a.txt`;
  const b = `${DIR}/gone-b.txt`;
  writeFileSync(join(env.repo, a), 'a as read\n');
  writeFileSync(join(env.repo, b), 'b as read\n');
  // A's save waits here until released; B's goes straight through.
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  await page.route('**/api/file', async (route) => {
    const req = route.request();
    if (req.method() === 'PUT' && req.postDataJSON().path === a) await held;
    await route.fallback();
  });
  try {
    await open(page);
    await snapshotView(page);
    await edit(page, a);
    await page.getByTestId('editor-text').fill('a as edited\n');
    const savedA = page.waitForResponse((r) => r.url().includes('/api/file') && r.request().method() === 'PUT');
    await page.keyboard.press('Control+s');
    await expect(page.locator('[data-act="save"]')).toBeDisabled();

    // A's editor is discarded and B is edited while A's save is still on its way.
    page.once('dialog', (d) => void d.accept());
    await page.locator('[data-act="stop-edit"]').click();
    await expect(page.getByTestId('editor')).toBeHidden();
    await edit(page, b);
    await page.getByTestId('editor-text').fill('b as edited\n');
    // A's save in flight doesn't hold up B's.
    await expect(page.locator('[data-act="save"]')).toBeEnabled();

    // A changes on disk before its save gets there: refused, but nothing asks, as A isn't edited.
    writeFileSync(join(env.repo, a), 'a as on disk\n');
    release();
    expect((await savedA).status()).toBe(409);
    const dialog = page.getByTestId('conflict-dialog');
    await page.waitForTimeout(300);
    await expect(dialog).toBeHidden();
    await expect(page.getByTestId('save-error')).toBeHidden();

    // B saves as usual, and A keeps what is on disk.
    const savedB = page.waitForResponse((r) => r.url().includes('/api/file') && r.request().method() === 'PUT');
    await page.keyboard.press('Control+s');
    expect((await savedB).status()).toBe(200);
    await expect(page.getByTestId('dirty')).toBeHidden();
    await expect(dialog).toBeHidden();
    expect(disk(b)).toBe('b as edited\n');
    expect(disk(a)).toBe('a as on disk\n');
  } finally {
    release();
    await page.unroute('**/api/file');
    rmSync(join(env.repo, a), { force: true });
    rmSync(join(env.repo, b), { force: true });
  }
});

test('a save that lands after a revision of the same file is picked leaves that revision shown', async ({ page }) => {
  const path = 'README.md';
  const committed = disk(path);
  const rev = env.commits.at(-1)!.slice(0, 12); // the commit that added it, as it is committed
  // The save, the revision's read of the file and where its comments sit wait here until released
  // (the latter so that what is shown is what the reads gave, not what a re-read mended later).
  let releaseSave!: () => void;
  let releaseRead!: () => void;
  let releaseAnchors!: () => void;
  const saveHeld = new Promise<void>((r) => (releaseSave = r));
  const readHeld = new Promise<void>((r) => (releaseRead = r));
  const anchorsHeld = new Promise<void>((r) => (releaseAnchors = r));
  const held = (u: URL) => u.pathname.endsWith('/api/file') || u.pathname.endsWith('/api/anchors');
  await page.route(held, async (route) => {
    const req = route.request();
    const url = new URL(req.url());
    if (req.method() === 'PUT') await saveHeld;
    else if (url.searchParams.get('rev')) await (url.pathname.endsWith('/api/file') ? readHeld : anchorsHeld);
    await route.continue();
  });
  try {
    await open(page);
    await snapshotView(page);
    await edit(page, path);
    await page.getByTestId('editor-text').fill('saved while away\n');
    const saved = page.waitForResponse((r) => r.url().includes('/api/file') && r.request().method() === 'PUT');
    await page.keyboard.press('Control+s');

    // The same file at the commit is asked for, and the save comes back before it does.
    const read = page.waitForRequest((r) => r.url().includes('/api/file?') && !!new URL(r.url()).searchParams.get('rev'));
    const picker = page.getByTestId('snap-rev');
    await picker.fill(rev);
    await picker.press('Enter');
    await read;
    releaseSave();
    expect((await saved).status()).toBe(200);
    expect(disk(path)).toBe('saved while away\n');
    releaseRead();

    // The commit's copy is what is shown, not the working tree's saved one.
    await expect(page.getByTestId('snap-meta')).toContainText(rev);
    await expect(page.getByTestId('snap-file')).toHaveAttribute('data-path', path);
    await expect(page.getByTestId('viewer')).toContainText('Works out tips and splits bills.');
    await expect(page.getByTestId('viewer')).not.toContainText('saved while away');
    await expect(page.locator('main')).not.toContainText('加载中');
    releaseAnchors();

    // Back in the working tree, the editor has the saved text, with nothing unsaved.
    await page.getByTestId('snap-working').click();
    await expect(page.getByTestId('editor-text')).toHaveValue('saved while away\n');
    await expect(page.getByTestId('dirty')).toBeHidden();
    expect(await page.getByTestId('file-changed').count()).toBe(0);
  } finally {
    releaseSave();
    releaseRead();
    releaseAnchors();
    await page.unroute(held);
    writeFileSync(join(env.repo, path), committed);
  }
});

test('leaving the page with unsaved edits asks first', async ({ page }) => {
  await open(page);
  await snapshotView(page);
  await edit(page, `${DIR}/conflict.txt`);
  // What the browser does before leaving: a cancelled beforeunload makes it ask.
  const leaving = () => page.evaluate(() => {
    const e = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(e);
    return e.defaultPrevented;
  });
  expect(await leaving()).toBe(false);
  await page.getByTestId('editor-text').pressSequentially('unsaved');
  await expect(page.getByTestId('dirty')).toBeVisible();
  expect(await leaving()).toBe(true);
  // Discarding the edits (Done, confirmed) lets the page go without asking.
  page.once('dialog', (d) => void d.accept());
  await page.locator('[data-act="stop-edit"]').click();
  await expect(page.getByTestId('editor')).toBeHidden();
  expect(await leaving()).toBe(false);
  expect(disk(`${DIR}/conflict.txt`)).toBe('settled\n');
});

test('a new file made while another has unsaved edits asks first: no keeps them, yes opens the new file', async ({ page }) => {
  const path = `${DIR}/conflict.txt`;
  const before = disk(path);
  await open(page);
  await snapshotView(page);
  await edit(page, path);
  await page.getByTestId('editor-text').pressSequentially('unsaved');
  await expect(page.getByTestId('dirty')).toBeVisible();
  const edited = await page.getByTestId('editor-text').inputValue();
  const asked: string[] = [];
  async function newFile(name: string, accept: boolean) {
    page.once('dialog', (d) => {
      asked.push(d.message());
      void (accept ? d.accept() : d.dismiss());
    });
    await page.locator(`aside [data-path="${path}"]`).click({ button: 'right' });
    await page.getByTestId('fs-menu').locator('[data-act="new-file"]').click();
    const input = page.getByTestId('fs-dialog').locator('input');
    await input.press('End');
    await input.pressSequentially(name);
    await input.press('Enter');
    await expect(page.getByTestId('fs-dialog')).toBeHidden();
    await expect(page.locator(`aside [data-path="${DIR}/${name}"]`)).toBeVisible();
    await expect(page.locator(`aside [data-path="${DIR}/${name}"]`)).toHaveClass(/current/);
    await expect.poll(() => asked.length).toBe(accept ? 2 : 1);
    expect(asked.at(-1)).toContain(path);
  }

  // No: the new file is made and shown, but the editor keeps the other file and its edits.
  await newFile('declined.txt', false);
  expect(disk(`${DIR}/declined.txt`)).toBe('');
  await expect(page.getByTestId('editor')).toBeHidden();
  await expect(page.locator(`aside [data-path="${path}"] .dirty`)).toBeVisible();
  await openFile(page, path);
  await expect(page.getByTestId('editor-text')).toHaveValue(edited);
  await expect(page.getByTestId('dirty')).toBeVisible();

  // Yes: the edits are dropped (the disk never had them) and the new file opens in the editor.
  await newFile('accepted.txt', true);
  await expect(page.getByTestId('editor')).toBeVisible();
  await expect(page.getByTestId('editor-text')).toHaveValue('');
  await expect(page.getByTestId('dirty')).toBeHidden();
  await expect(page.locator(`aside [data-path="${path}"] .dirty`)).toHaveCount(0);
  expect(disk(path)).toBe(before);

  rmSync(join(env.repo, DIR, 'declined.txt'));
  rmSync(join(env.repo, DIR, 'accepted.txt'));
});

test('a file or the tree changing on disk is flagged, and reloading shows it', async ({ page }) => {
  const path = `${DIR}/conflict.txt`;
  writeFileSync(join(env.repo, path), 'before\n');
  await open(page);
  await snapshotView(page);
  await openFile(page, path);
  await expect(page.getByTestId('viewer')).toContainText('before');
  await expect(page.getByTestId('file-changed')).toBeHidden();
  await expect(page.getByTestId('tree-changed')).toBeHidden();

  writeFileSync(join(env.repo, path), 'after\n');
  await expect(page.getByTestId('file-changed')).toBeVisible();
  await page.getByTestId('file-changed').locator('[data-act="reload"]').click();
  await expect(page.getByTestId('viewer')).toContainText('after');
  await expect(page.getByTestId('file-changed')).toBeHidden();

  writeFileSync(join(env.repo, DIR, 'agent-made.txt'), 'new\n');
  await expect(page.getByTestId('tree-changed')).toBeVisible();
  await expect(page.locator(`aside [data-path="${DIR}/agent-made.txt"]`)).toHaveCount(0);
  await page.getByTestId('tree-changed').getByRole('button').click();
  await expect(page.locator(`aside [data-path="${DIR}/agent-made.txt"]`)).toBeVisible();
  await expect(page.getByTestId('tree-changed')).toBeHidden();
  expect(existsSync(join(env.repo, TRASH))).toBe(false);
});
