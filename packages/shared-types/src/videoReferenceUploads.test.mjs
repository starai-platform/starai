import assert from "node:assert/strict";
import test from "node:test";
import {
  REFERENCE_IMAGE_MAX_BYTES,
  acceptsVideoReferenceImages,
  finishReferenceUpload,
  openReferenceUpload,
  parseVideoRuntime,
  referenceImageRejection,
  videoReferenceCapacity,
  EMPTY_VIDEO_MEDIA,
} from "./videoModel.ts";

const media = { ...EMPTY_VIDEO_MEDIA, reference_images: [{ url: "a", name: "a" }] };

test("models that accept reference images are not capped at 1 or 4, and models that do not accept stay closed", () => {
  const capped = parseVideoRuntime({ video: { upload_profile: "single_ref", max_reference_images: 1, reference_images: { max: 4 } } });
  assert.equal(acceptsVideoReferenceImages(capped), true);
  assert.equal(videoReferenceCapacity(capped, EMPTY_VIDEO_MEDIA).reference_images, Infinity);
  assert.equal(videoReferenceCapacity(capped, { ...EMPTY_VIDEO_MEDIA, reference_images: Array.from({ length: 5 }, (_, i) => ({ url: String(i), name: String(i) })) }).reference_images, Infinity);
  assert.equal(acceptsVideoReferenceImages(parseVideoRuntime({ video: { upload_profile: "none" } })), false);
  assert.equal(acceptsVideoReferenceImages(parseVideoRuntime({ video: { upload_profile: "single_ref", max_reference_images: 0 } })), false);
  assert.equal(acceptsVideoReferenceImages(parseVideoRuntime({ video: { upload_profile: "veo_frame_pair" } }), "first_last"), false);
  const shared = parseVideoRuntime({ video: { upload_profile: "seedance_2", max_reference_total: 9, max_reference_images: 1, reference_images: { max: 4 } } });
  assert.equal(videoReferenceCapacity(shared, media, "image").reference_images, 9);
});

test("each reference file settles on its own and a failure does not remove earlier successes", () => {
  const first = openReferenceUpload("1", "a.png");
  const second = openReferenceUpload("2", "b.png");
  assert.equal(first.status, "pending");
  const settled = [finishReferenceUpload(first, { ok: true }), finishReferenceUpload(second, { ok: false, reason: "too large" })];
  assert.deepEqual(settled.map((item) => [item.status, item.reason]), [["success", undefined], ["failed", "too large"]]);
  assert.equal(referenceImageRejection({ type: "image/png", size: 10 }), null);
  assert.equal(referenceImageRejection({ type: "text/plain", size: 10 }), "type");
  assert.equal(referenceImageRejection({ type: "image/jpeg", size: REFERENCE_IMAGE_MAX_BYTES + 1 }), "size");
  assert.equal(referenceImageRejection({ type: "", size: 10 }), null);
});
