import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import ts from "typescript";

const source = ts.createSourceFile("shell.tsx", readFileSync(new URL("../components/AppShell.tsx", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
const shell = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "AppShell");
const effect = shell.body.statements.find(node => ts.isExpressionStatement(node) && ts.isCallExpression(node.expression) && node.expression.expression.getText(source) === "useEffect" && node.expression.arguments[0].getText(source).includes("const loadModel ="));
const compiled = ts.transpileModule(`(${effect.expression.arguments[0].getText(source)})`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;
const flush = () => new Promise(resolve => setImmediate(resolve));

function mount(code, state, read, refresh = read) {
  const listeners = new Map();
  const context = {
    activeModelCode: code,
    locale: "ja-JP",
    GENERAL_CREATIVE_AGENT_CODE: "creative-agent",
    apiForLocaleCached: read,
    apiForLocale: refresh,
    loadModelWorkspace: () => { state.workspaceStarted = true; return Promise.resolve(); },
    setActiveModel: value => { state.model = value; },
    setModelLoadFailed: value => { state.failed = value; },
    window: { addEventListener: (name, fn) => listeners.set(name, fn), removeEventListener: name => listeners.delete(name) },
    document: { visibilityState: "visible", addEventListener() {}, removeEventListener() {} },
  };
  return { cleanup: vm.runInNewContext(compiled, context)(), focus: () => listeners.get("focus")?.() };
}

test("model read failure can retry and a late result from the previous selection is ignored", async () => {
  const state = {};
  let finishOld;
  const old = mount("old", state, () => new Promise(resolve => { finishOld = resolve; }));
  assert.equal(state.workspaceStarted, true, "direct model navigation must start downloading the workspace before metadata resolves");
  old.cleanup();
  const failed = mount("new", state, async () => { throw new Error("network unavailable"); });
  await flush();
  assert.equal(state.failed, true);
  assert.equal(state.model, null);
  failed.cleanup();
  const retry = mount("new", state, async (path, locale) => {
    assert.equal(path, "/api/models/new");
    assert.equal(locale, "ja-JP");
    return { code: "new" };
  });
  await flush();
  assert.equal(state.failed, false);
  assert.equal(state.model.code, "new");
  finishOld({ code: "old" });
  await flush();
  assert.equal(state.model.code, "new");
  retry.cleanup();
});

test("a background refresh failure preserves the already loaded model", async () => {
  const state = {};
  const view = mount("chat", state, async () => ({ code: "chat" }), async () => { throw new Error("offline"); });
  await flush();
  view.focus();
  await flush();
  assert.equal(state.model.code, "chat");
  assert.equal(state.failed, false);
  view.cleanup();
});
