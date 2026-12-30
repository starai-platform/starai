import assert from "node:assert/strict";
import test from "node:test";
import { answerError, initialAnswers, safeFormLink, buttonColors } from "./answers.ts";
import { formLabels } from "./labels.ts";
import { formReturnPath, consumeOAuthForm, rememberOAuthForm } from "../../lib/form-login.ts";

test("form drafts preserve compatible fields only and always re-confirm consent", () => {
  const prior = [
    { id: "title", type: "heading" },
    { id: "name", type: "text" },
    { id: "old", type: "text" },
    { id: "role", type: "checkbox", options: [{ id: "A" }, { id: "B" }] },
    { id: "agreement", type: "consent" },
    { id: "type", type: "radio" },
  ];
  const current = [
    prior[0], { ...prior[1], label: "New name" },
    { ...prior[3], options: [{ id: "A" }, { id: "C" }] },
    prior[4], { id: "type", type: "number" },
    { id: "city", type: "select", options: [{ id: "x" }], default_value: "x" },
  ];
  assert.deepEqual(initialAnswers(current, prior, {
    name: "Ada", old: "removed", role: ["A", "B"], agreement: true, type: "other",
  }), { name: "Ada", role: ["A"], agreement: false, type: "", city: "x" });
});

test("field validation matches submission constraints, including optional blanks and Unicode", () => {
  const words = formLabels("en-US");
  const error = (type, value, constraints = {}) => answerError({ id: "a", type, ...constraints }, value, words);
  assert.equal(error("consent", false, { required: true }), words.required);
  assert.equal(error("text", "  ", { required: true }), words.required);
  assert.equal(error("text", "🚀", { max_length: 1 }), "");
  assert.equal(error("email", "wrong@host"), words.email);
  assert.equal(error("email", "a+b@example.org"), "");
  assert.equal(error("phone", "+86 123-4567-8901"), "");
  assert.equal(error("phone", "123"), words.phone);
  assert.equal(error("number", "1.2", { integer: true }), words.integer);
  assert.equal(error("number", "0", { min: 0, required: true }), "");
  assert.ok(error("date", "2026-01-09", { max: "2026-01-08" }));
  assert.ok(error("checkbox", ["a", "b"], { max: 1 }));
  assert.equal(error("checkbox", [], { min: 2 }), "");
});

test("only local forms and the signed source survive login", () => {
  const path = "/f/Test_code-123?source=banner.15.2.sig_H-i";
  assert.equal(formReturnPath(path + "&next=https://other.test"), path);
  assert.equal(formReturnPath("/f/a?source=%2F%2Fother.test"), "/f/a");
  for (const input of ["/", "/app", "//other.test/f/a", "/f/a/../b", "/f/a%2F", "https://host/f/a"]) {
    assert.equal(formReturnPath(input), "");
  }
});

test("OAuth form target is consumed once, expires and is cleared on ordinary login", () => {
  const orig = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage");
  let entry;
  Object.defineProperty(globalThis, "sessionStorage", { configurable: true, value: {
    getItem: () => entry, setItem: (_, v) => { entry = v; }, removeItem: () => { entry = null; },
  } });
  try {
    rememberOAuthForm("/f/test?source=channel");
    assert.equal(consumeOAuthForm(), "/f/test?source=channel");
    assert.equal(consumeOAuthForm(), "");
    entry = JSON.stringify({ to: "/f/test", expires: 1 });
    assert.equal(consumeOAuthForm(), "");
    rememberOAuthForm("/f/test");
    rememberOAuthForm("/app");
    assert.equal(consumeOAuthForm(), "");
  } finally {
    if (orig) Object.defineProperty(globalThis, "sessionStorage", orig);
    else delete globalThis.sessionStorage;
  }
});

test("links and colors are limited to supported forms", () => {
  assert.equal(safeFormLink("/privacy?lang=en"), "/privacy?lang=en");
  assert.equal(safeFormLink("https://example.org/event"), "https://example.org/event");
  for (const input of ["javascript:alert(1)", "http://example.org/", "//evil", "/%2fevil", "/%5Cevil", "/x%0A", "https://user@example.org/", "/%zz"]) {
    assert.equal(safeFormLink(input), "");
  }
  assert.equal(buttonColors("red").backgroundColor, "#12D6A3");
  assert.equal(buttonColors("#151515").color, "#fff");
  assert.equal(buttonColors("#FAFAFA").color, "#000");
});
