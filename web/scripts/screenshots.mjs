// Takes the README's screenshots (docs/ui.png, docs/html-preview.png, docs/editor.png) with
// Playwright's Chromium:
//
//   npm --prefix web run screenshots      (or `make screenshots`)
//
// It builds the binary, makes the example repo (docs/example/make-example.sh) with a small web
// page added on its branch, serves it on a free port with its own LOCAL_REVIEW_HOME, and plays
// one review round through the UI and the CLI: line comments answered by the agent, a chat
// question with follow-ups, element and text comments on the rendered page, and an edit in
// progress. PW_CHROMIUM points at a Chromium to use instead of Playwright's own download.
import { execFileSync, spawn } from 'node:child_process';
import { mkdirSync, mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { createServer } from 'node:net';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';

const root = resolve(dirname(fileURLToPath(import.meta.url)), '../..');
const docs = join(root, 'docs');
const CALC = 'src/main/kotlin/tips/TipCalculator.kt';
const PAGE = 'site/index.html';

const work = mkdtempSync(join(tmpdir(), 'local-review-shots-'));
const bin = join(work, 'local-review');
const repo = join(work, 'tipcalc');
const env = { ...process.env, LOCAL_REVIEW_HOME: join(work, 'home'), NO_PROXY: '*', no_proxy: '*' };
const procs = [];
let browser;
process.on('exit', () => {
  for (const p of procs) p.kill('SIGINT');
  if (!process.env.KEEP) rmSync(work, { recursive: true, force: true, maxRetries: 5 });
});

const run = (cmd, args, opts = {}) => execFileSync(cmd, args, { cwd: repo, env, encoding: 'utf8', ...opts });
const cli = (...args) => run(bin, args);
const write = (path, text) => {
  mkdirSync(dirname(join(repo, path)), { recursive: true });
  writeFileSync(join(repo, path), text);
};

try {
  run('go', ['build', '-o', bin, './cmd/local-review'], { cwd: root, stdio: 'inherit' });
  run(join(docs, 'example/make-example.sh'), [repo], { cwd: work, stdio: 'ignore' });
  write(PAGE, `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <title>Tip calculator</title>
  <link rel="stylesheet" href="site.css">
</head>
<body>
  <header>
    <h1>Tip calculator</h1>
    <p class="lead">Works out the tip and splits the bill between friends.</p>
  </header>
  <main>
    <section class="card">
      <h2>How it works</h2>
      <ol>
        <li>Enter the bill and pick a percentage.</li>
        <li>Say how many people are paying.</li>
        <li>Everyone pays their share, to the cent.</li>
      </ol>
    </section>
    <section class="card">
      <h2>Leftover cents</h2>
      <p>When the total doesn't split evenly, the first people pay one cent more.</p>
    </section>
  </main>
</body>
</html>
`);
  write('site/site.css', `body { font: 16px/1.5 system-ui, sans-serif; margin: 0; background: #f6f8fa; color: #1f2328; }
header { background: #0969da; color: white; padding: 24px 32px; }
header h1 { margin: 0 0 4px; }
main { padding: 16px 32px; display: grid; gap: 16px; }
.card { background: white; border: 1px solid #d0d7de; border-radius: 8px; padding: 8px 20px; }
`);
  run('git', ['add', '-A']);
  run('git', ['commit', '-qm', 'Add a landing page']);

  const port = await freePort();
  const url = `http://127.0.0.1:${port}`;
  const server = spawn(bin, ['serve', '--no-open', '--base', 'main', '--port', String(port)], { cwd: repo, env, stdio: ['ignore', 'pipe', 'inherit'] });
  procs.push(server);
  await new Promise((ok, fail) => {
    let out = '';
    server.stdout.on('data', (d) => (out += d) && out.includes('(Ctrl-C to stop)') && ok());
    server.on('exit', (code) => fail(new Error(`server exited (${code}): ${out}`)));
  });

  // A submitted review of the Kotlin code, answered from the CLI.
  const post = async (path, body) => {
    const r = await fetch(`${url}/w/tipcalc${path}`, { method: 'POST', headers: { 'Content-Type': 'application/json', 'X-Local-Review': '1' }, body: JSON.stringify(body) });
    if (!r.ok) throw new Error(`${path}: ${await r.text()}`);
    return r.json();
  };
  const line = (line, body, start_line) => post('/api/comments', { file: CALC, side: 'new', line, body, ...(start_line ? { start_line } : {}) });
  const cap = await line(10, '100% 真的是上限吗？小额账单上有人会给更多小费。');
  const cents = await line(22, '为什么多出来的分给*前面*的人，而不是平均分摊？值得写一句说明。', 19);
  await post('/api/submit', {});
  cli('reply', cap.id, '-m', '上限是为了防止把 `18` 误输成 `180`。如果你觉得需要，可以放宽到 200。');
  cli('reply', cents.id, '--addressed', '-m', '这样每份之间最多差一分，而且顺序稳定：第 1 个人总是多付。已在 KDoc 里补充说明。');

  // A chat question about a range of lines, answered with follow-ups to click.
  await post('/api/chat', { body: '这里为什么用分（`Long`）计算，而不是 `BigDecimal`？', ref: { file: CALC, side: 'new', start_line: 19, line: 22 } });
  cli('chat', '-m', [
    '用分计算可以保持精确：每个金额都是整数 `Long`，拆分之前不会发生舍入。',
    '',
    '| | 分（`Long`） | `BigDecimal` |',
    '|---|---|---|',
    '| 精确 | 是 | 是 |',
    '| 需要选择舍入模式 | 否 | 是 |',
    '',
    '唯一的问题是溢出，但那要超过约 92 万亿美元。',
  ].join('\n'), '--suggest', '在 KDoc 里说明为什么用分', '--suggest', '保持现状');
  // An agent watching: the chat panel says so while the watcher's heartbeat is fresh.
  procs.push(spawn(bin, ['watch'], { cwd: repo, env, stdio: 'ignore' }));

  browser = await chromium.launch(process.env.PW_CHROMIUM ? { executablePath: process.env.PW_CHROMIUM } : {});
  // A Chinese browser, for the Chinese UI the steps below look for.
  const page = await browser.newPage({ viewport: { width: 1440, height: 900 }, deviceScaleFactor: 2, colorScheme: 'dark', locale: 'zh-CN' });
  const shot = async (name) => {
    await page.waitForTimeout(400); // let marks and scroll positions settle
    await page.screenshot({ path: join(docs, name) });
    console.log('wrote', join('docs', name));
  };
  const visible = (locator) => locator.waitFor({ state: 'visible' });

  // 1. The diff with its threads, and the chat.
  await page.goto(`${url}/w/tipcalc/`);
  const calc = page.locator(`section.file[data-path="${CALC}"]`);
  await visible(calc.locator('[data-testid="thread"]').nth(1));
  await calc.evaluate((el) => window.scrollTo(0, el.getBoundingClientRect().top + scrollY - 60));
  await page.locator('body').press('c');
  await visible(page.getByTestId('chat').getByTestId('suggestion').first());
  await visible(page.getByTestId('chat').getByText('agent 在线', { exact: true }));
  await shot('ui.png');
  await page.getByRole('button', { name: '关闭 (c)' }).click();

  // 2. The rendered page, with an element comment (picked) and a text comment (selected).
  await page.getByRole('button', { name: '快照', exact: true }).click();
  await page.locator(`aside [data-path="${PAGE}"]`).click();
  const frame = page.frameLocator('[data-testid=preview-frame]');
  await visible(frame.locator('h1'));
  const cards = page.getByTestId('preview-cards');
  const addComment = async (body) => {
    const form = cards.getByTestId('comment-form');
    await form.locator('textarea').fill(body);
    await form.getByRole('button', { name: '添加 review 评论' }).click();
    await form.waitFor({ state: 'detached' });
  };
  await page.getByTestId('pick-element').click();
  await frame.locator('main section').nth(1).locator('p').click();
  await addComment('能举个例子吗？比如 10 美元分给 3 个人。');
  await page.getByTestId('pick-text').click();
  await frame.locator('p.lead').evaluate((p) => {
    const text = p.firstChild;
    const at = text.data.indexOf('splits the bill');
    const r = document.createRange();
    r.setStart(text, at);
    r.setEnd(text, at + 'splits the bill'.length);
    getSelection().removeAllRanges();
    getSelection().addRange(r);
    p.dispatchEvent(new MouseEvent('mouseup', { bubbles: true }));
  });
  await frame.locator('local-review-layer button[data-comment]').click();
  await addComment('“平分”还是按人头？措辞可以更具体一点。');
  await page.getByRole('button', { name: /提交 review（\d+）/ }).click();
  await page.getByTestId('submit-dialog').getByRole('button', { name: '提交 review' }).click();
  await visible(page.getByText('review 已提交。'));
  const element = JSON.parse(cli('list', '--json')).find((c) => c.selector?.type === 'html-element');
  cli('reply', element.id, '--addressed', '-m', '已加上例子：10 美元分给 3 人，是 3.34、3.33、3.33。');
  await visible(cards.getByText('已加上例子'));
  // The agent's reply raises the "comments changed" banner; it has nothing to reload here.
  await page.getByRole('button', { name: '关闭', exact: true }).click();
  await shot('html-preview.png');

  // 3. The editor, with an unsaved edit, on a file of the working tree.
  await page.locator(`aside [data-path="${CALC}"]`).click();
  await page.getByTestId('snap-file').locator('[data-act="edit"]').click();
  const text = page.getByTestId('editor-text');
  await visible(text);
  const kotlin = readFileSync(join(repo, CALC), 'utf8');
  await text.fill(kotlin.replace('    /** The total split [people] ways; any leftover cents go to the first shares. */', '    /**\n     * The total split [people] ways, in whole cents, so that the shares add up to the total;\n     * any leftover cents go to the first shares (10.00 between 3 is 3.34, 3.33, 3.33).\n     */'));
  await visible(page.getByTestId('dirty'));
  // The file tree's menu: new file or folder, rename or move, copy, paste, delete.
  await page.locator('aside [data-path="site/site.css"]').click({ button: 'right' });
  await visible(page.getByTestId('fs-menu'));
  await shot('editor.png');
} finally {
  await browser?.close();
}
process.exit(0);

function freePort() {
  return new Promise((ok, fail) => {
    const s = createServer();
    s.listen(0, '127.0.0.1', () => {
      const { port } = s.address();
      s.close(() => ok(port));
    });
    s.on('error', fail);
  });
}
