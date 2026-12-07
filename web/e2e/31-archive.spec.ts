// What `local-review clean` archived is shown read-only: "Archived" in the chat panel's head
// replaces the chat with each clean's threads (status, where they were, the comment and its
// replies) and then its chat in order, the latest clean first, with nothing to reply to, resolve,
// edit or send. `list --archived` prints the same archive, and with --json the entries as
// archive.json stores them (docs/schema/archive-v2.schema.json).
import { execFileSync } from 'node:child_process';
import { readFileSync, writeFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import Ajv2020 from 'ajv/dist/2020.js';
import { expect, test } from '@playwright/test';
import { api, CALC, cli, env, file, open, pickLang, setMode } from './helpers';

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '../../docs/schema');
const schema = (name: string) => JSON.parse(readFileSync(join(docs, name), 'utf8'));

test('the archived view shows each clean read-only, and list --archived prints it', async ({ page }) => {
  const port = String(env.port);
  const wt = join(dirname(env.repo), 'tipcalc-archive');
  const git = (...args: string[]) => execFileSync('git', args, { cwd: env.repo, encoding: 'utf8' }).trim();
  git('worktree', 'add', '-q', '-b', 'archive-view', wt, 'main');
  const serve = () => cli(['serve', '--no-open', '--base', 'main', '--port', port], wt);
  const prefix = '/w/tipcalc-archive';
  const gitDir = resolve(wt, execFileSync('git', ['rev-parse', '--git-dir'], { cwd: wt, encoding: 'utf8' }).trim());
  const archivePath = join(gitDir, 'local-review', 'archive.json');
  /** Adds a comment, submits it and returns its id. */
  const comment = async (data: Record<string, unknown>) => {
    const { id } = await api<{ id: string }>('/api/comments', data, prefix);
    await api('/api/submit', { summary: '' }, prefix);
    return id;
  };
  try {
    serve();
    expect(cli(['list', '--archived'], wt)).toContain('Nothing archived yet');

    // The first clean: a resolved line comment with the agent's reply, and an answered chat about
    // a line. An open comment and the reviewer's last message stay.
    const first = await comment({ target: { path: CALC }, selector: { type: 'lines', start_line: 9, line: 11 }, body: 'Why HALF_UP?' });
    const open1 = await comment({ body: 'Still open' });
    cli(['reply', first, '-m', 'Banks round half up.', '--addressed'], wt);
    await api(`/api/comments/${first}/status`, { status: 'resolved' }, prefix);
    await api('/api/chat', { body: 'Is the default 18%?', ref: { target: { path: CALC }, selector: { type: 'lines', line: 7 } } }, prefix);
    cli(['chat', '-m', 'Yes, 18.', '--suggest', 'Make it 20'], wt);
    cli(['clean', '--port', port], wt);
    serve();
    // The second: a resolved comment on a whole file, and a chat; one message waits for an answer.
    const second = await comment({ target: { path: 'build.gradle.kts' }, selector: { type: 'file' }, body: 'Pin the plugin versions' });
    cli(['reply', second, '-m', 'Pinned.'], wt);
    await api(`/api/comments/${second}/status`, { status: 'resolved' }, prefix);
    await api('/api/chat', { body: 'Anything else?' }, prefix);
    cli(['chat', '-m', 'No, all done.'], wt);
    await api('/api/chat', { body: 'Still waiting' }, prefix);
    cli(['clean', '--port', port], wt);
    serve();

    await open(page, 'tipcalc-archive');
    await page.locator('header .chat-toggle').click();
    const chat = page.getByTestId('chat');
    const toggle = chat.getByTestId('archive-toggle');
    await expect(chat.getByTestId('chat-msg')).toHaveText([/Still waiting/]);
    await expect(toggle).toHaveText('已归档');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    await expect(toggle).toHaveText('返回聊天');
    const archive = chat.getByTestId('archive');
    const cleans = archive.getByTestId('archived-clean');
    await expect(cleans).toHaveCount(2);
    await expect(chat.locator('.chat-head')).toContainText('只读');

    // The latest clean first: its thread on the whole file, then its chat.
    const latest = cleans.nth(0);
    await expect(latest.locator('h3')).toContainText(/归档于 .*1 条讨论 · 2 条聊天消息/);
    const t2 = latest.getByTestId('archived-thread');
    await expect(t2).toHaveCount(1);
    await expect(t2).toHaveAttribute('data-status', 'resolved');
    await expect(t2.locator('.badge')).toHaveText('已解决');
    await expect(t2.getByTestId('archived-loc')).toHaveText('build.gradle.kts（整个文件）');
    await expect(t2.getByTestId('msg')).toHaveText([/Pin the plugin versions/, /Pinned\./]);
    await expect(latest.getByTestId('chat-msg')).toHaveText([/Anything else\?/, /No, all done\./]);

    // The first clean: the line comment where it was, with its code and reply; the chat about a line.
    const earliest = cleans.nth(1);
    const t1 = earliest.getByTestId('archived-thread');
    await expect(t1.getByTestId('archived-loc')).toHaveText(`${CALC}:9–11`);
    await expect(t1.locator('.id')).toHaveText(first);
    await expect(t1.locator('pre.ctx')).toContainText('fun tip(bill: BigDecimal');
    await expect(t1.getByTestId('msg')).toHaveText([/Why HALF_UP\?/, /Banks round half up\./]);
    const msgs = earliest.getByTestId('chat-msg');
    await expect(msgs).toHaveText([/Is the default 18%\?/, /Yes, 18\./]);
    await expect(msgs.nth(0).locator('.ref-chip')).toHaveText(`@${CALC}:7`);
    const times = await cleans.evaluateAll((els) => els.map((e) => e.getAttribute('data-archived-at')!));
    expect(times[0] >= times[1]).toBe(true);

    // Read-only: no buttons (reply, resolve, reopen, edit, follow-ups, make a comment, jump to the
    // code), nothing to type in, no box to send from. What wasn't archived isn't there.
    await expect(archive.locator('button, textarea, input, select, a, [contenteditable]')).toHaveCount(0);
    await expect(chat.getByTestId('chat-input')).toHaveCount(0);
    await expect(archive).not.toContainText('Still open');
    await expect(archive).not.toContainText('Still waiting');
    expect(open1).not.toBe(first);

    // Back to the chat, with its box.
    await toggle.click();
    await expect(toggle).toHaveText('已归档');
    await expect(chat.getByTestId('chat-msg')).toHaveText([/Still waiting/]);
    await expect(chat.getByTestId('chat-input')).toBeVisible();

    // A narrow window, in the language with the longest labels: the head keeps to its width.
    await page.setViewportSize({ width: 1024, height: 768 });
    await pickLang(page, 'ja');
    await toggle.click();
    await expect(toggle).toHaveText('チャットに戻る');
    await expect(cleans).toHaveCount(2);
    for (const el of [chat.locator('.chat-head'), cleans.nth(1).getByTestId('archived-thread')]) {
      expect(await el.evaluate((e) => e.scrollWidth <= e.clientWidth), 'nothing sticks out').toBe(true);
    }
    const head = await chat.locator('.chat-head').boundingBox();
    const tb = await toggle.boundingBox();
    expect(tb!.x + tb!.width).toBeLessThanOrEqual(head!.x + head!.width);
    await toggle.click();

    // The CLI prints the same archive; --json is archive.json as stored, valid by its schema.
    const text = cli(['list', '--archived'], wt);
    expect(text).toContain(': 2 thread(s), 4 chat message(s) from 2 clean(s), oldest first');
    expect(text.indexOf(`### ${first} · resolved · ${CALC}:9-11`)).toBeLessThan(text.indexOf(`### ${second} · resolved · build.gradle.kts (file)`));
    const stored = readFileSync(archivePath, 'utf8');
    const json = cli(['list', '--archived', '--json'], wt);
    expect(json).toBe(`${stored}\n`);
    const ajv = new Ajv2020({ allErrors: true, strict: true });
    ajv.addSchema(schema('comments-v2.schema.json'));
    const validate = ajv.compile(schema('archive-v2.schema.json'));
    expect(validate(JSON.parse(json)), JSON.stringify(validate.errors)).toBe(true);

    // A malformed archive: the view says why, and the chat still works.
    writeFileSync(archivePath, '{not json');
    await toggle.click();
    await expect(chat.getByTestId('archive-error')).toContainText('archive.json');
    await toggle.click();
    await expect(chat.getByTestId('chat-msg')).toHaveText([/Still waiting/]);
    writeFileSync(archivePath, stored);

    // An answer that comes while the archive is shown isn't seen: closed from there, the chat
    // button counts it, and it is seen once the chat is shown.
    const button = page.locator('header .chat-toggle');
    const badge = button.locator('.badge-cnt');
    await toggle.click();
    await expect(toggle).toHaveAttribute('aria-pressed', 'true');
    const polled = page.waitForResponse(async (r) => r.url().includes(`${prefix}/api/comments`) && (await r.text()).includes('Answered while archived'));
    cli(['chat', '-m', 'Answered while archived'], wt);
    await polled;
    await button.click();
    await expect(chat).toBeHidden();
    await expect(badge).toHaveText('1');
    await button.click();
    await expect(chat.getByTestId('chat-msg')).toHaveText([/Still waiting/, /Answered while archived/]);
    await expect(badge).toHaveCount(0);

    // Back from an archive long enough to scroll, a long chat is at its end again, as it opens.
    await page.setViewportSize({ width: 1024, height: 500 });
    for (let i = 1; i <= 12; i++) await api('/api/chat', { body: `Long chat ${i}\n\nwith a second paragraph` }, prefix);
    const log = chat.getByTestId('chat-log');
    const atEnd = () => log.evaluate((e) => e.scrollHeight > e.clientHeight && e.scrollHeight - e.scrollTop - e.clientHeight < 2);
    await expect(chat.getByTestId('chat-msg').last()).toContainText('Long chat 12');
    await expect.poll(atEnd).toBe(true);
    await toggle.click();
    await expect(cleans).toHaveCount(2);
    expect(await log.evaluate((e) => e.scrollHeight - e.clientHeight), 'the archive scrolls').toBeGreaterThan(80);
    await toggle.click();
    await expect(chat.getByTestId('chat-msg').last()).toContainText('Long chat 12');
    await expect.poll(atEnd).toBe(true);
  } finally {
    cli(['detach', '--port', port], wt);
    git('worktree', 'remove', '--force', wt);
    git('branch', '-D', 'archive-view');
  }
});

test('asking in the chat from a comment form goes back from the archive to the chat', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  await page.locator('header .chat-toggle').click();
  const chat = page.getByTestId('chat');
  const toggle = chat.getByTestId('archive-toggle');
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(chat.getByTestId('chat-input')).toHaveCount(0);

  const calc = file(page, CALC);
  const row = calc.locator('tr.ln[data-n="21"]');
  await row.hover();
  await row.locator('.addc').last().click();
  const form = calc.getByTestId('comment-form');
  await form.locator('textarea').fill('Is this rounded?');
  await form.getByRole('button', { name: '在聊天中提问' }).click();
  await expect(form).toHaveCount(0);

  // The chat again, with the reference and the text to send.
  await expect(toggle).toHaveAttribute('aria-pressed', 'false');
  await expect(toggle).toHaveText('已归档');
  await expect(chat.locator('.compose .ref-chip')).toContainText(`${CALC}:21`);
  await expect(chat.getByTestId('chat-input')).toHaveValue('Is this rounded?');
  // Shown again with the same reference still there, the archive stays.
  await toggle.click();
  await expect(toggle).toHaveAttribute('aria-pressed', 'true');
  await expect(chat.getByTestId('archive')).toBeVisible();
});
