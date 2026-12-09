import assert from "node:assert/strict";
import test from "node:test";
import {
  REFERENCE_IMAGE_MAX_BYTES,
  acceptsVideoReferenceImages,
  finishReferenceUpload,
  openReferenceUpload,
  buildVideoTaskParams,
  collapseReferenceModeOptions,
  inferSubmittedReferenceMode,
  parseVideoRuntime,
  referenceImageRejection,
  videoReferenceCapacity,
  EMPTY_VIDEO_MEDIA,
} from "./videoModel.ts";

const media = { ...EMPTY_VIDEO_MEDIA, reference_images: [{ url: "a", name: "a" }] };

test("reference image video and audio combinations collapse into one reference mode", () => {
  const modes = ["image", "text", "video", "audio", "image_audio", "image_video", "video_audio", "image_video_audio", "first_last"];
  const collapsed = collapseReferenceModeOptions("seedance_2", modes);
  assert.deepEqual(collapsed, { hidden: false, options: ["image_video_audio", "first_last"], displayMode: "image_video_audio" });
  assert.equal(collapseReferenceModeOptions("seedance_2", ["image_video_audio", "text", "image"])?.hidden, true);
  assert.equal(collapseReferenceModeOptions("single_ref", modes), null);
  assert.equal(inferSubmittedReferenceMode(1, 1, 0, modes), "image_video");
  assert.equal(inferSubmittedReferenceMode(0, 0, 1, modes), "audio");
  assert.equal(inferSubmittedReferenceMode(0, 0, 0, modes), "text");
});

test("merged reference uploads are submitted under the matching model parameters", () => {
  const runtime = {
    video: {
      upload_profile: "seedance_2",
      max_reference_images: 9,
      max_reference_total: 9,
      reference_images: { key: "reference_images", max: 9 },
      reference_videos: { key: "reference_videos", max: 3 },
      reference_audios: { key: "reference_audios", max: 3 },
    },
  };
  const allowed = ["image", "video", "audio", "image_audio", "image_video", "video_audio", "image_video_audio", "text"];
  const collapsed = collapseReferenceModeOptions("seedance_2", allowed);
  const item = (url) => ({ url, name: url });
  const cases = [
    { images: ["https://cdn/a.png"], videos: ["https://cdn/a.mp4"], audios: ["https://cdn/a.mp3"], mode: "image_video_audio" },
    { images: ["https://cdn/a.png"], videos: [], audios: [], mode: "image" },
    { images: [], videos: ["https://cdn/a.mp4"], audios: [], mode: "video" },
    { images: [], videos: [], audios: ["https://cdn/a.mp3"], mode: "audio" },
    { images: ["https://cdn/a.png"], videos: [], audios: ["https://cdn/a.mp3"], mode: "image_audio" },
    { images: [], videos: [], audios: [], mode: "text" },
  ];
  for (const entry of cases) {
    const media = {
      ...EMPTY_VIDEO_MEDIA,
      reference_images: entry.images.map(item),
      reference_videos: entry.videos.map(item),
      reference_audios: entry.audios.map(item),
    };
    const requestedMode = inferSubmittedReferenceMode(media.reference_images.length, media.reference_videos.length, media.reference_audios.length, allowed);
    assert.equal(requestedMode, entry.mode);
    const payload = buildVideoTaskParams({
      generation_mode: requestedMode,
      duration: 5,
      ratio: "16:9",
      reference_images: ["stale"],
      reference_videos: ["stale"],
      reference_audios: ["stale"],
    }, media, runtime);
    assert.equal(payload.generation_mode, entry.mode);
    assert.equal(payload.duration, 5);
    assert.deepEqual(payload.reference_images, entry.images.length ? entry.images : undefined);
    assert.deepEqual(payload.reference_videos, entry.videos.length ? entry.videos : undefined);
    assert.deepEqual(payload.reference_audios, entry.audios.length ? entry.audios : undefined);
    assert.equal(collapsed.displayMode, "image_video_audio");
  }
});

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
