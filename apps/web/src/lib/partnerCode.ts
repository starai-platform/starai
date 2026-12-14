// Sign-up codes: a 6-digit referral code (existing rules) or a partner (代理) promotion code
// of 4–16 letters and digits with at least one letter. Partner codes from a promotion link
// are remembered for 30 days, so a visitor who browses before signing up still carries it.

export const PARTNER_CODE_STORAGE_KEY = "starai_partner_code";
export const PARTNER_CODE_TTL_MS = 30 * 24 * 60 * 60 * 1000;

type StorageLike = Pick<Storage, "getItem" | "setItem" | "removeItem">;

/** window.localStorage, or null where storage is blocked (reading the property itself can throw). */
export function browserStorage(): StorageLike | null {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
}

/** Keeps letters and digits, upper-cases them and cuts at 16 characters. */
export function normalizeSignupCode(raw: string): string {
  return (raw || "").replace(/[^A-Za-z0-9]/g, "").toUpperCase().slice(0, 16);
}

export function isPartnerCode(code: string): boolean {
  return /^[A-Z0-9]{4,16}$/.test(code) && /[A-Z]/.test(code);
}

export function rememberPartnerCode(storage: StorageLike | null, code: string, now = Date.now()): void {
  if (!storage || !isPartnerCode(code)) return;
  try {
    storage.setItem(PARTNER_CODE_STORAGE_KEY, JSON.stringify({ code, at: now }));
  } catch {
    /* storage unavailable */
  }
}

export function rememberedPartnerCode(storage: StorageLike | null, now = Date.now()): string {
  if (!storage) return "";
  try {
    const raw = storage.getItem(PARTNER_CODE_STORAGE_KEY);
    if (!raw) return "";
    const value = JSON.parse(raw) as { code?: string; at?: number };
    if (value.code && isPartnerCode(value.code) && typeof value.at === "number" && now - value.at < PARTNER_CODE_TTL_MS) return value.code;
    storage.removeItem(PARTNER_CODE_STORAGE_KEY);
  } catch {
    /* corrupted or unavailable */
  }
  return "";
}

export function forgetPartnerCode(storage: StorageLike | null): void {
  if (!storage) return;
  try {
    storage.removeItem(PARTNER_CODE_STORAGE_KEY);
  } catch {
    /* storage unavailable */
  }
}

/**
 * The code to prefill at sign-up: the URL's referral_code wins (a partner code from it is
 * also remembered); otherwise a remembered partner code.
 */
export function initialSignupCode(search: string, storage: StorageLike | null, now = Date.now()): string {
  const fromURL = normalizeSignupCode(new URLSearchParams(search).get("referral_code") || "");
  if (fromURL) {
    if (isPartnerCode(fromURL)) rememberPartnerCode(storage, fromURL, now);
    return fromURL;
  }
  return rememberedPartnerCode(storage, now);
}
