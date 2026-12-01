import test from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync } from "node:fs";
import { BOX_GROUPS } from "../groups.js";

const source = readFileSync(new URL("../main.js", import.meta.url), "utf8");

const boxMethod = () => {
  const start = source.indexOf("  box(t, b) {");
  assert.ok(start >= 0, "main.js has a box(t, b) method");
  const end = source.indexOf("\n  }\n", start);
  return source.slice(start, end);
};

test("R10: the three box icons exist as svg files", () => {
  for (const name of ["circle-alert", "git-pull-request", "loader-circle"]) {
    assert.ok(source.includes(name), `main.js names ${name}`);
    assert.ok(existsSync(new URL(`../../omarchy-chrome/${name}.svg`, import.meta.url)), `${name}.svg exists`);
  }
});

test("R11: the box method renders the name and the count", () => {
  const box = boxMethod();
  assert.ok(box.includes("b.name"));
  assert.ok(box.includes("b.count"));
});

test("R14: the card view is gone from main.js", () => {
  for (const text of ["cardLabel", "card.title", "reviews-card-"]) {
    assert.ok(!source.includes(text), `main.js has no ${text}`);
  }
  assert.doesNotMatch(source, /\brow\(/, "main.js has no row( call");
});

test("R15: a box click opens the board through boxClick", () => {
  const box = boxMethod();
  assert.match(box, /on_click\([^\n]*this\.openBoard\(\)/);
  assert.match(source, /import\s*\{[^}]*\bboxClick\b[^}]*\}\s*from\s*"\.\/groups\.js"/);
});

test("R8, R9: the boxes render in one h_flex in the order of BOX_GROUPS", () => {
  assert.deepEqual(BOX_GROUPS, ["Needs you", "Inbox", "Reviewing"]);
  assert.match(source, /h_flex\(\)\.id\("reviews-boxes"\)[\s\S]*?\.children\(view\.boxes\.map\(/);
  assert.equal(source.split("view.boxes").length - 1, 1);
});
