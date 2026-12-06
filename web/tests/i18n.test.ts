import { afterEach, describe, expect, it, vi } from 'vitest';
import { dicts, format, fromBrowser, LANGS } from '../src/lib/i18n/index.svelte';

const placeholders = (v: string | [string, string]) =>
  [...new Set((Array.isArray(v) ? v.join(' ') : v).match(/\{\w+\}/g) ?? [])].sort();

describe('dictionaries', () => {
  it('have exactly the same keys in zh and en', () => {
    expect(Object.keys(dicts.en).sort()).toEqual(Object.keys(dicts.zh).sort());
  });

  it('have exactly the same keys in ja as in zh and en', () => {
    expect(Object.keys(dicts.ja).sort()).toEqual(Object.keys(dicts.zh).sort());
    expect(Object.keys(dicts.ja).sort()).toEqual(Object.keys(dicts.en).sort());
  });

  it('use the same placeholders for each key, and no empty strings', () => {
    for (const key of Object.keys(dicts.zh) as (keyof typeof dicts.zh)[]) {
      for (const lang of LANGS) {
        expect(placeholders(dicts[lang][key]), `${lang} ${key}`).toEqual(placeholders(dicts.zh[key]));
        for (const v of [dicts[lang][key]].flat()) expect(v.trim(), `${lang} ${key}`).not.toBe('');
      }
    }
  });

  it('keep Chinese and Japanese out of the English dictionary (except the language names)', () => {
    for (const [key, v] of Object.entries(dicts.en)) {
      if (key === 'lang.zh' || key === 'lang.ja') continue;
      expect([v].flat().join(' '), key).not.toMatch(/[　-鿿＀-￯]/);
    }
  });

  it('name each language in itself, the same in every dictionary', () => {
    for (const lang of LANGS) {
      expect([dicts[lang]['lang.zh'], dicts[lang]['lang.en'], dicts[lang]['lang.ja']]).toEqual(['中文', 'English', '日本語']);
    }
  });
});

describe('format', () => {
  it('fills parameters and picks plurals', () => {
    expect(format('en', 'nFiles', { n: 1 })).toBe('1 file');
    expect(format('en', 'nFiles', { n: 1200 })).toBe('1,200 files');
    expect(format('zh', 'nFiles', { n: 2 })).toBe('2 个文件');
    expect(format('ja', 'nFiles', { n: 1200 })).toBe('1,200 ファイル');
    expect(format('en', 'banner.madeComment', { loc: 'a.kt:3' })).toContain('on a.kt:3.');
  });
});

describe('fromBrowser', () => {
  it('picks the first of the browser languages the UI has, else English', () => {
    expect(fromBrowser(['ja-JP'])).toBe('ja');
    expect(fromBrowser(['ja'])).toBe('ja');
    expect(fromBrowser(['zh-CN'])).toBe('zh');
    expect(fromBrowser(['zh-TW', 'en'])).toBe('zh');
    expect(fromBrowser(['en-US'])).toBe('en');
    expect(fromBrowser(['fr-FR'])).toBe('en');
    expect(fromBrowser([])).toBe('en');
    expect(fromBrowser(['fr-FR', 'ja-JP', 'zh-CN'])).toBe('ja');
    expect(fromBrowser(['de', 'ZH_cn'])).toBe('zh');
    expect(fromBrowser(['en-GB', 'ja'])).toBe('en');
    expect(fromBrowser(['jav'])).toBe('en'); // Javanese, not Japanese
  });
});

describe('i18n language changes', () => {
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage');

  // A fresh i18n module for browser languages that the test can change, with localStorage
  // blocked: reading it throws, as when the browser blocks site data.
  async function load(languages: string[]) {
    vi.stubGlobal('window', new EventTarget());
    vi.stubGlobal('navigator', { get languages() { return languages; }, language: languages[0] });
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      get() {
        throw new DOMException('blocked', 'SecurityError');
      },
    });
    vi.resetModules();
    return (await import('../src/lib/i18n/index.svelte')).i18n;
  }

  afterEach(() => {
    if (original) Object.defineProperty(globalThis, 'localStorage', original);
    else delete (globalThis as { localStorage?: unknown }).localStorage;
    vi.unstubAllGlobals();
    vi.resetModules();
  });

  it('follow the browser until the user picks', async () => {
    const languages = ['ja-JP'];
    const i18n = await load(languages);
    expect(i18n.lang).toBe('ja');
    languages.splice(0, 1, 'zh-CN');
    window.dispatchEvent(new Event('languagechange'));
    expect(i18n.lang).toBe('zh');
  });

  it('keep the pick when localStorage is blocked', async () => {
    const languages = ['ja-JP'];
    const i18n = await load(languages);
    i18n.set('en');
    languages.splice(0, 1, 'zh-CN');
    window.dispatchEvent(new Event('languagechange'));
    expect(i18n.lang).toBe('en');
  });
});
