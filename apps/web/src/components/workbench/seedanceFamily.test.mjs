import assert from "node:assert/strict";
import test from "node:test";
import { groupSeedanceModels, isSeedanceFamilyModel } from "./seedanceFamily.ts";

const seedance = (code, display_name, sort_order = 0) => ({ code, display_name, sort_order });

test("seedance variants collapse into one menu and keep surrounding models", () => {
  const entries = groupSeedanceModels([
    seedance("claude", "Claude"),
    seedance("doubao-seedance-2-0-mini", "Seedance 2.0 mini", 4),
    seedance("gpt-image", "GPT Image"),
    seedance("doubao-seedance-2-0-fast", "Seedance 2.0 fast", 3),
    seedance("doubao-seedream-5", "Seedream 5.5"),
    seedance("doubao-seedance-2-0", "Seedance 2.0", 2),
    seedance("doubao-seedance-2-5", "Seedance 2.5", 1),
  ]);

  assert.deepEqual(entries.map((entry) => entry.kind === "model" ? entry.model.code : "seedance"), [
    "claude",
    "seedance",
    "gpt-image",
    "doubao-seedream-5",
  ]);
  assert.deepEqual(entries[1].models.map((model) => model.code), [
    "doubao-seedance-2-5",
    "doubao-seedance-2-0",
    "doubao-seedance-2-0-fast",
    "doubao-seedance-2-0-mini",
  ]);
});

test("a single seedance model stays a normal sidebar card", () => {
  const only = seedance("doubao-seedance-2-5", "Seedance 2.5");
  assert.equal(isSeedanceFamilyModel(only), true);
  assert.equal(isSeedanceFamilyModel(seedance("doubao-seedream-5", "Seedream 5.5")), false);
  assert.deepEqual(groupSeedanceModels([only]), [{ kind: "model", model: only }]);
});
