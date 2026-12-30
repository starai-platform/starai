import assert from "node:assert/strict";
import test from "node:test";
import { groupSeedanceModels, isSeedanceFamilyModel, videoFamilyId } from "./seedanceFamily.ts";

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

  assert.deepEqual(entries.map((entry) => entry.kind === "model" ? entry.model.code : entry.family), [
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

test("qianfan S2 variants collapse separately from doubao seedance", () => {
  const entries = groupSeedanceModels([
    seedance("gpt-image", "GPT Image"),
    seedance("doubao-seedance-2-0-mini", "Seedance 2.0 mini", 4),
    seedance("S2.0", "S2.0"),
    seedance("doubao-seedance-2-5", "Seedance 2.5", 1),
    seedance("S2.0-Fast", "S2.0 Fast"),
    seedance("S2.5", "S2.5"),
    seedance("S2.0-Mini", "S2.0 Mini"),
    seedance("claude", "Claude"),
  ]);

  assert.deepEqual(entries.map((entry) => entry.kind === "model" ? entry.model.code : entry.family), [
    "gpt-image",
    "seedance",
    "s2",
    "claude",
  ]);
  assert.deepEqual(entries[1].models.map((model) => model.code), [
    "doubao-seedance-2-5",
    "doubao-seedance-2-0-mini",
  ]);
  assert.deepEqual(entries[2].models.map((model) => model.code), [
    "S2.5",
    "S2.0",
    "S2.0-Fast",
    "S2.0-Mini",
  ]);
});

test("qianfan S2 detection matches production codes and ignores unrelated names", () => {
  assert.equal(videoFamilyId(seedance("S2.0", "S2.0")), "s2");
  assert.equal(videoFamilyId(seedance("S2.0-Fast", "S2.0 Fast")), "s2");
  assert.equal(videoFamilyId(seedance("S2.0-Mini", "S2.0 Mini")), "s2");
  assert.equal(videoFamilyId(seedance("S2.5", "S2.5")), "s2");
  assert.equal(videoFamilyId(seedance("s20-chat", "S20 Chat")), null);
  assert.equal(isSeedanceFamilyModel(seedance("S2.5", "S2.5")), true);
  const only = seedance("S2.5", "S2.5");
  assert.deepEqual(groupSeedanceModels([only]), [{ kind: "model", model: only }]);
});
