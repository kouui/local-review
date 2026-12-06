import { describe, expect, it } from 'vitest';
import { dicts, format } from '../src/lib/i18n/index.svelte';

const placeholders = (v: string | [string, string]) =>
  [...new Set((Array.isArray(v) ? v.join(' ') : v).match(/\{\w+\}/g) ?? [])].sort();

describe('dictionaries', () => {
  it('have exactly the same keys in zh and en', () => {
    expect(Object.keys(dicts.en).sort()).toEqual(Object.keys(dicts.zh).sort());
  });

  it('use the same placeholders for each key, and no empty strings', () => {
    for (const key of Object.keys(dicts.zh) as (keyof typeof dicts.zh)[]) {
      expect(placeholders(dicts.en[key]), key).toEqual(placeholders(dicts.zh[key]));
      for (const v of [dicts.zh[key], dicts.en[key]].flat()) expect(v.trim(), key).not.toBe('');
    }
  });

  it('keep Chinese out of the English dictionary (except the language names)', () => {
    for (const [key, v] of Object.entries(dicts.en)) {
      if (key === 'lang.zh') continue;
      expect([v].flat().join(' '), key).not.toMatch(/[　-鿿＀-￯]/);
    }
  });
});

describe('format', () => {
  it('fills parameters and picks plurals', () => {
    expect(format('en', 'nFiles', { n: 1 })).toBe('1 file');
    expect(format('en', 'nFiles', { n: 1200 })).toBe('1,200 files');
    expect(format('zh', 'nFiles', { n: 2 })).toBe('2 个文件');
    expect(format('en', 'banner.madeComment', { loc: 'a.kt:3' })).toContain('on a.kt:3.');
  });
});
