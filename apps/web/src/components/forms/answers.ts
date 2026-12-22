import type { FormAnswer, FormBlock } from "@starai/shared-types";
import type { FormLabels } from "./labels";

export type Answers = Record<string, FormAnswer>;

export function safeFormLink(value?: string): string {
  if (!value || /\s/.test(value)) return "";
  try {
    const decoded = decodeURIComponent(value);
    if (/[\\\x00-\x1f\x7f]/.test(decoded) || decoded.startsWith("//")) return "";
    const parsed = new URL(value, "https://form.invalid");
    if (value.startsWith("/")) return parsed.pathname.startsWith("//") ? "" : value;
    if (/^https:\/\/[^/]/i.test(value) && parsed.hostname && !parsed.username && !parsed.password) return parsed.href;
  } catch { /* A malformed destination should not make the form unusable. */ }
  return "";
}

export function isField(b: FormBlock) {
  return b.type !== "description" && b.type !== "heading" && b.type !== "carousel";
}

// A server version change must never coerce a previous answer into a different
// question type. Re-confirm consent every time the published version changes.
export function initialAnswers(blocks: FormBlock[], previous: FormBlock[] = [], data: Answers = {}): Answers {
  const old = new Map(previous.map(b => [b.id, b]));
  return Object.fromEntries(blocks.filter(isField).map(b => {
    const optionIDs = new Set(b.options?.map(o => o.id));
    const prior = old.get(b.id);
    const value = prior?.type === b.type ? data[b.id] : b.default_value;
    if (b.type === "consent") return [b.id, false];
    if (b.type === "checkbox") return [b.id, Array.isArray(value) ? value.filter(id => optionIDs.has(id)) : []];
    const text = typeof value === "string" ? value : "";
    return [b.id, optionIDs.size && !optionIDs.has(text) ? "" : text];
  }));
}

function bounds(label: string, min?: number | string, max?: number | string) {
  return label + " " + (min == null ? "≤ " + max : max == null ? "≥ " + min : min + " – " + max);
}

export function answerError(b: FormBlock, value: FormAnswer | undefined, labels: FormLabels): string {
  const text = typeof value === "string" ? value.trim() : "";
  if (value == null || value === false || (typeof value === "string" && !text) || (Array.isArray(value) && !value.length)) {
    return b.required ? labels.required : "";
  }
  if (b.type === "phone" && !/^\+?\d{7,15}$/.test(text.replace(/[- ]/g, ""))) return labels.phone;
  if (b.type === "email" && (Array.from(text).length > 254 || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(text))) return labels.email;
  if (b.type === "number" || b.type === "checkbox") {
    const n = Array.isArray(value) ? value.length : Number(value);
    if (!Number.isFinite(n)) return labels.invalid;
    if (b.integer && !Number.isInteger(n)) return labels.integer;
    if ((b.min != null && n < Number(b.min)) || (b.max != null && n > Number(b.max))) {
      return bounds(b.type === "checkbox" ? labels.choices : labels.range, b.min, b.max);
    }
  }
  if (b.type === "date" && ((b.min && text < String(b.min)) || (b.max && text > String(b.max)))) {
    return bounds(labels.range, b.min, b.max);
  }
  const count = Array.from(text).length;
  if ((b.min_length != null && count < b.min_length) || count > (b.max_length || 10_000)) {
    return bounds(labels.length, b.min_length, b.max_length || 10_000);
  }
  return "";
}

export function buttonColors(accent?: string) {
  const color = accent && /^#[0-9a-f]{6}$/i.test(accent) ? accent : "#12D6A3";
  const luminance = [1, 3, 5].reduce((sum, offset, i) => {
    const n = parseInt(color.slice(offset, offset + 2), 16) / 255;
    return sum + [0.2126, 0.7152, 0.0722][i] * (n <= 0.04045 ? n / 12.92 : ((n + 0.055) / 1.055) ** 2.4);
  }, 0);
  return { backgroundColor: color, color: luminance > 0.179 ? "#000" : "#fff" };
}
