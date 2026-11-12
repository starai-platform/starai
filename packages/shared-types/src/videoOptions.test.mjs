import assert from "node:assert/strict";
import test from "node:test";
import { EMPTY_VIDEO_MEDIA, buildVideoTaskParams, schemaFieldEntries, videoDurationScale, videoOptionSchema, videoSelectionError } from "./videoModel.ts";

const catalogSchema = {
  properties: {
    count: { type: "integer", enum: [1], "x-order": 1 },
    duration: { type: "integer", enum: [5, 10], default: 5, "x-order": 2 },
    ratio: { type: "string", enum: ["1:1", "16:9", "9:16", "4:3", "3:4"], default: "16:9", "x-order": 3 },
    resolution: { type: "string", enum: ["480p", "720p"], "x-order": 4 },
    generate_audio: { type: "boolean", default: true, "x-order": 5 },
  },
};

test("video options render catalog fields and hide a single duration or an empty ratio", () => {
  const visible = schemaFieldEntries(videoOptionSchema(catalogSchema)).map(([key]) => key);
  assert.deepEqual(visible, ["count", "duration", "ratio", "resolution", "generate_audio"]);
  const hidden = schemaFieldEntries(videoOptionSchema({
    properties: {
      duration: { enum: [5] },
      ratio: { type: "string" },
      orientation: { enum: ["portrait", "landscape"] },
    },
  })).map(([key]) => key);
  assert.deepEqual(hidden, ["orientation"]);
});

test("latest ratio and duration are submitted and a value outside the schema is rejected", () => {
  const first = buildVideoTaskParams({ ratio: "16:9", duration: 5, resolution: "480p" }, EMPTY_VIDEO_MEDIA);
  const second = buildVideoTaskParams({ ...first, ratio: "9:16", duration: 10, resolution: "720p" }, EMPTY_VIDEO_MEDIA);
  assert.equal(second.ratio, "9:16");
  assert.equal(second.duration, 10);
  assert.equal(second.resolution, "720p");
  assert.equal(videoSelectionError(catalogSchema, second), null);
  assert.equal(videoSelectionError(catalogSchema, { ratio: "2:1", duration: 5, resolution: "480p" }), "ratio");
  assert.equal(videoSelectionError(catalogSchema, { ratio: "16:9", duration: 8, resolution: "480p" }), "duration");
  assert.equal(videoSelectionError(catalogSchema, { ratio: "16:9", duration: 5, resolution: "1080p" }), "resolution");
  assert.equal(videoSelectionError({ properties: { duration: { enum: [5], default: 5 } } }, { duration: 8 }), null);
});

test("a duration window accepts every step and rejects seconds outside it", () => {
  const seedance = {
    properties: {
      duration: { type: "integer", minimum: 4, maximum: 15, multipleOf: 1, default: 5 },
      ratio: { type: "string", enum: ["16:9", "9:16"], default: "16:9" },
    },
  };
  const visible = schemaFieldEntries(videoOptionSchema(seedance)).map(([key]) => key);
  assert.deepEqual(visible, ["duration", "ratio"]);
  assert.deepEqual(videoDurationScale(seedance.properties.duration), { min: 4, max: 15, step: 1 });
  for (let seconds = 4; seconds <= 15; seconds += 1) {
    assert.equal(videoSelectionError(seedance, { ratio: "16:9", duration: seconds }), null, String(seconds));
  }
  assert.equal(videoSelectionError(seedance, { ratio: "16:9", duration: 3 }), "duration");
  assert.equal(videoSelectionError(seedance, { ratio: "16:9", duration: 16 }), "duration");
  const seedance25 = { properties: { duration: { minimum: 4, maximum: 30, multipleOf: 1, default: 5 } } };
  assert.equal(videoSelectionError(seedance25, { duration: 30 }), null);
  assert.equal(videoSelectionError(seedance25, { duration: 31 }), "duration");
});
