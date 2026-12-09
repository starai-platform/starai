"use client";

import { BUILTIN_LANGUAGE_META, BUILTIN_KEY_TRANSLATIONS } from "./builtins";
import { sourceTranslationKey, translateBuiltinSource, interpolate, usableTranslation, hasCJKText } from "./translation";

import { createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from "react";
import type { UILanguage, UITranslationOverride, User } from "@starai/shared-types";
import { api, apiCached, hasUserSession } from "@/lib/api";
import { useAuthStore } from "@/store/auth";
import { DEFAULT_UI_LANGUAGES, dictionaries, loadLocaleDictionaries, sourceTranslations, SUPPORTED_UI_LOCALES, type TranslationKey } from "./dictionaries";

type PublicConfig = {
  default_locale?: string;
  ui_languages?: UILanguage[];
};

type I18nContextValue = {
  locale: string;
  language: UILanguage;
  languages: UILanguage[];
  setLocale: (code: string, options?: { persistUser?: boolean }) => void;
  t: (key: TranslationKey | string, vars?: Record<string, string | number>) => string;
  td: (key: string, fallback: string, vars?: Record<string, string | number>) => string;
  ts: (source: string) => string;
  formatDate: (value: string | number | Date) => string;
  formatNumber: (value: number, options?: Intl.NumberFormatOptions) => string;
};

const I18nContext = createContext<I18nContextValue | null>(null);

function isSupported(code: string) {
  return SUPPORTED_UI_LOCALES.includes(code as any);
}

function normalizeLanguage(item: UILanguage): UILanguage | null {
  const code = String(item.code || "").trim();
  if (!code || !isSupported(code)) return null;
  const builtin = BUILTIN_LANGUAGE_META[code];
  const short = String(item.short || builtin?.short || code.slice(0, 2)).trim().toUpperCase();
  const name = String(item.name || builtin?.name || short).trim();
  const fallback = DEFAULT_UI_LANGUAGES.find((lang) => lang.code === code) as UILanguage | undefined;
  const rawFlag = String(item.flag || "").trim();
  const cleanFlag = rawFlag && !/[cn]/.test(rawFlag) ? rawFlag : "";
  const flag = String(cleanFlag || builtin?.flag || fallback?.flag || "\u{1F310}").trim() || builtin?.flag || "\u{1F310}";
  return {
    code,
    short,
    name,
    flag,
    flag_url: String(item.flag_url || fallback?.flag_url || "").trim() || undefined,
    enabled: item.enabled !== false,
    sort_order: Number(item.sort_order ?? 0) || 0,
  };
}

export function normalizeUILanguages(items?: UILanguage[]) {
  const source = items?.length ? items : DEFAULT_UI_LANGUAGES;
  const unique = new Map<string, UILanguage>();
  source.forEach((item) => {
    const cleaned = normalizeLanguage(item);
    if (cleaned?.enabled) unique.set(cleaned.code, cleaned);
  });
  const list = Array.from(unique.values()).sort((a, b) => Number(a.sort_order || 0) - Number(b.sort_order || 0));
  return list.length ? list : DEFAULT_UI_LANGUAGES;
}

function matchLocale(candidates: string[], languages: UILanguage[]) {
  for (const candidate of candidates.filter(Boolean)) {
    const exact = languages.find((item) => item.code.toLowerCase() === candidate.toLowerCase());
    if (exact) return exact.code;
    const base = candidate.split("-")[0]?.toLowerCase();
    const sameBase = languages.find((item) => item.code.split("-")[0]?.toLowerCase() === base);
    if (sameBase) return sameBase.code;
  }
  return languages[0]?.code || "zh-CN";
}

function updateStoredUserLocale(code: string) {
  try {
    const raw = localStorage.getItem("user");
    if (!raw) return;
    const user = JSON.parse(raw) as User;
    localStorage.setItem("user", JSON.stringify({ ...user, locale: code }));
  } catch {
    /* ignore */
  }
}

function storedLocale() {
  try { return localStorage.getItem("site_locale") || ""; } catch { return ""; }
}

function storeLocale(code: string) {
  try { localStorage.setItem("site_locale", code); } catch { /* storage may be disabled */ }
}

function normalizeTranslationOverrides(items?: UITranslationOverride[]) {
  const result: Record<string, Record<string, string>> = {};
  if (!Array.isArray(items)) return result;
  for (const item of items) {
    if (item?.enabled === false) continue;
    const locale = String(item?.locale || "").trim();
    const key = String(item?.key || "").trim();
    const value = String(item?.value || "").trim();
    if (!locale || !isSupported(locale) || !key || !value) continue;
    // Chinese UI should use the built-in Chinese dictionary and admin-provided
    // original Chinese content. Skipping zh-CN overrides prevents imported
    // review files from replacing stable built-ins with partial values.
    if (locale === "zh-CN") continue;
    // en-US overrides must be English. If a mixed CN file was imported by
    // mistake, do not let Chinese values pollute the English UI.
    if (locale === "en-US" && hasCJKText(value)) continue;
    result[locale] ||= {};
    result[locale][key] = value;
  }
  return result;
}

export function I18nProvider({ children }: { children: React.ReactNode }) {
  const user = useAuthStore((s) => s.user);
  const hydrate = useAuthStore((s) => s.hydrate);
  const [languages, setLanguages] = useState<UILanguage[]>(DEFAULT_UI_LANGUAGES);
  const [locale, setLocaleState] = useState("zh-CN");
  const [overrides, setOverrides] = useState<Record<string, Record<string, string>>>({});
  const localeRequestRef = useRef(0);
  const selectedLocaleRef = useRef<string | null>(null);

  const activateLocale = useCallback((next: string, onActivated?: () => void) => {
    const request = ++localeRequestRef.current;
    // Custom overrides enhance an already usable dictionary; a slow API must
    // not hold the selected language or its request headers hostage.
    if (next !== "zh-CN") {
      void apiCached<UITranslationOverride[]>(`/api/ui-translations?locale=${encodeURIComponent(next)}`, 60_000, false)
        .then((items) => {
          if (request !== localeRequestRef.current) return;
          const currentOverrides = normalizeTranslationOverrides(items)[next] || {};
          setOverrides((current) => ({ ...current, [next]: currentOverrides }));
        })
        .catch(() => { /* keep existing overrides on a transient API failure */ });
    }
    void loadLocaleDictionaries(next)
      .then(() => {
        if (request !== localeRequestRef.current) return;
        storeLocale(next);
        document.documentElement.lang = next;
        setLocaleState(next);
        onActivated?.();
      })
      .catch(() => { /* preserve the previous usable locale if a chunk fails */ });
  }, []);

  useEffect(() => {
    try { hydrate(); } catch { /* browser storage may be disabled */ }
  }, [hydrate]);

  useEffect(() => {
    let alive = true;
    const preferred = storedLocale() || useAuthStore.getState().user?.locale || "";
    if (!selectedLocaleRef.current && isSupported(preferred)) activateLocale(preferred);
    apiCached<PublicConfig>("/api/system-configs/public", 60_000, false)
      .then((cfg) => {
        if (!alive) return;
        const next = normalizeUILanguages(cfg?.ui_languages);
        setLanguages(next);
        const stored = storedLocale();
        if (selectedLocaleRef.current && next.some((item) => item.code === selectedLocaleRef.current)) return;
        const userLocale = useAuthStore.getState().user?.locale || "";
        const target = matchLocale([stored, userLocale, cfg?.default_locale || "", navigator.language], next);
        activateLocale(target);
      })
      .catch(() => {
        if (!alive) return;
        const next = normalizeUILanguages();
        setLanguages(next);
        if (selectedLocaleRef.current) return;
        const target = matchLocale([storedLocale(), useAuthStore.getState().user?.locale || "", navigator.language], next);
        activateLocale(target);
      });
    return () => {
      alive = false;
    };
  }, [activateLocale, user?.locale]);

  useEffect(() => {
    document.documentElement.lang = locale;
  }, [locale]);

  const setLocale = useCallback(
    (code: string, options: { persistUser?: boolean } = {}) => {
      const next = matchLocale([code], languages);
      selectedLocaleRef.current = next;
      activateLocale(next, () => {
        updateStoredUserLocale(next);
        if (options.persistUser !== false && hasUserSession()) {
          api<User>("/api/me/profile", { method: "PATCH", body: JSON.stringify({ locale: next }) }).catch(() => {});
        }
        window.dispatchEvent(new CustomEvent("starai:ui-locale-change", { detail: { locale: next } }));
      });
    },
    [activateLocale, languages]
  );

  const t = useCallback(
    (key: TranslationKey | string, vars?: Record<string, string | number>) => {
      const overrideCurrent = usableTranslation(overrides[locale]?.[key as string]);
      const keyCurrent = usableTranslation(BUILTIN_KEY_TRANSLATIONS[key as string]?.[locale]);
      const rawCurrent = usableTranslation(dictionaries[locale]?.[key as TranslationKey]);
      const rawEnglish = usableTranslation(dictionaries["en-US"]?.[key as TranslationKey]);
      // The initial ja/ko/vi catalogs were bootstrapped from English. Treat an
      // unchanged English value as a placeholder so a real built-in/admin
      // translation can win, instead of making the language switch look inert.
      const current = locale !== "en-US" && locale !== "zh-CN" && rawCurrent === rawEnglish ? "" : rawCurrent;
      const overrideEn = usableTranslation(overrides["en-US"]?.[key as string]);
      const fallbackEn = rawEnglish;
      const overrideZh = usableTranslation(overrides["zh-CN"]?.[key as string]);
      const fallbackZh = usableTranslation(dictionaries["zh-CN"]?.[key as TranslationKey]);
      const own = overrideCurrent || keyCurrent || current;
      const sourceFallback = !own && locale !== "zh-CN" ? translateBuiltinSource(String(key), locale, dictionaries, sourceTranslations) : "";
      const resolved = String(own || sourceFallback || overrideEn || fallbackEn || overrideZh || fallbackZh || "");
      return interpolate(resolved, vars);
    },
    [locale, overrides]
  );

  const td = useCallback(
    (key: string, fallback: string, vars?: Record<string, string | number>) => {
      const ownOverride = usableTranslation(overrides[locale]?.[key]);
      const rawBuiltin = usableTranslation(dictionaries[locale]?.[key as TranslationKey]);
      const englishBuiltin = usableTranslation(dictionaries["en-US"]?.[key as TranslationKey]);
      const ownBuiltin = locale !== "en-US" && locale !== "zh-CN" && rawBuiltin === englishBuiltin ? "" : rawBuiltin;
      const ownValue = ownOverride || ownBuiltin;
      if (ownValue) return interpolate(ownValue, vars);
      const translatedFallback = locale !== "zh-CN" ? translateBuiltinSource(fallback, locale, dictionaries, sourceTranslations) : "";
      return interpolate(translatedFallback || fallback, vars);
    },
    [locale, overrides]
  );

  const ts = useCallback((source: string) => {
    if (locale === "zh-CN" || !source.trim()) return source;
    return usableTranslation(overrides[locale]?.[sourceTranslationKey(source.trim())]) || translateBuiltinSource(source.trim(), locale, dictionaries, sourceTranslations) || source;
  }, [locale, overrides]);

  const value = useMemo<I18nContextValue>(() => {
    const language = languages.find((item) => item.code === locale) || languages[0] || DEFAULT_UI_LANGUAGES[0];
    return {
      locale,
      language,
      languages,
      setLocale,
      t,
      td,
      ts,
      formatDate: (input) => new Intl.DateTimeFormat(locale).format(new Date(input)),
      formatNumber: (input, options) => new Intl.NumberFormat(locale, options).format(input),
    };
  }, [languages, locale, setLocale, t, td, ts]);

  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>;
}

export function useI18n() {
  const ctx = useContext(I18nContext);
  if (!ctx) throw new Error("useI18n must be used inside I18nProvider");
  return ctx;
}
