import type { FormReceipt, PublicForm } from "@starai/shared-types";
import { API_URL, legacyAuthHeaders } from "@/lib/api";
import { formSource } from "@/lib/form-login";
import type { Answers } from "./answers";

export class FormRequestError extends Error {
  constructor(readonly reason: string, readonly field?: string) {
    super(reason);
  }
}

// The common API helper only surfaces the message. This endpoint also supplies
// machine-readable reasons and field ids for inline and version-conflict recovery.
async function request<T>(path: string, options: RequestInit = {}): Promise<T> {
  const response = await fetch(API_URL + "/api/f/" + path, {
    cache: "no-store", credentials: "include", signal: AbortSignal.timeout(20_000), ...options,
    headers: { ...legacyAuthHeaders(), ...options.headers },
  });
  if (response.status === 404) throw new FormRequestError("unavailable");
  if (response.status === 429) throw new FormRequestError("rate");
  const result = await response.json();
  if (!response.ok || result.code !== 0 || !result.data) {
    throw new FormRequestError(result.data?.reason || "retry", result.data?.field_id);
  }
  return result.data;
}

export function getForm(code: string) {
  if (!/^[A-Za-z0-9_-]{1,128}$/.test(code)) return Promise.reject(new FormRequestError("unavailable"));
  return request<PublicForm>(encodeURIComponent(code));
}

export function submitForm(form: PublicForm, answers: Answers, key: string, captcha?: { id: string; code: string }) {
  return request<FormReceipt>(encodeURIComponent(form.code) + "/submissions", {
    method: "POST",
    headers: { "Content-Type": "application/json", "Idempotency-Key": key },
    body: JSON.stringify({
      version: form.version, answers, source: formSource(window.location.search),
      captcha_id: captcha?.id, captcha_code: captcha?.code,
    }),
  });
}

export function newRequestKey() {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  return Array.from(bytes, (byte, i) => ([4, 6, 8, 10].includes(i) ? "-" : "") + byte.toString(16).padStart(2, "0")).join("");
}
