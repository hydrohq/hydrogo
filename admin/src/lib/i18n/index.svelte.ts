import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { en, type MessageKey } from './en';
import { tr } from './tr';

export type Locale =
  | 'en'
  | 'tr'
  | 'de'
  | 'es'
  | 'fr'
  | 'pt'
  | 'it'
  | 'nl'
  | 'ja'
  | 'zh'
  | 'ko'
  | 'ru'
  | 'ar';
export type { MessageKey };

export interface LocaleInfo {
  code: Locale;
  nativeName: string;
  dir: 'ltr' | 'rtl';
  bcp47: string;
}

export const LOCALES: readonly LocaleInfo[] = [
  { code: 'en', nativeName: 'English', dir: 'ltr', bcp47: 'en-US' },
  { code: 'tr', nativeName: 'Türkçe', dir: 'ltr', bcp47: 'tr-TR' },
  { code: 'de', nativeName: 'Deutsch', dir: 'ltr', bcp47: 'de-DE' },
  { code: 'es', nativeName: 'Español', dir: 'ltr', bcp47: 'es-ES' },
  { code: 'fr', nativeName: 'Français', dir: 'ltr', bcp47: 'fr-FR' },
  { code: 'pt', nativeName: 'Português', dir: 'ltr', bcp47: 'pt-BR' },
  { code: 'it', nativeName: 'Italiano', dir: 'ltr', bcp47: 'it-IT' },
  { code: 'nl', nativeName: 'Nederlands', dir: 'ltr', bcp47: 'nl-NL' },
  { code: 'ja', nativeName: '日本語', dir: 'ltr', bcp47: 'ja-JP' },
  { code: 'zh', nativeName: '简体中文', dir: 'ltr', bcp47: 'zh-CN' },
  { code: 'ko', nativeName: '한국어', dir: 'ltr', bcp47: 'ko-KR' },
  { code: 'ru', nativeName: 'Русский', dir: 'ltr', bcp47: 'ru-RU' },
  { code: 'ar', nativeName: 'العربية', dir: 'rtl', bcp47: 'ar-SA' },
];

export const SUPPORTED_LOCALES: readonly Locale[] = LOCALES.map((l) => l.code);

const localeMap = new Map<Locale, LocaleInfo>(LOCALES.map((l) => [l.code, l]));

export function getLocaleInfo(code: Locale): LocaleInfo {
  return localeMap.get(code) ?? LOCALES[0];
}

export function isRTLLocale(code: Locale): boolean {
  return getLocaleInfo(code).dir === 'rtl';
}

const localeLoaders: Partial<Record<Locale, () => Promise<{ default: Record<MessageKey, string> }>>> = {
  de: () => import('./locales/de.json'),
  es: () => import('./locales/es.json'),
  fr: () => import('./locales/fr.json'),
  pt: () => import('./locales/pt.json'),
  it: () => import('./locales/it.json'),
  nl: () => import('./locales/nl.json'),
  ja: () => import('./locales/ja.json'),
  zh: () => import('./locales/zh.json'),
  ko: () => import('./locales/ko.json'),
  ru: () => import('./locales/ru.json'),
  ar: () => import('./locales/ar.json'),
};

const LAST_USED_KEY = 'hydro.admin.locale';
const userKey = (userId: string) => `${LAST_USED_KEY}.${userId}`;

export function isLocale(value: unknown): value is Locale {
  return typeof value === 'string' && (SUPPORTED_LOCALES as readonly string[]).includes(value);
}

function read(key: string): string | null {
  try {
    return typeof localStorage === 'undefined' ? null : localStorage.getItem(key);
  } catch {
    return null;
  }
}

function write(key: string, value: string | null) {
  try {
    if (typeof localStorage === 'undefined') return;
    if (value === null) localStorage.removeItem(key);
    else localStorage.setItem(key, value);
  } catch {
    /* storage unavailable: the choice then lasts for this page load only */
  }
}

function browserLocale(): Locale {
  const preferred = typeof navigator === 'undefined' ? '' : (navigator.language || '').toLowerCase();
  const primary = preferred.split(/[-_]/)[0];
  return isLocale(primary) ? primary : 'en';
}

/**
 * Resolves the admin language: the signed-in user's own choice, else the
 * project default an admin set in Site settings, else the browser's language.
 */
export function resolveLocale(userChoice: string | null, projectDefault: string | null | undefined): Locale {
  if (isLocale(userChoice)) return userChoice;
  if (isLocale(projectDefault)) return projectDefault;
  return browserLocale();
}

/**
 * The signed-in user's saved language: the server's copy wins, the value this
 * browser remembered is the fallback, and null means "follow the project default".
 */
export function pickUserChoice(serverValue: unknown, storedValue: unknown): Locale | null {
  if (isLocale(serverValue)) return serverValue;
  if (isLocale(storedValue)) return storedValue;
  return null;
}

export function interpolate(message: string, params?: Record<string, string | number>): string {
  if (!params) return message;
  return message.replace(/\{(\w+)\}/g, (whole, name) => (name in params ? String(params[name]) : whole));
}

class I18nState {
  locale = $state<Locale>('en');
  /** The signed-in user's own choice; null means "follow the project default". */
  userChoice = $state<Locale | null>(null);
  projectDefault = $state<Locale | null>(null);
  private loadedCatalogs = $state<Partial<Record<Locale, Record<MessageKey, string>>>>({ en, tr });
  private extensionCatalogs = $state<Record<string, Record<string, string>>>({});
  private pendingLoads = new Map<Locale, Promise<void>>();
  private userId = '';

  constructor() {
    const last = read(LAST_USED_KEY);
    this.locale = resolveLocale(last, null);
    this.apply();
    void this.ensureLocaleLoaded(this.locale);
  }

  async ensureLocaleLoaded(locale: Locale): Promise<void> {
    if (this.loadedCatalogs[locale]) return;
    const inflight = this.pendingLoads.get(locale);
    if (inflight) return inflight;
    const loader = localeLoaders[locale];
    if (!loader) return;
    const task = loader()
      .then((mod) => {
        this.loadedCatalogs = { ...this.loadedCatalogs, [locale]: mod.default };
      })
      .catch(() => {
        /* fallback to English catalog if chunk fails to load */
      })
      .finally(() => {
        this.pendingLoads.delete(locale);
      });
    this.pendingLoads.set(locale, task);
    return task;
  }

  /**
   * Call once the user and the project default are known. The language saved
   * on the server (from /me) is preferred, then this browser's remembered one.
   */
  init(userId: string, projectDefault: string | null | undefined, serverLocale: string | null | undefined = auth.serverLocale) {
    this.userId = userId;
    this.projectDefault = isLocale(projectDefault) ? projectDefault : null;
    const stored = userId ? read(userKey(userId)) : null;
    this.userChoice = pickUserChoice(serverLocale, stored);
    if (userId && this.userChoice && this.userChoice !== stored) write(userKey(userId), this.userChoice);
    this.locale = resolveLocale(this.userChoice, this.projectDefault);
    this.apply();
    void this.ensureLocaleLoaded(this.locale);
  }

  t(key: MessageKey, params?: Record<string, string | number>): string {
    const catalog = this.loadedCatalogs[this.locale];
    return interpolate(catalog?.[key] ?? en[key] ?? this.extensionCatalogs[this.locale]?.[key] ?? this.extensionCatalogs.en?.[key] ?? key, params);
  }

  /** Translate a built-in key or an extension-registered custom key reactively. */
  tKey(key: string, params?: Record<string, string | number>): string {
    const core = this.loadedCatalogs[this.locale]?.[key as MessageKey] ?? en[key as MessageKey];
    if (core !== undefined) return interpolate(core, params);
    const ext = this.extensionCatalogs[this.locale]?.[key] ?? this.extensionCatalogs.en?.[key];
    return interpolate(ext ?? key, params);
  }

  /** Register custom plugin/extension translations for one locale without overriding core keys. */
  registerMessages(locale: string, messages: Record<string, string>): void {
    const loc = locale.trim().toLowerCase();
    if (!loc || !messages || typeof messages !== 'object') return;
    const prev = this.extensionCatalogs[loc] ?? {};
    this.extensionCatalogs = {
      ...this.extensionCatalogs,
      [loc]: { ...prev, ...messages },
    };
  }

  /** Sets (or, with null, clears) the signed-in user's own language. */
  async setUserLocale(choice: Locale | null) {
    this.userChoice = choice;
    if (this.userId) write(userKey(this.userId), choice);
    const nextLocale = resolveLocale(choice, this.projectDefault);
    await this.ensureLocaleLoaded(nextLocale);
    this.locale = nextLocale;
    write(LAST_USED_KEY, this.locale);
    this.apply();
    auth.serverLocale = choice;
    // The server keeps the choice (an empty locale clears it), so it survives a
    // cleared browser and server-rendered admin messages match.
    try {
      await api.put('/api/v1/admin/account/locale', { locale: choice ?? '' });
    } catch {
      /* the browser already switched; the server copy is a convenience */
    }
  }

  /** Called after an admin saved a new project default. */
  setProjectDefault(value: Locale) {
    this.projectDefault = value;
    this.locale = resolveLocale(this.userChoice, value);
    this.apply();
    void this.ensureLocaleLoaded(this.locale);
  }

  private apply() {
    if (typeof document !== 'undefined') {
      document.documentElement.lang = this.locale;
      document.documentElement.dir = isRTLLocale(this.locale) ? 'rtl' : 'ltr';
    }
  }
}

export const i18n = new I18nState();

/** Translate a key in the active admin language. Reactive inside templates. */
export function t(key: MessageKey, params?: Record<string, string | number>): string {
  return i18n.t(key, params);
}

/** Translate a built-in or extension-registered key in the active admin language. */
export function tKey(key: string, params?: Record<string, string | number>): string {
  return i18n.tKey(key, params);
}

/** Register custom extension translations for a locale (e.g. 'en', 'tr', 'de'). */
export function registerMessages(locale: string, messages: Record<string, string>): void {
  i18n.registerMessages(locale, messages);
}
