// `local-review clean` archives the answered chat and keeps the unanswered: a page open on the
// worktree shows only what is left once it is served again, still counts the agent's next answer
// as unread, and copes with a chat that starts with a reviewer message or is empty. The archive
// it writes matches docs/schema/archive-v2.schema.json.
import { execFileSync } from 'node:child_process';
import { readFileSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import Ajv2020 from 'ajv/dist/2020.js';
import { expect, test } from '@playwright/test';
import { api, cli, env, open } from './helpers';

const docs = resolve(dirname(fileURLToPath(import.meta.url)), '../../docs/schema');
const schema = (name: string) => JSON.parse(readFileSync(join(docs, name), 'utf8'));

test('after clean the chat shows what is left, and the next answer is unread', async ({ page }) => {
  const port = String(env.port);
  const wt = join(dirname(env.repo), 'tipcalc-clean');
  const git = (...args: string[]) => execFileSync('git', args, { cwd: env.repo, encoding: 'utf8' }).trim();
  git('worktree', 'add', '-q', '-b', 'clean-chat', wt, 'main');
  const serve = () => cli(['serve', '--no-open', '--base', 'main', '--port', port], wt);
  const prefix = '/w/tipcalc-clean';
  try {
    serve();
    await api('/api/chat', { body: 'First question' }, prefix);
    cli(['chat', '-m', 'First answer'], wt);
    await api('/api/chat', { body: 'Second question' }, prefix);

    await open(page, 'tipcalc-clean');
    const button = page.locator('header .chat-toggle');
    const badge = button.locator('.badge-cnt');
    await button.click();
    const chat = page.getByTestId('chat');
    const msgs = chat.getByTestId('chat-msg');
    await expect(msgs).toHaveText([/First question/, /First answer/, /Second question/]);
    await button.click(); // closed, having seen the one answer
    await expect(chat).toBeHidden();
    await expect(badge).toHaveCount(0);

    // clean stops serving the worktree; served again, the page shows what is left.
    expect(cli(['clean', '--port', port], wt)).toContain('Archived 2 chat message(s), kept 1 unanswered.');
    serve();
    cli(['chat', '-m', 'Second answer'], wt);
    await expect(badge).toHaveText('1'); // an answer after the clean is new, though the chat is shorter
    await button.click();
    await expect(msgs).toHaveText([/Second question/, /Second answer/]);
    await expect(badge).toHaveCount(0);

    // A chat that starts with a reviewer message, waiting for an answer.
    await chat.getByTestId('chat-input').fill('Third question');
    await chat.getByTestId('chat-input').press('Enter');
    await expect(msgs).toHaveText([/Second question/, /Second answer/, /Third question/]);
    cli(['clean', '--port', port], wt);
    serve();
    await expect(msgs).toHaveText([/Third question/]);
    await expect(chat.getByText('没有 agent 在线。请让 agent 查看 local-review。')).toBeVisible();

    // --all --force empties it.
    cli(['clean', '--all', '--force', '--port', port], wt);
    serve();
    await expect(msgs).toHaveCount(0);
    await expect(chat.locator('.empty')).toBeVisible();
    cli(['chat', '-m', 'Hello again'], wt);
    await expect(msgs).toHaveText([/Hello again/]);

    const ajv = new Ajv2020({ allErrors: true, strict: true });
    ajv.addSchema(schema('comments-v2.schema.json'));
    const validate = ajv.compile(schema('archive-v2.schema.json'));
    const gitDir = resolve(wt, execFileSync('git', ['rev-parse', '--git-dir'], { cwd: wt, encoding: 'utf8' }).trim());
    const archive = JSON.parse(readFileSync(join(gitDir, 'local-review', 'archive.json'), 'utf8'));
    expect(validate(archive), JSON.stringify(validate.errors)).toBe(true);
    expect(archive.map((e: { body: string }) => e.body)).toEqual(
      ['First question', 'First answer', 'Second question', 'Second answer', 'Third question']);
  } finally {
    cli(['detach', '--port', port], wt);
    git('worktree', 'remove', '--force', wt);
    git('branch', '-D', 'clean-chat');
  }
});
