import assert from "node:assert/strict";
import test from "node:test";
import { initialSignupCode, isPartnerCode, normalizeSignupCode, PARTNER_CODE_STORAGE_KEY, PARTNER_CODE_TTL_MS, rememberedPartnerCode } from "./partnerCode.ts";

function memoryStorage() {
  const data = new Map();
  return { getItem: (k) => (data.has(k) ? data.get(k) : null), setItem: (k, v) => data.set(k, String(v)), removeItem: (k) => data.delete(k), data };
}

test("sign-up codes are normalized to upper-case letters and digits", () => {
  assert.equal(normalizeSignupCode(" zhang-888 "), "ZHANG888");
  assert.equal(normalizeSignupCode("123456"), "123456");
  assert.equal(normalizeSignupCode("a".repeat(20)), "A".repeat(16));
  assert.ok(isPartnerCode("LIVE01"));
  assert.ok(!isPartnerCode("123456"));
  assert.ok(!isPartnerCode("ABC"));
});

test("a partner code from the URL is remembered for 30 days; referral codes are not", () => {
  const storage = memoryStorage();
  const now = 1_000_000;
  assert.equal(initialSignupCode("?referral_code=live01", storage, now), "LIVE01");
  assert.equal(initialSignupCode("", storage, now + 1000), "LIVE01");
  assert.equal(initialSignupCode("", storage, now + PARTNER_CODE_TTL_MS + 1), "");
  assert.equal(storage.data.has(PARTNER_CODE_STORAGE_KEY), false);

  assert.equal(initialSignupCode("?referral_code=123456", storage, now), "123456");
  assert.equal(rememberedPartnerCode(storage, now), "");
});

test("the URL code wins over a remembered one, and broken storage is ignored", () => {
  const storage = memoryStorage();
  initialSignupCode("?referral_code=FIRST1", storage, 1);
  assert.equal(initialSignupCode("?referral_code=654321", storage, 2), "654321");
  storage.setItem(PARTNER_CODE_STORAGE_KEY, "{not json");
  assert.equal(rememberedPartnerCode(storage, 3), "");
});

test("missing storage is tolerated", () => {
  assert.equal(initialSignupCode("?referral_code=LIVE01", null, 1), "LIVE01");
  assert.equal(initialSignupCode("", null, 1), "");
});
