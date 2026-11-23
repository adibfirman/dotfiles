import { test } from "node:test";
import assert from "node:assert/strict";
import {
  canSaveDraft,
  draftFile,
  draftRows,
  draftToRemove,
  parseRequest,
  pasteLine,
  pasteName,
  requestText,
  slugOf,
} from "../model.js";

test("pasteName uses the local date and time, zero padded", () => {
  assert.equal(pasteName(new Date(2026, 10, 23, 9, 5, 7)), "pasted-20261123-090507.png");
});

test("pasteLine gives the path only for exit code 0", () => {
  assert.equal(pasteLine(0, "/p/a.png"), "/p/a.png");
  assert.equal(pasteLine(1, "/p/a.png"), null);
  assert.equal(pasteLine(2, "/p/a.png"), null);
  assert.equal(pasteLine(null, "/p/a.png"), null);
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
