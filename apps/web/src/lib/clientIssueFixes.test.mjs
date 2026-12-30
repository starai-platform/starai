import assert from "node:assert/strict";
import test from "node:test";
import {
  appendSuggestion,
  canSendCustomMedia,
  clampGenerationCount,
  displayTokenCurrency,
  formatTokenAmount,
  upstreamCostToCompute,
  galleryStatusText,
  imageCountLimit,
  nicknameTooLong,
  profileDisplayName,
  publishAlreadySent,
  resolveApiTokenName,
  samePassword,
  chatAttachmentAccept,
  isImageAttachment,
  modelAcceptsImages,
  webSearchLabel,
  withdrawalStatusLabel,
} from "./clientIssueFixes.ts";

test("withdrawalStatusLabel_chinese_mapsKnownStatuses", () => {
  assert.equal(withdrawalStatusLabel("pending", "zh-CN"), "待审核");
  assert.equal(withdrawalStatusLabel("paid", "zh-CN"), "已打款");
  assert.equal(withdrawalStatusLabel("cancelled", "zh-CN"), "已取消");
  assert.equal(withdrawalStatusLabel("pending", "en-US"), "pending");
});

test("nicknameTooLong_over64Runes_rejected", () => {
  assert.equal(nicknameTooLong("a".repeat(64)), false);
  assert.equal(nicknameTooLong("字".repeat(65)), true);
});

test("profileDisplayName_emptyNickname_isBlankForLoggedInUser", () => {
  assert.equal(profileDisplayName(true, "   "), "");
  assert.equal(profileDisplayName(true, "星"), "星");
  assert.equal(profileDisplayName(false, ""), "");
});

test("modelAcceptsImages_explicitVisionFalse_blocksAliases", () => {
  assert.equal(modelAcceptsImages({ vision: false, image_input: true, multimodal: true }), false);
  assert.equal(modelAcceptsImages({ image_input: true }), true);
  assert.equal(modelAcceptsImages({}), false);
});

test("chatAttachmentAccept_withoutVision_dropsImages", () => {
  assert.equal(chatAttachmentAccept(true).startsWith("image/*"), true);
  assert.equal(chatAttachmentAccept(false).includes("image/*"), false);
  assert.equal(isImageAttachment("photo.PNG", ""), true);
  assert.equal(isImageAttachment("notes.txt", "text/plain"), false);
  assert.equal(isImageAttachment("scan.bin", "image/png"), true);
});

test("samePassword_equalValues_rejected", () => {
  assert.equal(samePassword("secret1", "secret1"), true);
  assert.equal(samePassword("secret1", "secret2"), false);
});

test("resolveApiTokenName_emptyEnglish_usesDefaultKey", () => {
  assert.equal(resolveApiTokenName("", "en-US"), "Default key");
  assert.equal(resolveApiTokenName("", "zh-CN"), "默认密钥");
  assert.equal(resolveApiTokenName(" 我的密钥 ", "en-US"), "我的密钥");
});

test("displayTokenCurrency_mapsDisplayUnits", () => {
  assert.equal(displayTokenCurrency("POINT"), "算力");
  assert.equal(displayTokenCurrency("¥"), "¥");
  assert.equal(displayTokenCurrency("$"), "$");
  assert.equal(displayTokenCurrency("CNY"), "¥");
});

test("formatTokenAmount_usesDisplayUnitOnly", () => {
  assert.equal(formatTokenAmount("算力", "2.5000"), "2.5000 算力");
  assert.equal(formatTokenAmount("¥", "2.5000"), "¥2.5000");
  assert.equal(formatTokenAmount("POINT", "2.5000"), "2.5000 算力");
  assert.equal(formatTokenAmount("$", "2.5000"), "$2.5000");
  assert.equal(formatTokenAmount("", "2.5000"), "2.5000 算力");
  assert.equal(formatTokenAmount("算力", "2.5000", "Credits"), "2.5000 Credits");
  assert.equal(formatTokenAmount("POINT", "2.5000", "Credits"), "2.5000 Credits");
  assert.equal(formatTokenAmount("$", "2.5000", "Credits"), "$2.5000");
});

test("upstreamCostToCompute_appliesPointsAndMultiplier", () => {
  assert.equal(upstreamCostToCompute(28, { points_per_cny: 2, platform_multiplier: 1.5 }), 84);
  assert.equal(upstreamCostToCompute(46, {}), 46);
  assert.equal(upstreamCostToCompute(null, { points_per_cny: 2 }), null);
});

test("imageCountLimit_gptImage2_capsAt10", () => {
  assert.equal(imageCountLimit("gpt-image-2", 50), 10);
  assert.equal(imageCountLimit("gpt-image-2.5", 50), 50);
  assert.equal(clampGenerationCount(12, 10).count, 10);
  assert.equal(clampGenerationCount(12, 10).clamped, true);
});

test("webSearchLabel_chinese_usesLocalName", () => {
  assert.equal(webSearchLabel("zh-CN"), "联网搜索");
  assert.equal(webSearchLabel("en-US"), "Web search");
});

test("canSendCustomMedia_missingSpeechModel_blocked", () => {
  assert.equal(canSendCustomMedia("speech", ""), false);
  assert.equal(canSendCustomMedia("music", "suno"), true);
  assert.equal(canSendCustomMedia("video", ""), true);
});

test("appendSuggestion_existingText_appends", () => {
  assert.equal(appendSuggestion("", "生成海报"), "生成海报");
  assert.equal(appendSuggestion("已有", "生成海报"), "已有 生成海报");
});

test("galleryStatusText_pending_isChineseAndBlocksRepeat", () => {
  assert.equal(galleryStatusText("pending", "zh-CN"), "待审核");
  assert.equal(publishAlreadySent("approved"), true);
  assert.equal(publishAlreadySent("none"), false);
});
