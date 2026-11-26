import { test } from "node:test";
import { readFileSync } from "node:fs";
import assert from "node:assert/strict";

const read = (rel) => readFileSync(new URL(rel, import.meta.url), "utf8");
const main = read("../main.js");
const forgeMain = read("../../forge-window/prs/main.js");
const circleX = read("../../omarchy-chrome/circle-x.svg");
const pullRequest = read("../../omarchy-chrome/git-pull-request.svg");

const lineWith = (...parts) => {
  const found = main.split("\n").filter((l) => parts.every((p) => l.includes(p)));
  assert.equal(found.length, 1, `expected one line with ${parts.join(" + ")}`);
  return found[0];
};
const failureLine = () => lineWith('levelColor(t, "failure")', "counts.failure");
const warningLine = () => lineWith('levelColor(t, "warning")', "counts.warning");

const svgAttrs = (src) => {
  const tag = src.match(/<svg\b([^>]*)>/);
  assert.ok(tag, "svg opening tag exists");
  return tag[1].replace(/\bclass="[^"]*"/, "").replace(/\s+/g, " ").trim();
};

test("R69 circle-x.svg holds the circle-x shape", () => {
  for (const part of ["lucide-circle-x", "m15 9-6 6", "m9 9 6 6", 'r="10"']) {
    assert.ok(circleX.includes(part), `circle-x.svg contains ${part}`);
  }
});

test("R70 circle-x.svg has the same svg attributes as git-pull-request.svg", () => {
  assert.equal(svgAttrs(circleX), svgAttrs(pullRequest));
});

test("R67 R68 R71 R73 R74 R75 header count icons", () => {
  const failure = failureLine();
  assert.ok(failure.includes('ico("circle-x", 12)'));
  assert.ok(failure.includes(".gap(4)"));
  assert.ok(failure.includes(".items_center()"));
  const warning = warningLine();
  assert.ok(warning.includes('ico("circle-alert", 12)'));
  assert.ok(warning.includes(".gap(4)"));
  assert.ok(warning.includes(".items_center()"));
});

test("R76 R77 counts hide at zero", () => {
  assert.ok(failureLine().trimStart().startsWith(".when(counts.failure > 0"));
  assert.ok(warningLine().trimStart().startsWith(".when(counts.warning > 0"));
});

test("R78 forge-window copy is identical", () => {
  assert.equal(main, forgeMain);
});

test("R79 other icons stay", () => {
  for (const part of ["ico(icon.icon, 12)", 'ico("chevron-left", 13)', 'ico("layers", 12)', 'ico("external-link", 12)']) {
    assert.ok(main.includes(part), `main.js contains ${part}`);
  }
});
