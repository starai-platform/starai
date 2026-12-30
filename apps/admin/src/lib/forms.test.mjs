import test from "node:test";
import assert from "node:assert/strict";
import { block, duplicate, localTime, move, publicAddress, template, validTarget, validate } from "./forms.ts";

test("template fields, duplicate options and defaults have independent stable identifiers", () => {
  const first = template("活动报名");
  const second = template("活动报名");
  assert.equal(validate(first), undefined);
  assert.notEqual(first.blocks[0].id, second.blocks[0].id);
  const checkbox = block("checkbox");
  checkbox.default_value = [checkbox.options[0].id];
  const copy = duplicate(checkbox);
  assert.notEqual(copy.id, checkbox.id);
  assert.notEqual(copy.options[0].id, checkbox.options[0].id);
  assert.deepEqual(copy.default_value, [copy.options[0].id]);
  const radio = block("radio");
  radio.default_value = radio.options[1].id;
  const copiedRadio = duplicate(radio);
  assert.equal(copiedRadio.default_value, copiedRadio.options[1].id);
  const reordered = move(first.blocks, 0, 2);
  assert.equal(reordered[2].id, first.blocks[0].id);
  assert.equal(move(reordered, -1, 2), reordered);
});

test("publishing catches invalid form and field constraints", () => {
  const d = template("空白表单");
  assert.ok(validate(d));
  d.title = "报名";
  d.blocks = [block("carousel"), block("number")];
  assert.equal(validate(d).id, d.blocks[0].id);
  d.blocks[0].slides = [{ url: "/uploads/a.webp" }];
  d.blocks[1].min = 5;
  d.blocks[1].max = 2;
  assert.equal(validate(d).id, d.blocks[1].id);
  d.blocks[1] = block("select", "课程", ["重复", " 重复"]);
  assert.equal(validate(d).id, d.blocks[1].id);
  d.blocks[1] = block("phone");
  d.rules.access = "public";
  assert.ok(validate(d));
  d.rules.unique_by = [d.blocks[1].id];
  assert.ok(validate(d));
  d.blocks[1].required = true;
  assert.equal(validate(d), undefined);
  d.rules.starts_at = d.rules.ends_at = "2026-10-12T03:00:00Z";
  assert.ok(validate(d));
});

test("share URLs use explicit site origin, exclude credentials and reject unsafe links", () => {
  assert.equal(publicAddress("https://front.example.org/", "a/b"), "https://front.example.org/f/a%2Fb");
  assert.equal(publicAddress("", "123"), "/f/123");
  assert.equal(publicAddress("https://user:pass@example.org", "123"), "/f/123");
  for (const value of [
    "javascript:alert(1)",
    "//example.org",
    "/%2fevil",
    "/%5csite",
    "/bad%0a",
    "https://a:b@invalid",
    "http://example.com",
    "https:///invalid.example",
  ])
    assert.equal(validTarget(value), false, value);
  assert.equal(validTarget("/terms"), true);
  assert.equal(validTarget("https://example.com?a=1&b=2"), true);
  const time = "2026-10-12T03:00:00Z";
  assert.equal(Date.parse(localTime(time)), Date.parse(time));
});
