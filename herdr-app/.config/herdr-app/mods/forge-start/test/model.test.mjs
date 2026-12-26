import { test } from "node:test";
import assert from "node:assert/strict";
import {
  beginArgs,
  canSaveDraft,
  deleteDraftFile,
  draftFile,
  draftRows,
  draftToRemove,
  overrideSetArgs,
  parseRefs,
  parseRequest,
  pasteLine,
  pasteName,
  removeDraftAfterStart,
  requestText,
  saveDraftFile,
  slugOf,
  startArgs,
  startBlocked,
  branchText,
} from "../model.js";

test("branchText: a repo run shows its run branch, or the none text", () => {
  assert.equal(branchText({ branch: "fix/A", mode: "repo", repos: [] }, "this branch"), "fix/A");
  assert.equal(branchText({ branch: "", mode: "repo", repos: [] }, "this branch"), "this branch");
  assert.equal(branchText({ branch: "", mode: "repo" }, "no branch"), "no branch");
});

test("branchText: a workspace whose repos all share one branch shows it, also when the run branch differs", () => {
  assert.equal(branchText({ branch: "fix/A", mode: "workspace", repos: [{ branch: "x" }] }, "this branch"), "x");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/B" }, { branch: "fix/B" }] }, "this branch"), "fix/B");
});

test("branchText: a workspace with 2 or more repo branches shows the count, also when the run has its own branch", () => {
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/B" }, { branch: "fix/C" }, { branch: "fix/B" }] }, "this branch"), "workspace · 2 branches");
  assert.equal(branchText({ branch: "fix/A", mode: "workspace", repos: [{ branch: "fix/B" }, { branch: "fix/C" }, { branch: "fix/B" }] }, "this branch"), "workspace · 2 branches");
});

test("branchText: a workspace with one repo branch and one repo with none shows that branch", () => {
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "fix/D" }, { branch: "" }] }, "this branch"), "fix/D");
});

test("branchText: a workspace with no repo branch shows the run branch, or workspace when there is none", () => {
  assert.equal(branchText({ branch: "fix/A", mode: "workspace", repos: [{ branch: "" }, { branch: "" }] }, "this branch"), "fix/A");
  assert.equal(branchText({ branch: "", mode: "workspace", repos: [{ branch: "" }, { branch: "" }] }, "this branch"), "workspace");
  assert.equal(branchText({ branch: "", mode: "workspace" }, "this branch"), "workspace");
});

/** An in-memory io. Options: failMkdir, failRm (rm rejects), keepOnRm (rm resolves but the file stays), dropWrite (write resolves but stores nothing). */
function fakeIo({ failMkdir = false, failRm = false, keepOnRm = false, dropWrite = false } = {}) {
  const files = new Map();
  const writes = [];
  return {
    files,
    writes,
    async mkdir() {
      if (failMkdir) throw new Error("mkdir failed");
    },
    async write(file, text, expected) {
      writes.push({ file, expected });
      if (!dropWrite) files.set(file, text);
    },
    async rm(file) {
      if (failRm) throw new Error("rm failed");
      if (!keepOnRm) files.delete(file);
    },
    async read(file) {
      if (!files.has(file)) throw new Error("missing: " + file);
      return files.get(file);
    },
  };
}

test("startArgs for a repo with no branch uses --here", () => {
  assert.deepEqual(startArgs({ file: "/i/a.md" }), ["start", "/i/a.md", "--here", "--explore", "auto"]);
});

test("startArgs for a repo with a branch uses --branch and no --here", () => {
  assert.deepEqual(
    startArgs({ file: "/i/a.md", branch: "feat/ABC-123" }),
    ["start", "/i/a.md", "--branch", "feat/ABC-123", "--explore", "auto"],
  );
});

test("startArgs for a workspace with 2 repos adds one --repo each and no --here", () => {
  assert.deepEqual(
    startArgs({ file: "/i/a.md", workspace: true, branch: "feat/x", repos: ["api", "web-app"] }),
    ["start", "/i/a.md", "--branch", "feat/x", "--repo", "api", "--repo", "web-app", "--explore", "auto"],
  );
});

test("startArgs passes explore me", () => {
  assert.deepEqual(startArgs({ file: "/i/a.md", explore: "me" }), ["start", "/i/a.md", "--here", "--explore", "me"]);
});

test("startArgs adds --space when a space is set", () => {
  assert.deepEqual(
    startArgs({ file: "/i/a.md", explore: "me", space: "sp-1" }),
    ["start", "/i/a.md", "--here", "--explore", "me", "--space", "sp-1"],
  );
});

test("startArgs adds one --ref per reference, in order, after the other flags", () => {
  assert.deepEqual(
    startArgs({ file: "/i/a.md", explore: "me", space: "sp-1", refs: ["INT-639", "https://x.atlassian.net/wiki/p/1"] }),
    ["start", "/i/a.md", "--here", "--explore", "me", "--space", "sp-1", "--ref", "INT-639", "--ref", "https://x.atlassian.net/wiki/p/1"],
  );
});

test("startArgs adds no --ref when there are no references", () => {
  assert.equal(startArgs({ file: "/i/a.md", refs: [] }).includes("--ref"), false);
  assert.deepEqual(startArgs({ file: "/i/a.md" }), ["start", "/i/a.md", "--here", "--explore", "auto"]);
});

test("beginArgs for a repo with no branch uses --run and --here", () => {
  assert.deepEqual(
    beginArgs({ run: "/runs/1", file: "/i/a.md" }),
    ["begin", "--run", "/runs/1", "/i/a.md", "--here", "--explore", "auto"],
  );
});

test("beginArgs for a repo with a branch uses --branch and no --here", () => {
  assert.deepEqual(
    beginArgs({ run: "/runs/1", file: "/i/a.md", branch: "  feat/ABC-123  " }),
    ["begin", "--run", "/runs/1", "/i/a.md", "--branch", "feat/ABC-123", "--explore", "auto"],
  );
});

test("beginArgs for a workspace adds --repo flags without --here, plus --explore and --ref flags", () => {
  assert.deepEqual(
    beginArgs({
      run: "/runs/1",
      file: "/i/a.md",
      workspace: true,
      repos: ["api", "web-app"],
      explore: "me",
      refs: ["INT-639", "https://x.atlassian.net/wiki/p/1"],
    }),
    [
      "begin",
      "--run",
      "/runs/1",
      "/i/a.md",
      "--repo",
      "api",
      "--repo",
      "web-app",
      "--explore",
      "me",
      "--ref",
      "INT-639",
      "--ref",
      "https://x.atlassian.net/wiki/p/1",
    ],
  );
});

test("parseRefs trims each line, drops blank lines and repeats, and keeps the order", () => {
  assert.deepEqual(parseRefs("  INT-639  \n\n   \nhttps://example.com/a\nINT-639\n  ./notes/spec.md  \n"), [
    "INT-639",
    "https://example.com/a",
    "./notes/spec.md",
  ]);
  assert.deepEqual(parseRefs(""), []);
  assert.deepEqual(parseRefs("\n  \n"), []);
});

test("a draft keeps the references text through save and load", () => {
  const refs = parseRefs("INT-639\n\nhttps://example.com/a\nINT-639");
  const text = requestText({ branch: "", repos: [], refs, goal: "g" });
  const back = parseRequest(text);
  assert.deepEqual(back.refs, ["INT-639", "https://example.com/a"]);
  assert.equal(back.refs.join("\n"), "INT-639\nhttps://example.com/a");
});

test("startBlocked stops a workspace run with no branch, and allows one with a branch", () => {
  assert.match(startBlocked({ workspace: true, branch: "" }), /needs a branch name/);
  assert.match(startBlocked({ workspace: true, branch: "   " }), /needs a branch name/);
  assert.equal(startBlocked({ workspace: true, branch: "feat/x" }), null);
});

test("startBlocked allows a repo run with no branch", () => {
  assert.equal(startBlocked({ workspace: false, branch: "" }), null);
});

test("requestText and parseRequest round trip a full request", () => {
  const x = { branch: "fix/INTR-1", repos: ["a", "b"], refs: ["refs/x.png"], goal: "first line\nsecond line" };
  assert.deepEqual(parseRequest(requestText(x)), x);
});

test("requestText and parseRequest round trip a request with no branch, repos or refs", () => {
  const x = { branch: "", repos: [], refs: [], goal: "only goal" };
  assert.deepEqual(parseRequest(requestText(x)), x);
});

test("requestText writes branch none when the branch is empty", () => {
  const text = requestText({ branch: "", repos: [], refs: [], goal: "g" });
  assert.ok(text.includes("branch: none\n"));
  assert.equal(parseRequest(text).branch, "");
});

test("parseRequest reads text without front matter as goal only", () => {
  assert.deepEqual(parseRequest("  just a goal \n"), { branch: "", repos: [], refs: [], goal: "just a goal" });
});

test("slugOf takes the first four words", () => {
  assert.equal(slugOf("Add Save Draft to the forge UI now"), "add-save-draft-to");
  assert.equal(slugOf("!!!"), "run");
});

test("canSaveDraft needs a space, a repo and a goal that is not blank", () => {
  assert.equal(canSaveDraft({ space: "", repo: "r", goal: "g" }), false);
  assert.equal(canSaveDraft({ space: "s", repo: null, goal: "g" }), false);
  assert.equal(canSaveDraft({ space: "s", repo: "r", goal: "   " }), false);
  assert.equal(canSaveDraft({ space: "s", repo: "r", goal: "g" }), true);
});

test("draftRows drops an entry with an empty goal and titles by the first goal line", () => {
  const rows = draftRows([
    { file: "/i/empty.md", text: requestText({ branch: "", repos: [], refs: [], goal: "" }) },
    { file: "/i/two.md", text: requestText({ branch: "", repos: [], refs: [], goal: "a\nb" }) },
  ]);
  assert.equal(rows.length, 1);
  assert.equal(rows[0].file, "/i/two.md");
  assert.equal(rows[0].title, "a");
  assert.equal(rows[0].goal, "a\nb");
});

test("draftFile makes a new name when nothing is bound, and keeps the bound file", () => {
  assert.equal(draftFile("/i", null, "Add Save Draft", "abc1"), "/i/add-save-draft-abc1.md");
  const bound = draftFile("/i", null, "Add Save Draft", "abc1");
  assert.equal(draftFile("/i", bound, "Add Save Draft", "zzz9"), bound);
  assert.equal(draftFile("/i", bound, "Changed goal", "zzz9"), bound);
});

test("draftToRemove gives the bound file only when Start worked", () => {
  assert.equal(draftToRemove("/i/f.md", true), "/i/f.md");
  assert.equal(draftToRemove("/i/f.md", false), null);
  assert.equal(draftToRemove(null, true), null);
});

test("saveDraftFile writes the file, reads it back and returns Draft saved.", async () => {
  const io = fakeIo();
  const result = await saveDraftFile(io, { dir: "/d", file: "/d/a.md", text: "t", expected: "e" });
  assert.equal(result, "Draft saved.");
  assert.equal(io.files.get("/d/a.md"), "t");
  assert.deepEqual(io.writes, [{ file: "/d/a.md", expected: "e" }]);
});

test("saveDraftFile throws and does not return Draft saved. when the file is not readable", async () => {
  const io = fakeIo({ dropWrite: true });
  await assert.rejects(saveDraftFile(io, { dir: "/d", file: "/d/a.md", text: "t", expected: null }), /The draft file was not written/);
});

test("saveDraftFile rejects when mkdir rejects", async () => {
  const io = fakeIo({ failMkdir: true });
  await assert.rejects(saveDraftFile(io, { dir: "/d", file: "/d/a.md", text: "t", expected: null }), /mkdir failed/);
  assert.equal(io.writes.length, 0);
});

test("deleteDraftFile removes the file and resolves", async () => {
  const io = fakeIo();
  io.files.set("/d/a.md", "t");
  await deleteDraftFile(io, "/d/a.md");
  assert.equal(io.files.has("/d/a.md"), false);
});

test("deleteDraftFile rejects when rm rejects", async () => {
  const io = fakeIo({ failRm: true });
  io.files.set("/d/a.md", "t");
  await assert.rejects(deleteDraftFile(io, "/d/a.md"), /rm failed/);
});

test("deleteDraftFile rejects with Could not delete when the file stays", async () => {
  const io = fakeIo({ keepOnRm: true });
  io.files.set("/d/a.md", "t");
  await assert.rejects(deleteDraftFile(io, "/d/a.md"), /Could not delete/);
});

test("removeDraftAfterStart removes the bound file when Start worked", async () => {
  const io = fakeIo();
  io.files.set("/d/a.md", "t");
  await removeDraftAfterStart(io, "/d/a.md", true);
  assert.equal(io.files.has("/d/a.md"), false);
});

test("removeDraftAfterStart keeps the file when Start failed or nothing is bound", async () => {
  const io = fakeIo();
  io.files.set("/d/a.md", "t");
  await removeDraftAfterStart(io, "/d/a.md", false);
  await removeDraftAfterStart(io, null, true);
  assert.equal(io.files.get("/d/a.md"), "t");
});

test("removeDraftAfterStart resolves even when rm rejects", async () => {
  const io = fakeIo({ failRm: true });
  io.files.set("/d/a.md", "t");
  await assert.doesNotReject(removeDraftAfterStart(io, "/d/a.md", true));
});

test("pasteName uses the local date and time, zero padded", () => {
  assert.equal(pasteName(new Date(2026, 10, 23, 9, 5, 7)), "pasted-20261123-090507.png");
});

test("pasteLine gives the path only for exit code 0", () => {
  assert.equal(pasteLine(0, "/p/a.png"), "/p/a.png");
  assert.equal(pasteLine(1, "/p/a.png"), null);
  assert.equal(pasteLine(2, "/p/a.png"), null);
  assert.equal(pasteLine(null, "/p/a.png"), null);
});

test("modelText: the model and the effort of a role on one line", async () => {
  const { modelText } = await import("../model.js");
  assert.equal(modelText({ model: "opus", effort: "high" }), "opus · effort high");
  assert.equal(modelText({ model: "sonnet" }), "sonnet");
  assert.equal(modelText({ effort: "low" }), "default · effort low");
  assert.equal(modelText({}), "not set");
  assert.equal(modelText("sonnet"), "sonnet");
  assert.equal(modelText({ agent: "agy", model: "gemini-4-neon-medium", effort: "high" }), "agy · gemini-4-neon-medium · effort high");
  assert.equal(modelText({ agent: "claude", model: "sonnet" }), "claude · sonnet");
});

test("overrideSetArgs skips empty entries and formats --agent, --model, --effort", () => {
  assert.deepEqual(overrideSetArgs("/runs/1", null), []);
  assert.deepEqual(
    overrideSetArgs("/runs/1", {
      explore: null,
      plan: {},
      code: { agent: "", model: "", effort: "" },
      review: { model: "opus", effort: "high" },
      implement: { agent: "agy", model: "gemini-4-neon-medium", effort: "medium" },
      commit: { effort: "low" },
    }),
    [
      ["models", "set", "--run", "/runs/1", "review", "--model", "opus", "--effort", "high"],
      ["models", "set", "--run", "/runs/1", "implement", "--agent", "agy", "--model", "gemini-4-neon-medium", "--effort", "medium"],
      ["models", "set", "--run", "/runs/1", "commit", "--effort", "low"],
    ],
  );
});

