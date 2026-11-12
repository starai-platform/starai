import assert from "node:assert/strict";
import test from "node:test";
import {
  EMPTY_VIDEO_MEDIA,
  acceptsVideoReferenceImages,
  buildVideoTaskParams,
  finishReferenceUpload,
  openReferenceUpload,
  parseVideoRuntime,
  schemaFieldEntries,
  videoOptionSchema,
  videoReferenceCapacity,
  videoSelectionError,
} from "./videoModel.ts";

const catalogSchema = {
  properties: {
    duration: { type: "integer", minimum: 4, maximum: 15, multipleOf: 1, default: 5 },
    ratio: { type: "string", enum: ["1:1", "16:9", "9:16", "4:3", "3:4"], default: "16:9" },
    generate_audio: { type: "boolean", default: true },
  },
};

test("the four reported video problems keep their agreed results", () => {
  const visible = schemaFieldEntries(videoOptionSchema(catalogSchema)).map(([key]) => key);
  assert.deepEqual(visible, ["duration", "ratio", "generate_audio"]);
  const sparse = schemaFieldEntries(videoOptionSchema({
    properties: { duration: { enum: [4] }, ratio: { type: "string" } },
  })).map(([key]) => key);
  assert.deepEqual(sparse, []);

  const selected = buildVideoTaskParams({ ratio: "4:3", duration: 10 }, EMPTY_VIDEO_MEDIA);
  assert.equal(selected.ratio, "4:3");
  assert.equal(selected.duration, 10);
  assert.equal(videoSelectionError(catalogSchema, selected), null);
  assert.equal(videoSelectionError(catalogSchema, { ratio: "16:9", duration: 4 }), null);
  assert.equal(videoSelectionError(catalogSchema, { ratio: "16:9", duration: 15 }), null);
  assert.equal(videoSelectionError(catalogSchema, { ratio: "16:9", duration: 3 }), "duration");
  assert.equal(videoSelectionError(catalogSchema, { ratio: "2:1", duration: 10 }), "ratio");

  const accepting = parseVideoRuntime({ video: { upload_profile: "single_ref", max_reference_images: 1, reference_images: { max: 4 } } });
  const five = Array.from({ length: 5 }, (_, index) => ({ url: `https://cdn.example/${index + 1}.png`, name: `${index + 1}.png` }));
  assert.equal(acceptsVideoReferenceImages(accepting), true);
  assert.equal(videoReferenceCapacity(accepting, { ...EMPTY_VIDEO_MEDIA, reference_images: five }).reference_images, Infinity);
  const submitted = buildVideoTaskParams({ ratio: "16:9", duration: 5 }, { ...EMPTY_VIDEO_MEDIA, reference_images: five });
  assert.deepEqual(submitted.reference_images, five.map((item) => item.url));
  assert.equal(acceptsVideoReferenceImages(parseVideoRuntime({ video: { upload_profile: "none" } })), false);

  const records = ["1.png", "2.png", "3.png", "4.png"].map((name, index) => openReferenceUpload(String(index + 1), name));
  const settled = records.map((record, index) => index === 3
    ? finishReferenceUpload(record, { ok: false, reason: "公网地址不可访问" })
    : finishReferenceUpload(record, { ok: true }));
  const succeeded = five.slice(0, 3);
  assert.deepEqual(settled.map((item) => item.status), ["success", "success", "success", "failed"]);
  assert.equal(settled.some((item) => item.status === "pending"), false);
  assert.equal(settled[3].reason, "公网地址不可访问");
  assert.equal(succeeded.length, 3);
});
