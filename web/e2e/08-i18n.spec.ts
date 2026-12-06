// The interface language: Chinese by default, English on request, remembered; and after a switch
// no string of the other language is left on the page. Text that comes from the repository or the
// agent (code, paths, commit subjects, comment bodies) is marked data-content and not checked.
import { expect, test, type Page } from '@playwright/test';
import { en } from '../src/lib/i18n/en';
import { zh } from '../src/lib/i18n/zh';
import { CALC, file, open, setMode } from './helpers';

const CJK = /[\u3000-\u9fff\uff00-\uffef]/;

/** Visible UI text and title/placeholder/aria-label attributes, minus repository content. */
async function uiText(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const SKIP = '[data-content], [data-ui], [data-i18n-exempt], td.code, td.num, tr.hunk, pre, code';
    const skipped = (el: Element | null) => {
      const m = el?.closest(SKIP);
      return !!m && !m.matches('[data-ui]');
    };
    const out: string[] = [];
    const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
    for (let n = walker.nextNode(); n; n = walker.nextNode()) {
      const el = n.parentElement;
      const text = n.textContent?.trim();
      if (!text || !el || skipped(el) || !el.checkVisibility()) continue;
      out.push(text);
    }
    for (const el of document.body.querySelectorAll('[title], [placeholder], [aria-label]')) {
      if (skipped(el)) continue;
      for (const a of ['title', 'placeholder', 'aria-label']) {
        const v = el.getAttribute(a);
        if (v) out.push(v);
      }
    }
    for (const o of document.querySelectorAll('option')) if (!skipped(o)) out.push(o.textContent!.trim());
    return out;
  });
}

/** Words that only the English dictionary has, to look for on the Chinese page. */
function englishOnly(): RegExp[] {
  const zhText = Object.values(zh).flat().join(' ');
  const words = new Set<string>();
  for (const v of Object.values(en).flat()) {
    for (const w of v.replace(/\{\w+\}/g, ' ').match(/[A-Za-z][A-Za-z']{3,}/g) ?? []) {
      if (!zhText.includes(w)) words.add(w);
    }
  }
  return [...words].map((w) => new RegExp(`\\b${w}\\b`));
}

/** Shows as much of the UI as possible: options, chat, a comment form, a thread, the tree. */
async function showEverything(page: Page) {
  await setMode(page, 'branch');
  const calc = file(page, CALC);
  const row = calc.locator('tr.ln[data-n="10"]');
  await row.hover();
  await row.locator('.addc').last().click();
  await expect(calc.getByTestId('comment-form')).toBeVisible();
  if (!(await page.getByTestId('chat').isVisible())) await page.locator('header .chat-toggle').click();
  await page.locator('details.opts > summary').click();
}

test('Chinese by default, English on request, nothing of the other left', async ({ page }) => {
  await open(page);
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await expect(page.getByRole('button', { name: '刷新' })).toBeVisible();
  await showEverything(page);
  const english = englishOnly();
  const zhText = await uiText(page);
  expect(zhText.filter((s) => english.some((re) => re.test(s)))).toEqual([]);
  // The check sees the UI: plenty of Chinese now, plenty of English-only words after the switch.
  expect(zhText.filter((s) => /[\u4e00-\u9fff]/.test(s)).length).toBeGreaterThan(40);

  await page.getByTestId('lang-en').click();
  await expect(page.locator('html')).toHaveAttribute('lang', 'en');
  await expect(page.getByRole('button', { name: 'Refresh' })).toBeVisible();
  await page.locator('details.opts > summary').click(); // the click outside closed it
  const enText = await uiText(page);
  expect(enText.filter((s) => CJK.test(s))).toEqual([]);
  expect(enText.filter((s) => english.some((re) => re.test(s))).length).toBeGreaterThan(40);

  // Snapshot mode too.
  await page.getByRole('button', { name: 'Snapshot', exact: true }).click();
  await page.locator(`aside [data-path="${CALC}"]`).click();
  await expect(page.getByTestId('viewer')).toBeVisible();
  expect((await uiText(page)).filter((s) => CJK.test(s))).toEqual([]);

  // Remembered across reloads; back to Chinese.
  await page.reload();
  await expect(page.getByRole('button', { name: 'Refresh' })).toBeVisible();
  await page.getByTestId('lang-zh').click();
  await expect(page.getByRole('button', { name: '刷新' })).toBeVisible();
  expect((await uiText(page)).filter((s) => english.some((re) => re.test(s)))).toEqual([]);
});
