// The chat: the reviewer sends, the agent answers from the terminal with suggestions, and a chat
// message about some lines becomes a review comment.
import { expect, test } from '@playwright/test';
import { CALC, cli, file, open, setMode } from './helpers';

test('send, get an answer with suggestions, follow one', async ({ page }) => {
  await open(page);
  await page.locator('body').press('c');
  const chat = page.getByTestId('chat');
  await expect(chat).toBeVisible();
  const input = chat.getByTestId('chat-input');
  await input.fill('Why split the bill in cents?');
  await input.press('Enter');
  await expect(chat.getByTestId('chat-msg').filter({ hasText: 'Why split the bill in cents?' })).toBeVisible();
  await expect(chat.getByText('没有 agent 在线。请让 agent 查看 local-review。')).toBeVisible();

  cli(['chat', '-m', 'Cents keep it **exact**: no rounding drift.', '--suggest', 'Add a test for 3 people', '--suggest', 'Use `BigDecimal` all the way']);
  const answer = chat.getByTestId('chat-msg').filter({ hasText: 'no rounding drift' });
  await expect(answer).toBeVisible({ timeout: 2000 });
  await expect(answer.locator('strong')).toHaveText('exact');
  const suggestions = answer.getByTestId('suggestion');
  await expect(suggestions).toHaveCount(2, { timeout: 2000 });
  await expect(suggestions.nth(1).locator('code')).toHaveText('BigDecimal');

  await suggestions.first().click();
  await expect(chat.getByTestId('chat-msg').last()).toContainText('Add a test for 3 people');
  await expect(answer.getByTestId('suggestion')).toHaveCount(0); // only the last answer offers them
});

test('ask in chat about lines, then make it a review comment', async ({ page }) => {
  await open(page);
  await setMode(page, 'branch');
  const calc = file(page, CALC);
  const row = calc.locator('tr.ln[data-n="21"]');
  await row.hover();
  await row.locator('.addc').last().click();
  await calc.getByTestId('comment-form').locator('textarea').fill('Could extra be negative?');
  await calc.getByTestId('comment-form').getByRole('button', { name: '在聊天中提问' }).click();

  const chat = page.getByTestId('chat');
  await expect(chat.locator('.compose .ref-chip')).toContainText(`${CALC}:21`);
  await expect(chat.getByTestId('chat-input')).toHaveValue('Could extra be negative?');
  await chat.getByRole('button', { name: '发送' }).click();
  const msg = chat.getByTestId('chat-msg').filter({ hasText: 'Could extra be negative?' });
  await expect(msg.locator('.ref-chip')).toContainText(`${CALC}:21`);

  await msg.getByRole('button', { name: '转为 review 评论' }).click();
  await expect(page.getByText(`已在 ${CALC}:21 添加一条 review 评论草稿。`)).toBeVisible();
  const thread = calc.locator('tr.ln[data-n="21"] + tr.thread-row').getByTestId('thread');
  await expect(thread).toContainText('Could extra be negative?');
  await expect(thread).toHaveAttribute('data-status', 'draft');

  // The chip jumps back to the lines.
  await msg.locator('.ref-chip').click();
  await expect(calc.locator('tr.ln[data-n="21"]')).toHaveClass(/sel/);
});

test('the chat button names the unread count while the chat is closed', async ({ page }) => {
  await open(page); // a new page has seen none of the agent's answers, such as the one above
  const button = page.locator('header .chat-toggle');
  const badge = button.locator('.badge-cnt');
  await expect(badge).toHaveText(/^\d+$/);
  await expect(button).toHaveAccessibleName(`聊天 ${await badge.textContent()}`);
  await button.click();
  await expect(page.getByTestId('chat')).toBeVisible();
  await expect(badge).toHaveCount(0);
  await expect(button).toHaveAccessibleName('聊天');
  await button.click();
  await expect(page.getByTestId('chat')).toBeHidden();
  await expect(button).toHaveAccessibleName('聊天');
});
