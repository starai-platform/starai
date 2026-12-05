import assert from "node:assert/strict";
import test from "node:test";
import { seedanceBillingLabel } from "./seedance-billing-label.ts";

test("billing title follows the selected Seedance template", () => {
  assert.equal(seedanceBillingLabel({
    templateKey: "newapi_seedance_2_5",
    templateLabel: "NEW API · Doubao Seedance 2.5",
    modelName: "doubao-seedance-2-5-260628",
    variantLabel: "Standard",
  }), "Seedance 2.5");
  assert.equal(seedanceBillingLabel({
    templateKey: "newapi_seedance_2_mini",
    templateLabel: "NEW API · Doubao Seedance 2.0 Mini",
    variantLabel: "Mini",
  }), "Seedance 2.0 Mini");
  assert.equal(seedanceBillingLabel({
    templateKey: "newapi_seedance_2_fast",
    templateLabel: "NEW API · Doubao Seedance 2.0 Fast",
    variantLabel: "Fast",
  }), "Seedance 2.0 Fast");
  assert.equal(seedanceBillingLabel({
    templateKey: "newapi_seedance_2_standard",
    templateLabel: "NEW API · Doubao Seedance 2.0",
    variantLabel: "Standard",
  }), "Seedance 2.0");
  assert.equal(seedanceBillingLabel({
    templateKey: "volcengine_seedance_2_standard",
    variantLabel: "Standard",
    modelName: "doubao-seedance-2-0-260128",
  }), "Seedance 2.0 Standard");
});

test("Seedance 2.5 is recognized from the model when the template label is missing", () => {
  assert.equal(seedanceBillingLabel({
    modelName: "doubao-seedance-2-5-260628",
    variantLabel: "Standard",
  }), "Seedance 2.5");
  assert.equal(seedanceBillingLabel({
    templateKey: "newapi_seedance_2_5",
    variantLabel: "Standard",
  }), "Seedance 2.5");
});
