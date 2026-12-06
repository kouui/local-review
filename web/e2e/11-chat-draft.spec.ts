// What the reviewer types while a chat message is still going out is kept, not cleared with it.
import { expect, test } from '@playwright/test';
import { open } from './helpers';

test('typing while a message is sending keeps the new draft', async ({ page }) => {
  await open(page);
  await page.locator('body').press('c');
  const chat = page.getByTestId('chat');
  const input = chat.getByTestId('chat-input');

  // Hold the POST until the reviewer has started on the next message.
  let release!: () => void;
  const held = new Promise<void>((ok) => (release = ok));
  await page.route('**/api/chat', async (route) => {
    await held;
    await route.continue();
  });
  await input.fill('First message, sent');
  await input.press('Enter');
  await input.fill('Second thought, still typing');
  release();

  await expect(chat.getByTestId('chat-msg').filter({ hasText: 'First message, sent' })).toBeVisible();
  await expect(input).toHaveValue('Second thought, still typing');

  // An untouched box is still cleared once its message is sent.
  await page.unroute('**/api/chat');
  await input.press('Enter');
  await expect(chat.getByTestId('chat-msg').filter({ hasText: 'Second thought, still typing' })).toBeVisible();
  await expect(input).toHaveValue('');
});
