import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");
const main = read("../main.js");
const lineWith = (...parts) => {
  const found = main.split("\n").filter((l) => parts.every((p) => l.includes(p)));
  assert.equal(found.length, 1, `expected one line with ${parts.join(" + ")}`);
  return found[0];
};
const svgTag = (src) => src.match(/<svg[^>]*>/)[0].replace(/\s+class="[^"]*"/, "").replace(/\s+/g, " ");

test("R69 circle-x.svg holds the circle-x shape", () => {
  const svg = read("../../omarchy-chrome/circle-x.svg");
  for (const part of ["lucide-circle-x", "m15 9-6 6", "m9 9 6 6", 'r="10"']) {
    assert.ok(svg.includes(part), `missing ${part}`);
  }
});

test("R70 circle-x.svg has the same svg attributes as git-pull-request.svg", () => {
  assert.equal(
    svgTag(read("../../omarchy-chrome/circle-x.svg")),
    svgTag(read("../../omarchy-chrome/git-pull-request.svg")),
  );
});

test("R67 R68 R71 R73 R74 R75 header count icons", () => {
  const failure = lineWith('levelColor(t, "failure")', "counts.failure");
  const warning = lineWith('levelColor(t, "warning")', "counts.warning");
  assert.ok(failure.includes('ico("circle-x", 12)'));
  assert.ok(failure.includes(".gap(4)"));
  assert.ok(failure.includes(".items_center()"));
  assert.ok(warning.includes('ico("circle-alert", 12)'));
  assert.ok(warning.includes(".gap(4)"));
  assert.ok(warning.includes(".items_center()"));
});

test("R76 R77 counts hide at zero", () => {
  assert.ok(lineWith('levelColor(t, "failure")', "counts.failure").trim().startsWith(".when(counts.failure > 0"));
  assert.ok(lineWith('levelColor(t, "warning")', "counts.warning").trim().startsWith(".when(counts.warning > 0"));
});

test("R78 forge-window copy is identical", () => {
  assert.equal(main, read("../../forge-window/prs/main.js"));
});

test("R79 other icons stay", () => {
  for (const part of ["ico(icon.icon, 12)", 'ico("chevron-left", 13)', 'ico("layers", 12)', 'ico("external-link", 12)']) {
    assert.ok(main.includes(part), `missing ${part}`);
  }
});
