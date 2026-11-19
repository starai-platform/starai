export const CHAT_PRICE_ROWS = [
  { key: "input_price_per_m", label: "输入算力 / 1M Token", removable: false },
  { key: "output_price_per_m", label: "输出算力 / 1M Token", removable: false },
  { key: "cache_read_price_per_m", label: "缓存读取算力 / 1M Token", removable: true },
  { key: "cache_write_price_per_m", label: "缓存写入算力 / 1M Token", removable: true },
  { key: "surcharge_per_m", label: "附加费 / 1M Token", removable: true },
] as const;

export type ChatPriceKey = (typeof CHAT_PRICE_ROWS)[number]["key"];

function finitePrice(value: number) {
  return Number.isFinite(value) ? Math.max(0, value) : 0;
}

export function setChatPriceValue(rule: Record<string, unknown>, key: string, value: number) {
  return {
    ...rule,
    billing_type: rule.billing_type || "per_token",
    currency: rule.currency || "¥",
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
  const next: Record<string, unknown> = { ...rule, billing_type: billingType, currency: rule.currency || "¥" };
  if (billingType === "per_request" && !Number.isFinite(Number(next.unit_price))) next.unit_price = 0;
  return next;
}

export function setChatCurrency(rule: Record<string, unknown>, currency: string) {
  return { ...rule, currency };
}
