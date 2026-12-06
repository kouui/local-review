// Interface language: Chinese, English or Japanese. Until the user picks one, it follows the
// browser's languages (navigator.languages); a pick is remembered in localStorage (lr:lang) and
// wins from then on. Every string the UI shows comes from these dictionaries; `t` reads the
// current language, so markup that calls it updates when the language changes.
import { getGlobal, setGlobal } from '../prefs';
import { en } from './en';
import { ja } from './ja';
import { zh, type Dict, type Key } from './zh';

export type Lang = 'zh' | 'en' | 'ja';
export type { Key };

/** The languages in the order the switcher shows them. */
export const LANGS: readonly Lang[] = ['zh', 'en', 'ja'];

export const dicts: Record<Lang, Dict> = { zh, en, ja };

/** BCP 47 tags: for <html lang> and for dates and numbers. */
const HTML_LANG: Record<Lang, string> = { zh: 'zh-CN', en: 'en', ja: 'ja' };
const LOCALE: Record<Lang, string> = { zh: 'zh-CN', en: 'en-US', ja: 'ja-JP' };

export function htmlLang(lang: Lang): string {
  return HTML_LANG[lang];
}

// Holds the user's own pick only (an automatic choice is never stored). Older versions stored
// 'zh' or 'en' here when the user clicked the switcher, so those still count as a pick.
const LANG_KEY = 'lr:lang';

function isLang(v: unknown): v is Lang {
  return typeof v === 'string' && (LANGS as readonly string[]).includes(v);
}

/**
 * The language for the browser's preferred languages, most preferred first: the first one we
 * have (ja*, zh* or en*) wins; English when there is none.
 */
export function fromBrowser(languages: readonly string[]): Lang {
  for (const tag of languages) {
    const primary = tag.toLowerCase().split(/[-_]/)[0];
    if (isLang(primary)) return primary;
  }
  return 'en';
}

function browserLanguages(): readonly string[] {
  if (typeof navigator === 'undefined') return [];
  return navigator.languages?.length ? navigator.languages : [navigator.language ?? ''];
}

/** The user's remembered pick, if any. */
export function chosen(): Lang | null {
  const saved = getGlobal(LANG_KEY);
  return isLang(saved) ? saved : null;
}

class I18n {
  lang = $state<Lang>(chosen() ?? fromBrowser(browserLanguages()));
  // The pick made in this page, kept here too: when localStorage is blocked it is not stored,
  // and chosen() alone would not know about it.
  private picked: Lang | null = null;

  constructor() {
    // Without a pick, follow the browser when its languages change.
    if (typeof window !== 'undefined') {
      window.addEventListener('languagechange', () => {
        if (!this.picked && !chosen()) this.lang = fromBrowser(browserLanguages());
      });
    }
  }

  /** The user's pick: shown now and remembered over the browser's languages. */
  set(lang: Lang) {
    this.lang = lang;
    this.picked = lang;
    setGlobal(LANG_KEY, lang);
  }

  /** BCP 47 locale for dates and numbers. */
  get locale() {
    return LOCALE[this.lang];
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
  const locale = LOCALE[lang];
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
