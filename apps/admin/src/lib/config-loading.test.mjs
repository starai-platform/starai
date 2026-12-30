import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import vm from "node:vm";
import ts from "typescript";

const source = ts.createSourceFile("config.tsx", readFileSync(new URL("../app/admin/system-config/page.tsx", import.meta.url), "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
const page = source.statements.find(node => ts.isFunctionDeclaration(node) && node.name?.text === "SystemConfigPage");
const statement = page.body.statements.find(node => ts.isVariableStatement(node) && node.declarationList.declarations.some(declaration => declaration.name.getText(source) === "openTranslationManager"));
const compiled = ts.transpileModule(`${statement.getText(source)}; openTranslationManager;`, { compilerOptions: { target: ts.ScriptTarget.ES2022 } }).outputText;

test("translation editor opens only after the existing dictionary has loaded", async () => {
  for (const fail of [false, true]) {
    const events = [];
    const existing = [{ locale: "en-US", key: "existing", value: "keep me" }];
    const open = vm.runInNewContext(compiled, {
      Error,
      adminApi: async path => {
        assert.equal(path, "/system-configs?keys=ui_translation_overrides");
        if (fail) throw new Error("network interrupted");
        return { ui_translation_overrides: existing };
      },
      normalizeTranslationRows: rows => rows,
      ...Object.fromEntries(["TranslationLoading", "SaveErr", "TranslationRows", "TranslationErr", "TranslationMsg", "TranslationOpen"].map(key => [`set${key}`, value => events.push([key, value])])),
    });
    await open();
    assert.deepEqual(events[0], ["TranslationLoading", true]);
    assert.deepEqual(events.at(-1), ["TranslationLoading", false]);
    if (fail) {
      assert.ok(events.some(([key, value]) => key === "SaveErr" && value === "network interrupted"));
      assert.ok(!events.some(([key]) => key === "TranslationOpen" || key === "TranslationRows"), "a failed read must not expose an empty editor that could erase translations");
    } else {
      const loaded = events.findIndex(([key]) => key === "TranslationRows");
      const opened = events.findIndex(([key]) => key === "TranslationOpen");
      assert.equal(events[loaded][1], existing);
      assert.ok(loaded >= 0 && opened > loaded);
    }
  }
});
