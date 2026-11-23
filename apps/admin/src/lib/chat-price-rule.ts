export const COMPUTE_BILLING_UNIT = "算力";
export const DISPLAY_CURRENCIES = [
  { value: COMPUTE_BILLING_UNIT, label: "算力" },
  { value: "¥", label: "人民币（¥）" },
  { value: "$", label: "美元（$）" },
] as const;

function normalizeDisplayCurrency(value: unknown) {
  const text = typeof value === "string" ? value.trim() : "";
  if (text === "POINT" || text === "compute") return COMPUTE_BILLING_UNIT;
  if (text === "CNY") return "¥";
  if (text === "USD") return "$";
  return text || COMPUTE_BILLING_UNIT;
}

export function displayCurrencyValue(value: unknown) {
  return normalizeDisplayCurrency(value);
}

export function displayCurrencyChoices(current: unknown) {
  const value = normalizeDisplayCurrency(current);
  if (value && !DISPLAY_CURRENCIES.some((item) => item.value === value)) {
    return [{ value, label: value }, ...DISPLAY_CURRENCIES];
  }
  return [...DISPLAY_CURRENCIES];
}

export function withDisplayCurrency<T extends Record<string, unknown>>(rule: T): T {
  return { ...rule, currency: normalizeDisplayCurrency(rule.currency) };
}

export function setDisplayCurrency(rule: Record<string, unknown>, currency: string) {
  return { ...rule, currency: normalizeDisplayCurrency(currency) };
}

export const CHAT_PRICE_ROWS = [
  { key: "input_price_per_m", label: "输入 / 1M Token", removable: false },
  { key: "output_price_per_m", label: "输出 / 1M Token", removable: false },
  { key: "cache_read_price_per_m", label: "缓存读取 / 1M Token", removable: true },
  { key: "cache_write_price_per_m", label: "缓存写入 / 1M Token", removable: true },
  { key: "surcharge_per_m", label: "附加费 / 1M Token", removable: true },
] as const;

export function withComputeBillingUnit<T extends Record<string, unknown>>(rule: T): T {
  return { ...rule, currency: COMPUTE_BILLING_UNIT };
}

export type ChatPriceKey = (typeof CHAT_PRICE_ROWS)[number]["key"];

function finitePrice(value: number) {
  return Number.isFinite(value) ? Math.max(0, value) : 0;
}

export function setChatPriceValue(rule: Record<string, unknown>, key: string, value: number) {
  return {
    ...rule,
    billing_type: rule.billing_type || "per_token",
    currency: normalizeDisplayCurrency(rule.currency),
    [key]: finitePrice(value),
  };
}

export function removeChatPriceValue(rule: Record<string, unknown>, key: string) {
  const row = CHAT_PRICE_ROWS.find((item) => item.key === key);
  if (!row?.removable || !Object.prototype.hasOwnProperty.call(rule, key)) return rule;
  const next = { ...rule };
  delete next[key];
  return next;
}

export function setChatBillingType(rule: Record<string, unknown>, billingType: "per_token" | "per_request") {
  const next: Record<string, unknown> = { ...rule, billing_type: billingType, currency: normalizeDisplayCurrency(rule.currency) };
  if (billingType === "per_request" && !Number.isFinite(Number(next.unit_price))) next.unit_price = 0;
  return next;
}
