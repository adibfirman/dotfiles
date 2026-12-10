import { test } from "node:test";
import assert from "node:assert/strict";
import {
  parsePlan, totalChanges, confirmLabel, confirmDanger, enterConfirms,
  messageLines, deleteRows, keepRows, removeArgs, successText,
  changedRows, cleanCount, cleanMessageLines, cleanDeleteRows, cleanKeepRows, cleanArgs, cleanSuccessText,
} from "../plan.js";

const mk = (...changes) => ({
  id: "r1",
  title: "My run",
  dir: "/runs/r1",
  agents: ["t1", "t2"],
  delete: changes.map((c, i) => ({ path: `/wt/${i}`, branch: `b${i}`, changes: c })),
  keep: [{ path: "/main", reason: "the run did not make it" }],
  folder: "/runs/r1",
});

test("parsePlan: parses json and throws on bad input", () => {
  assert.equal(parsePlan('{"id":"a"}').id, "a");
  assert.throws(() => parsePlan("nope"), /forge remove --plan gave no plan/);
  assert.throws(() => parsePlan(""), /forge remove --plan gave no plan/);
  assert.throws(() => parsePlan("null"), /forge remove --plan gave no plan/);
});

test("totalChanges: sums delete changes (R22 R23)", () => {
  assert.equal(totalChanges(mk(0, 2, 3)), 5);
  assert.equal(totalChanges(mk()), 0);
});

test("confirmLabel: 0, 1, 3 changes and busy (R22 R23)", () => {
  assert.equal(confirmLabel(mk(0), false), "Remove");
  assert.equal(confirmLabel(mk(1), false), "Remove with 1 change");
  assert.equal(confirmLabel(mk(1, 2), false), "Remove with 3 changes");
  assert.equal(confirmLabel(mk(3), true), "Removing…");
});

test("confirmDanger: true only with changes (R22)", () => {
  assert.equal(confirmDanger(mk(0)), false);
  assert.equal(confirmDanger(mk(0, 1)), true);
});

test("enterConfirms: false with changes (R23)", () => {
  assert.equal(enterConfirms(mk(0)), true);
  assert.equal(enterConfirms(mk(2)), false);
});

test("messageLines: title, closes its forge window, branches stay (R16 R17 R18)", () => {
  const lines = messageLines(mk(0));
  assert.equal(lines[0], "My run");
  assert.ok(lines.some((l) => l.includes("closes its forge window")));
  assert.ok(lines.some((l) => l.includes("2 live agents")));
  assert.ok(lines.some((l) => l.includes("/runs/r1")));
  assert.ok(lines.some((l) => l.includes("branches stay") || l.includes("The branches stay.")));
  assert.equal(messageLines({ ...mk(0), title: "" })[0], "r1");
});

test("deleteRows: path plus changed count (R19 R20)", () => {
  const rows = deleteRows(mk(0, 1, 4));
  assert.deepEqual(rows[0], { path: "/wt/0", text: "/wt/0" });
  assert.equal(rows[1].text, "/wt/1 — 1 file changed");
  assert.equal(rows[2].text, "/wt/2 — 4 files changed");
});

test("keepRows: path and reason (R21)", () => {
  assert.deepEqual(keepRows(mk(0)), [{ path: "/main", reason: "the run did not make it" }]);
});

test("removeArgs: --force only with changes (R23)", () => {
  assert.deepEqual(removeArgs("/d", mk(0)), ["remove", "--run", "/d", "--yes"]);
  assert.deepEqual(removeArgs("/d", mk(2)), ["remove", "--run", "/d", "--yes", "--force"]);
});

test("successText: no worktrees stay, only branches stay (R43)", () => {
  const t = successText(mk(0));
  assert.equal(t, "My run: stopped, worktrees deleted, run folder deleted. The branches stay.");
  assert.ok(!t.includes("worktrees stay"));
  assert.equal(t.replaceAll("branches stay", "").includes("stay"), false);
});

test("clean mode: rows, counts, args and texts of forge pr clean", () => {
  const plan = {
    id: "r1",
    title: "My run",
    dir: "/runs/r1",
    delete: [
      { repo: "app", pr: 9, path: "/wt/app", branch: "b", changes: 0 },
      { repo: "api", pr: 4, path: "/wt/api", branch: "b", changes: 2 },
      { repo: "cli", pr: 5, path: "/wt/cli", branch: "b", changes: 0 },
    ],
    keep: [
      { repo: "web", pr: 3, path: "/wt/web", reason: "the pull request is not merged" },
      { repo: "doc", path: "", reason: "the branch has no pull request" },
    ],
  };
  assert.equal(cleanCount(plan), 2);
  assert.deepEqual(changedRows(plan), [{ path: "/wt/api", text: "/wt/api — 2 files changed" }]);
  assert.deepEqual(cleanDeleteRows(plan).map((r) => r.text), ["#9 app — /wt/app", "#4 api — /wt/api", "#5 cli — /wt/cli"]);
  assert.deepEqual(cleanKeepRows(plan), [
    { path: "/wt/web", reason: "#3 the pull request is not merged" },
    { path: "doc", reason: "the branch has no pull request" },
  ]);
  assert.deepEqual(cleanArgs("/runs/r1", false), ["pr", "clean", "--run", "/runs/r1", "--yes"]);
  assert.deepEqual(cleanArgs("/runs/r1", true), ["pr", "clean", "--run", "/runs/r1", "--yes", "--force"]);
  assert.equal(cleanMessageLines(plan)[0], "My run");
  assert.equal(
    cleanSuccessText(plan, "deleted worktree /wt/app\ncleaned pull request #9 of repo app\n"),
    "My run: 1 worktree of merged pull requests deleted. The run and the branches stay.",
  );
});
