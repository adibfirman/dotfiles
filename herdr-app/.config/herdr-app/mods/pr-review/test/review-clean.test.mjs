import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { cleanReview } from "../review-clean.js";
import { reviewStep, isFinished, isPolled } from "../review.js";

const ROOT = "/d/pr-review";
const HOME = "/home/u";
const CLONE = `${ROOT}/reviews/acme/shop-42/repo`;
const card = (extra = {}) => ({
  pr: { owner: "acme", repo: "shop", number: 42 },
  title: "Fix",
  step: "reviewing",
  workspace: "w-space",
  ...extra,
});

const FIXTURE = JSON.stringify({
  result: {
    source: { source_checkout_path: CLONE },
    worktrees: [
      { branch: "review/pr-42-head", main_checkout: CLONE, open_workspace_id: "w-head", path: `${ROOT}/reviews/acme/shop-42/wt-head` },
      { branch: "review/pr-42-base", main_checkout: CLONE, open_workspace_id: "w-base", path: `${ROOT}/reviews/acme/shop-42/wt-base` },
      { branch: "review/pr-42-head", main_checkout: "/d/other/repo", open_workspace_id: "w-other", path: "/d/other/wt" },
    ],
  },
});

function makeDeps({ listThrows = false } = {}) {
  const execs = [];
  const runs = [];
  const removed = [];
  const deps = {
    root: ROOT,
    home: HOME,
    exec: async (cmd, args) => {
      execs.push([cmd, args]);
      if (cmd === "herdr" && args[1] === "list") {
        if (listThrows) throw new Error("list failed");
        return { code: 0, stdout: FIXTURE, stderr: "" };
      }
      return { code: 0, stdout: "", stderr: "" };
    },
    run: async (name, args) => { runs.push([name, args]); },
    spaces: () => [{ id: "w-space", name: "🔍 shop #42 Fix" }],
    removeDir: async (p) => { removed.push(p); },
  };
  return { deps, execs, runs, removed };
}

const SESSION = `${HOME}/.claude/projects/-d-pr-review-reviews-acme-shop-42`;

test("cleanup: closes the space, removes the clone worktrees, the folder, and the session", async () => {
  const { deps, execs, runs, removed } = makeDeps();
  await cleanReview(deps, card());
  assert.deepEqual(runs, [["space.close", { id: "w-space", confirmed: true }]]);
  const removes = execs.filter(([c, a]) => c === "herdr" && a[1] === "remove").map(([, a]) => a[3]);
  assert.deepEqual(removes, ["w-head", "w-base"]);
  assert.deepEqual(removed, [`${ROOT}/reviews/acme/shop-42`]);
  assert.ok(execs.some(([c, a]) => c === "rm" && a.join(" ") === `-rf ${SESSION}`));
});

test("cleanup: R33 every rm path is safe and no command names .claude.json (R32)", async () => {
  const { deps, execs } = makeDeps();
  await cleanReview(deps, card());
  const listed = [`${ROOT}/reviews/acme/shop-42/wt-head`, `${ROOT}/reviews/acme/shop-42/wt-base`];
  const rms = execs.filter(([c]) => c === "rm");
  assert.ok(rms.length > 0);
  for (const [, args] of rms) {
    const path = args[args.length - 1];
    assert.ok(path.startsWith(`${ROOT}/`) || path === SESSION || listed.includes(path), path);
    assert.ok(!path.split("/").includes(".."));
  }
  for (const [c, a] of execs) {
    assert.ok(!`${c} ${a.join(" ")}`.includes(".claude.json"));
  }
});

test("step table: fail, start_begin, start_ok, agent_work, poll_active, poll", () => {
  const failed = { step: "failed", error: "e" };
  assert.equal(isFinished(failed), true);
  assert.equal(isFinished(reviewStep({ kind: "failed", error: "e" }, "working", true)), true);
  assert.equal(isFinished(reviewStep({ kind: "waiting", verdict: "approve", sha: "abc1234", review_url: "" }, "idle", true)), true);
  const asks = reviewStep({ kind: "asks", question: "q" }, "idle", true);
  assert.equal(isFinished(asks), false);
  const working = reviewStep({ kind: "none" }, "working", true);
  assert.equal(working.step, "reviewing");
  assert.equal(isFinished(working), false);
  assert.equal(isPolled("cloning", false), false);
  assert.equal(isPolled("cloning", true), true);
  assert.equal(isPolled("asks", false), true);
  assert.equal(isPolled("reviewing", false), true);
  assert.equal(isPolled("waiting", true), false);
  assert.equal(isPolled("failed", true), false);
});

test("drop: a card with no workspace still removes folder, worktrees, session", async () => {
  const { deps, execs, runs, removed } = makeDeps();
  deps.spaces = () => [];
  await cleanReview(deps, card({ workspace: undefined, step: "inbox" }));
  assert.deepEqual(runs, []);
  assert.equal(execs.filter(([c, a]) => c === "herdr" && a[1] === "remove").length, 2);
  assert.deepEqual(removed, [`${ROOT}/reviews/acme/shop-42`]);
  assert.ok(execs.some(([c, a]) => c === "rm" && a[1] === SESSION));
});

test("a failing worktree list does not stop the folder and session removal", async () => {
  const { deps, execs, removed } = makeDeps({ listThrows: true });
  await cleanReview(deps, card());
  assert.deepEqual(removed, [`${ROOT}/reviews/acme/shop-42`]);
  assert.ok(execs.some(([c, a]) => c === "rm" && a[1] === SESSION));
});

test("review-run.js ends the review in dropCard, startReview, pollReviews", () => {
  const src = readFileSync(new URL("../review-run.js", import.meta.url), "utf8");
  assert.ok(!src.includes("ACTIVE_STEPS"));
  for (const name of ["dropCard", "startReview", "pollReviews"]) {
    const start = src.indexOf(`function ${name}(`);
    assert.ok(start >= 0, name);
    const next = src.indexOf("\nexport ", start + 1);
    const body = src.slice(start, next < 0 ? undefined : next);
    assert.ok(body.includes("endReview("), name);
  }
});
