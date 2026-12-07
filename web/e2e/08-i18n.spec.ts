// The interface language: the browser's until the user picks one (the config makes the browser
// Chinese), Chinese, English or Japanese on request, remembered; and after a switch no string of
// another language is left on the page. Text that comes from the repository or the agent (code,
// paths, commit subjects, comment bodies) is marked data-content and not checked.
import { expect, test, type Browser, type BrowserContextOptions, type Page } from '@playwright/test';
import { en } from '../src/lib/i18n/en';
import { ja } from '../src/lib/i18n/ja';
import { zh, type Dict } from '../src/lib/i18n/zh';
import { CALC, env, file, open, pickLang, setMode } from './helpers';

const CJK = /[　-鿿＀-￯]/;
const KANA = /[぀-ヿ]/;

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

/** Words that only the English dictionary has, to look for on a page in another language. */
function englishOnly(other: Dict): RegExp[] {
  const otherText = Object.values(other).flat().join(' ');
  const words = new Set<string>();
  for (const v of Object.values(en).flat()) {
    for (const w of v.replace(/\{\w+\}/g, ' ').match(/[A-Za-z][A-Za-z']{3,}/g) ?? []) {
      if (!otherText.includes(w)) words.add(w);
    }
  }
  return [...words].map((w) => new RegExp(`\\b${w}\\b`));
}

/** The Chinese dictionary's entries (without parameters) that Japanese doesn't use as they are. */
function chineseOnly(): Set<string> {
  const jaValues = new Set(Object.values(ja).flat());
  return new Set(Object.values(zh).flat().filter((v) => !v.includes('{') && !jaValues.has(v)));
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

/** The Refresh button in each language, to tell which one the page shows. */
const REFRESH = { zh: '刷新', en: 'Refresh', ja: '更新' } as const;
const HTML_LANG = { zh: 'zh-CN', en: 'en', ja: 'ja' } as const;
/** Each language's name, as the switcher shows it. */
const NAME = { zh: '中文', en: 'English', ja: '日本語' } as const;
type Lang = keyof typeof REFRESH;

async function expectLang(page: Page, lang: Lang) {
  await expect(page.locator('html')).toHaveAttribute('lang', HTML_LANG[lang]);
  await expect(page.getByRole('button', { name: REFRESH[lang], exact: true })).toBeVisible();
  await expect(page.getByTestId('lang')).toHaveText(NAME[lang]);
  await expect(page.getByTestId(`lang-${lang}`)).toHaveAttribute('aria-checked', 'true');
}

test('Chinese for a Chinese browser, English on request, nothing of the other left', async ({ page }) => {
  await open(page);
  await expect(page.locator('html')).toHaveAttribute('lang', 'zh-CN');
  await expect(page.getByRole('button', { name: '刷新' })).toBeVisible();
  await showEverything(page);
  const english = englishOnly(zh);
  const zhText = await uiText(page);
  expect(zhText.filter((s) => english.some((re) => re.test(s)))).toEqual([]);
  // The check sees the UI: plenty of Chinese now, plenty of English-only words after the switch.
  expect(zhText.filter((s) => /[一-鿿]/.test(s)).length).toBeGreaterThan(40);

  await pickLang(page, 'en');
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
  await pickLang(page, 'zh');
  await expect(page.getByRole('button', { name: '刷新' })).toBeVisible();
  expect((await uiText(page)).filter((s) => english.some((re) => re.test(s)))).toEqual([]);
});

test('Japanese on request, nothing English or Chinese left, remembered; back to Chinese and English', async ({ page }) => {
  await open(page);
  await expectLang(page, 'zh');

  await pickLang(page, 'ja');
  await expectLang(page, 'ja');
  await showEverything(page);
  const english = englishOnly(ja);
  const chinese = chineseOnly();
  // File names in the tree and the file headers aren't marked as content (stack.conf, say).
  const check = async () => {
    const text = (await uiText(page)).filter((s) => !/^[\w.-]+\.\w+$/.test(s));
    expect(text.filter((s) => english.some((re) => re.test(s)))).toEqual([]);
    expect(text.filter((s) => chinese.has(s))).toEqual([]);
    return text;
  };
  // The check sees the UI: plenty of Japanese (kana) on it.
  expect((await check()).filter((s) => KANA.test(s)).length).toBeGreaterThan(40);

  // Snapshot mode too.
  await page.getByRole('button', { name: 'スナップショット', exact: true }).click();
  await page.locator(`aside [data-path="${CALC}"]`).click();
  await expect(page.getByTestId('viewer')).toBeVisible();
  await check();

  // Remembered across reloads.
  await page.reload();
  await expectLang(page, 'ja');
  await check();

  // Back to Chinese, then English.
  await pickLang(page, 'zh');
  await expectLang(page, 'zh');
  expect((await uiText(page)).filter((s) => KANA.test(s))).toEqual([]);
  await pickLang(page, 'en');
  await expectLang(page, 'en');
  expect((await uiText(page)).filter((s) => CJK.test(s))).toEqual([]);
  await page.reload();
  await expectLang(page, 'en');
});

test('the switcher: one button with the language, a menu of all three, by mouse or keyboard', async ({ page }) => {
  await open(page);
  const button = page.getByTestId('lang');
  const menu = page.getByRole('menu', { name: '界面语言' });
  const item = (lang: Lang) => page.getByTestId(`lang-${lang}`);
  await expect(button).toHaveText('中文');
  await expect(menu).toBeHidden();

  // The mouse: open, see all three (the current one checked), click elsewhere to close.
  await button.click();
  await expect(menu.getByRole('menuitemradio')).toHaveText(['中文', 'English', '日本語']);
  await expect(item('zh')).toHaveAttribute('aria-checked', 'true');
  await expect(item('en')).toHaveAttribute('aria-checked', 'false');
  await page.locator('main').click({ position: { x: 5, y: 5 } });
  await expect(menu).toBeHidden();

  // The keyboard: the arrow keys open the menu on the current language and move through it,
  // Enter picks, and the focus goes back to the button.
  await button.focus();
  await page.keyboard.press('ArrowDown');
  await expect(item('zh')).toBeFocused();
  await page.keyboard.press('ArrowDown');
  await expect(item('en')).toBeFocused();
  await page.keyboard.press('Enter');
  await expectLang(page, 'en');
  await expect(menu).toBeHidden();
  await expect(button).toBeFocused();

  // Enter opens it too; End and Home jump; Escape closes it, changing nothing.
  await page.keyboard.press('Enter');
  await expect(page.getByRole('menu', { name: 'Interface language' })).toBeVisible();
  await page.keyboard.press('ArrowDown');
  await expect(item('en')).toBeFocused();
  await page.keyboard.press('End');
  await expect(item('ja')).toBeFocused();
  await page.keyboard.press('Home');
  await expect(item('zh')).toBeFocused();
  await page.keyboard.press('Escape');
  await expect(page.getByRole('menu')).toBeHidden();
  await expect(button).toBeFocused();
  await expectLang(page, 'en');

  // Up from the button starts on the current language too; Space picks.
  await page.keyboard.press('ArrowUp');
  await expect(item('en')).toBeFocused();
  await page.keyboard.press('ArrowUp');
  await expect(item('zh')).toBeFocused();
  await page.keyboard.press('Space');
  await expectLang(page, 'zh');
  await expect(button).toBeFocused();
});

/** A new browser with these languages, and the localStorage of an earlier one if given. */
async function browserIn(browser: Browser, locale: string, storageState?: BrowserContextOptions['storageState']) {
  const context = await browser.newContext({ locale, storageState });
  const page = await context.newPage();
  await open(page);
  return page;
}

test('without a pick, the language follows the browser: ja, zh, en, else English', async ({ browser }) => {
  for (const [locale, lang] of [['ja-JP', 'ja'], ['zh-CN', 'zh'], ['en-US', 'en'], ['fr-FR', 'en']] as const) {
    const page = await browserIn(browser, locale);
    expect(await page.evaluate(() => navigator.languages[0]), locale).toBe(locale);
    await expectLang(page, lang);
    await page.context().close();
  }
});

test('a pick wins over the browser language, also when the browser language changes', async ({ browser }) => {
  // Picked English in a Japanese browser, then the browser is Chinese (or Japanese again).
  const first = await browserIn(browser, 'ja-JP');
  await expectLang(first, 'ja');
  await pickLang(first, 'en');
  await expectLang(first, 'en');
  const picked = await first.context().storageState();
  await first.context().close();
  for (const locale of ['zh-CN', 'ja-JP', 'fr-FR']) {
    const page = await browserIn(browser, locale, picked);
    await expectLang(page, 'en');
    await page.context().close();
  }

  // Picked Japanese in an English browser.
  const second = await browserIn(browser, 'en-US');
  await pickLang(second, 'ja');
  const pickedJa = await second.context().storageState();
  await second.context().close();
  const page = await browserIn(browser, 'zh-CN', pickedJa);
  await expectLang(page, 'ja');
  await page.context().close();
});

test('a language picked before Japanese existed (zh or en) still counts as a pick', async ({ browser }) => {
  for (const [saved, locale] of [['zh', 'en-US'], ['en', 'ja-JP']] as const) {
    const stored = { cookies: [], origins: [{ origin: env.url, localStorage: [{ name: 'lr:lang', value: saved }] }] };
    const page = await browserIn(browser, locale, stored);
    await expectLang(page, saved);
    await page.context().close();
  }
});
