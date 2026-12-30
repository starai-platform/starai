import assert from "node:assert/strict";
import test from "node:test";
import { bannerPalette, bannerTitleTimeline, safeAnnouncementHref, validBannerColor } from "../../../../packages/shared-types/src/announcements.ts";

test("only overflowing banner text moves and rotation waits for the last word", () => {
  assert.deepEqual(bannerTitleTimeline(205, 205), { frames: [], duration: 5000 });
  assert.deepEqual(bannerTitleTimeline(205, 405), { frames: [], duration: 5000 });
  const short = bannerTitleTimeline(206, 205);
  assert.equal(short.duration, 5000);
  assert.equal(short.frames.at(-1).transform, "translateX(-1px)");
  const long = bannerTitleTimeline(490, 205);
  assert.ok(long.duration > 5000);
  assert.equal(long.frames[0].transform, "translateX(0)");
  assert.equal(long.frames[2].transform, "translateX(-285px)");
  assert.ok(long.frames[1].offset > 0 && long.frames[2].offset < 1);
  assert.equal(long.frames[3].transform, long.frames[2].transform);
});

test("links accept site pages and HTTPS without credentials", () => {
  for (const target of ["/app/gallery", "/f/abc?source=banner.1", "https://example.org/path"]) {
    assert.equal(safeAnnouncementHref(target), target);
  }
  for (const target of ["//invalid.example", "/\\test", "javascript:foo", "data:,bad", "http://example.org", "https://x@y.example", "/\n"]) {
    assert.equal(safeAnnouncementHref(target), undefined);
  }
});

test("the editor and banner default to different surfaces with readable text", () => {
  const light = bannerPalette();
  const dark = bannerPalette(undefined, true);
  assert.equal(light.button, "#12D6A3");
  assert.notEqual(light.background, dark.background);
  assert.equal(light.text, "#111827");
  assert.equal(dark.text, "#ffffff");
  assert.equal(validBannerColor("red;background:blue"), false);
  const custom = bannerPalette({ start: "#FFFFFF", end: "#000000", button: "#111111", button_text: "#111111" });
  assert.equal(custom.adjusted, true);
  assert.equal(custom.background, "#FFFFFF");
  assert.equal(custom.buttonText, "#ffffff");
});
