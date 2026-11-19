import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { CHAT_FILE_ACCEPT, IMAGE_FILE_ACCEPT, acceptTypeLabel, activeTaskStorageKey, creativeAgentVisible, mediaSubmitClearsInput, notificationWorkPath, openedHistoryPrompt, shouldConfirmNewTask, terminalTaskProgress, withSecondsSettlementNote } from "./retestDecisions.ts";

const agent = { name: "通用智能体", description: "创作助手" };

test("creativeAgentVisible_otherCategory_stillListed", () => {
  assert.equal(creativeAgentVisible(agent, ""), true);
  assert.equal(creativeAgentVisible(null, ""), false);
});

test("creativeAgentVisible_unmatchedSearch_hidden", () => {
  assert.equal(creativeAgentVisible(agent, "不存在的模型"), false);
  assert.equal(creativeAgentVisible(agent, "创作"), true);
});

test("shouldConfirmNewTask_emptyWorkbench_skipsConfirm", () => {
  assert.equal(shouldConfirmNewTask({ prompt: "  ", messages: [], taskOutput: "", taskImages: [], taskVideos: [] }), false);
});

test("shouldConfirmNewTask_existingContent_requiresConfirm", () => {
  assert.equal(shouldConfirmNewTask({ prompt: "一只猫" }), true);
  assert.equal(shouldConfirmNewTask({ messages: [{ role: "user" }] }), true);
  assert.equal(shouldConfirmNewTask({ taskVideos: [{ url: "https://example.com/a.mp4" }] }), true);
});

test("openedHistoryPrompt_alwaysEmpty", () => {
  assert.equal(openedHistoryPrompt(), "");
});

test("withSecondsSettlementNote_perSecond_appendsDisclosure", () => {
  const shown = withSecondsSettlementNote("per_second", "预估 0.32 算力 / 次", "最终按成片秒数结算，可能与预估不同");
  assert.match(shown, /0\.32/);
  assert.match(shown, /成片秒数/);
  assert.equal(withSecondsSettlementNote("per_image", "预估 0.32 算力 / 次", "最终按成片秒数结算，可能与预估不同"), "预估 0.32 算力 / 次");
});

test("notificationWorkPath_withoutTarget_staysOnTheList", () => {
  assert.equal(notificationWorkPath(""), "");
  assert.equal(notificationWorkPath("  "), "");
});

test("notificationWorkPath_withWork_opensThatWork", () => {
  assert.equal(notificationWorkPath("work_12"), "/app/works?work=work_12");
});

test("mediaSubmitClearsInput_failure_keepsTheDraft", () => {
  assert.equal(mediaSubmitClearsInput("failed"), false);
  assert.equal(mediaSubmitClearsInput("pending"), true);
});

test("terminalTaskProgress_success_leavesTheRunningValue", () => {
  assert.equal(terminalTaskProgress("succeeded", 28), 100);
  assert.equal(terminalTaskProgress("running", 28), 28);
  assert.equal(terminalTaskProgress("failed", 28), 28);
});

test("acceptTypeLabel_matchesTheAcceptAttribute", () => {
  assert.equal(acceptTypeLabel(IMAGE_FILE_ACCEPT), "image/png, image/jpeg, image/webp, image/gif");
  assert.equal(acceptTypeLabel(CHAT_FILE_ACCEPT), "image/*, video/*, audio/*, .pdf, .doc, .docx, .txt, .md");
  assert.equal(activeTaskStorageKey("doubao-seedance-2-5"), "starai-open-task:doubao-seedance-2-5");
});

test("retest wiring keeps the new decisions in the pages", () => {
  const shell = readFileSync(new URL("../components/AppShell.tsx", import.meta.url), "utf8");
  const workspace = readFileSync(new URL("../components/workbench/ModelWorkspace.tsx", import.meta.url), "utf8");
  const menu = readFileSync(new URL("../components/workbench/MediaOptionMenu.tsx", import.meta.url), "utf8");
  const toolbar = readFileSync(new URL("../components/workbench/video/VideoOptionToolbar.tsx", import.meta.url), "utf8");
  const i18n = readFileSync(new URL("../i18n/I18nProvider.tsx", import.meta.url), "utf8");
  assert.match(shell, /creativeAgentVisible\(creativeAgent, search\)/);
  assert.doesNotMatch(shell, /category !== "chat"/);
  assert.match(shell, /aria-label=\{t\("common.clear"\)\}/);
  assert.match(workspace, /shouldConfirmNewTask\(/);
  assert.match(workspace, /setPrompt\(openedHistoryPrompt\(\)\)/);
  assert.match(workspace, /setPrompt\(""\)/);
  assert.match(workspace, /withSecondsSettlementNote\(/);
  assert.match(workspace, /aria-label=\{t\("common.clear"\)\}/);
  assert.match(workspace, /data-starai-history className="relative"/);
  assert.doesNotMatch(workspace, /inset-y-0 left-0/);
  assert.match(workspace, /notificationWorkPath\(/);
  assert.match(workspace, /mediaSubmitClearsInput\(/);
  assert.match(workspace, /activeTaskStorageKey\(/);
  assert.match(workspace, /id="task-status-card"/);
  assert.match(workspace, /max-h-\[46vh\]/);
  const bell = readFileSync(new URL("../components/NotificationBell.tsx", import.meta.url), "utf8");
  const bottom = readFileSync(new URL("../components/workbench/BottomBar.tsx", import.meta.url), "utf8");
  const agent = readFileSync(new URL("../components/workbench/CreativeAgentWorkspace.tsx", import.meta.url), "utf8");
  const works = readFileSync(new URL("../app/app/works/page.tsx", import.meta.url), "utf8");
  assert.match(bell, /notificationWorkPath\(n\.work_public_id\)/);
  assert.match(bottom, /accept = CHAT_FILE_ACCEPT/);
  assert.match(bottom, /accept=\{accept\}/);
  assert.match(bottom, /acceptTypeLabel\(/);
  assert.match(bottom, /REFERENCE_UPLOAD_CARD_CLASS/);
  assert.match(agent, /accept=\{CHAT_FILE_ACCEPT\}/);
  assert.match(agent, /REFERENCE_UPLOAD_CARD_CLASS/);
  assert.match(works, /search\)\.get\("work"\)/);
  assert.doesNotMatch(menu, /hidden sm:inline/);
  assert.doesNotMatch(toolbar, /hidden sm:inline/);
  assert.doesNotMatch(i18n, /\|\| key\)/);
  for (const locale of ["zh-CN", "en-US", "ja-JP", "ko-KR", "vi-VN"]) {
    const text = readFileSync(new URL(`../i18n/locales/${locale}.ts`, import.meta.url), "utf8");
    assert.match(text, /"common.openMenu": "(?!common\.openMenu)[^"]+"/);
    assert.match(text, /"workspace.settleByOutputSeconds": "/);
  }
});
