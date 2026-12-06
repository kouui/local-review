// Interface language: Chinese (the default) or English, remembered in localStorage. Every string
// the UI shows comes from these dictionaries; `t` reads the current language, so markup that
// calls it updates when the language changes.
import { getGlobal, setGlobal } from '../prefs';
import { en } from './en';
import { zh, type Dict, type Key } from './zh';

export type Lang = 'zh' | 'en';
export type { Key };

export const dicts: Record<Lang, Dict> = { zh, en };

const LANG_KEY = 'lr:lang';

function initial(): Lang {
  const saved = getGlobal(LANG_KEY);
  return saved === 'en' || saved === 'zh' ? saved : 'zh';
}

class I18n {
  lang = $state<Lang>(initial());

  set(lang: Lang) {
    this.lang = lang;
    setGlobal(LANG_KEY, lang);
    if (typeof document !== 'undefined') document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
  }

  /** BCP 47 locale for dates and numbers. */
  get locale() {
    return this.lang === 'zh' ? 'zh-CN' : 'en-US';
  }
}

export const i18n = new I18n();

export type Params = Record<string, string | number>;

/**
 * Formats a dictionary entry. `{name}` is replaced by params.name (numbers are formatted for the
 * language). An entry may be a [one, other] pair, chosen by params.n.
 */
export function format(lang: Lang, key: Key, params: Params = {}): string {
  const entry = dicts[lang][key] ?? key;
  const text = Array.isArray(entry) ? entry[params.n === 1 ? 0 : 1] : entry;
  const locale = lang === 'zh' ? 'zh-CN' : 'en-US';
  return text.replace(/\{(\w+)\}/g, (m, name: string) => {
    const v = params[name];
    if (v === undefined) return m;
    return typeof v === 'number' ? v.toLocaleString(locale) : v;
  });
}

export function t(key: Key, params?: Params): string {
  return format(i18n.lang, key, params);
}

/** Whether a key exists, for keys built from data (a file status, say). */
export function has(key: string): key is Key {
  return key in dicts.zh;
}

/** A short local date and time, e.g. "Dec 6, 3:04 PM" / "12月6日 15:04". */
export function when(iso: string | null | undefined): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleString(i18n.locale, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
}
