import assert from "node:assert/strict";
import test from "node:test";
import { displayCurrencyChoices, removeChatPriceValue, setChatBillingType, setChatPriceValue, setDisplayCurrency, withDisplayCurrency } from "./chat-price-rule.ts";

const sample = {
  billing_type: "per_token",
  currency: "¥",
  input_price_per_m: 2,
  output_price_per_m: 8,
  cache_read_price_per_m: 0.2,
};

test("setChatPriceValue_updatesOneRate_keepsTheOthers", () => {
  const next = setChatPriceValue(sample, "output_price_per_m", 12.5);
  assert.equal(next.output_price_per_m, 12.5);
  assert.equal(next.input_price_per_m, 2);
  assert.equal(next.cache_read_price_per_m, 0.2);
  assert.equal(next.billing_type, "per_token");
  assert.equal(next.currency, "¥");
});

test("setChatPriceValue_negativeOrBlank_becomesZero", () => {
  assert.equal(setChatPriceValue(sample, "input_price_per_m", -3).input_price_per_m, 0);
  assert.equal(setChatPriceValue(sample, "input_price_per_m", Number.NaN).input_price_per_m, 0);
});

test("removeChatPriceValue_optionalRate_dropsOnlyThatKey", () => {
  const next = removeChatPriceValue(sample, "cache_read_price_per_m");
  assert.equal(Object.prototype.hasOwnProperty.call(next, "cache_read_price_per_m"), false);
  assert.equal(next.input_price_per_m, 2);
  assert.equal(next.output_price_per_m, 8);
});

test("removeChatPriceValue_requiredRate_leavesTheRuleUnchanged", () => {
  assert.equal(removeChatPriceValue(sample, "input_price_per_m"), sample);
  assert.equal(removeChatPriceValue(sample, "output_price_per_m"), sample);
});

test("setChatBillingType_perRequest_keepsTokenRates", () => {
  const next = setChatBillingType(sample, "per_request");
  assert.equal(next.billing_type, "per_request");
  assert.equal(next.unit_price, 0);
  assert.equal(next.cache_read_price_per_m, 0.2);
  assert.equal(next.input_price_per_m, 2);
  assert.equal(next.currency, "¥");
});

test("setDisplayCurrency_changesPresentationUnit_keepsRates", () => {
  const next = setDisplayCurrency(sample, "$");
  assert.equal(next.currency, "$");
  assert.equal(next.input_price_per_m, 2);
});

test("withDisplayCurrency_normalizesLegacyValue_keepsRates", () => {
  const next = withDisplayCurrency({ ...sample, currency: "CNY" });
  assert.equal(next.currency, "¥");
  assert.equal(next.input_price_per_m, 2);
  assert.equal(next.output_price_per_m, 8);
});

test("displayCurrencyChoices_listsThreePresentationUnits", () => {
  assert.deepEqual(displayCurrencyChoices("¥").map((item) => item.value), ["算力", "¥", "$"]);
});
