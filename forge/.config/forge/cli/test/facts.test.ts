import { expect, test } from "bun:test";
import { join } from "node:path";
import { fixMarks, outcomeOf, sigText, specInvariants, statusOf, summaryOf, type NodeFiles } from "../src/facts";

const MODEL = "/cycle/verify/models/no-loss";

/** A fake machine check that records each folder it gets and answers `answer` (or `answerFor` for one folder). */
function fakeCheck(answer: "PASS" | "FAIL" | "ERROR", answerFor?: Record<string, "PASS" | "FAIL" | "ERROR">) {
  const calls: string[] = [];
  const fn = (dir: string) => {
    calls.push(dir);
    return answerFor?.[dir.split("/").pop() ?? ""] ?? answer;
  };
  return { fn, calls };
}

const proof = (result: string | null, over: Partial<NodeFiles> = {}): NodeFiles => ({
  role: "proof-writer",
  output: "work\nSTATUS: done\n",
  live: false,
  slug: "no-loss",
  result,
  modelDir: MODEL,
  ...over,
});

const done = (role: NodeFiles["role"], body: string, over: Partial<NodeFiles> = {}): NodeFiles => ({
  role,
  output: `${body}\nSTATUS: done\n`,
  live: false,
  ...over,
});

test("no output: waiting while the terminal is live, agent gone when it is not", () => {
  const { fn } = fakeCheck("PASS");
  expect(outcomeOf({ role: "approver", output: null, live: true }, fn)).toEqual({ kind: "Waiting" });
  expect(outcomeOf({ role: "approver", output: null, live: false }, fn)).toEqual({ kind: "Broken", sig: 5 });
});

test("output with no STATUS line: waiting while live, agent gone when not", () => {
  const { fn } = fakeCheck("PASS");
  const text = "still writing\n";
  expect(outcomeOf({ role: "triage", output: text, live: true }, fn)).toEqual({ kind: "Waiting" });
  expect(outcomeOf({ role: "triage", output: text, live: false }, fn)).toEqual({ kind: "Broken", sig: 5 });
});

test("STATUS: failed: needs <x> is Broken 2 for each of the 4 roles", () => {
  const { fn } = fakeCheck("PASS");
  const text = "tried\nSTATUS: failed: needs curl\n";
  for (const role of ["proof-writer", "spec-fix", "approver", "triage"] as const) {
    expect(outcomeOf({ role, output: text, live: false }, fn)).toEqual({ kind: "Broken", sig: 2 });
  }
});

test("STATUS: failed with another reason is Broken 4", () => {
  const { fn } = fakeCheck("PASS");
  const text = "tried\nSTATUS: failed: the model does not type check\n";
  expect(outcomeOf({ role: "proof-writer", output: text, live: false, result: null }, fn)).toEqual({ kind: "Broken", sig: 4 });
});

test("proof-writer PASS: both machine checks pass gives Pass, and the checks get the model and mutant folders", () => {
  const { fn, calls } = fakeCheck("PASS");
  const r = outcomeOf(proof("VERDICT: PASS\nMUTATION: caught\n"), fn);
  expect(r).toEqual({ kind: "Pass" });
  expect(calls).toEqual([MODEL, join(MODEL, "mutant")]);
});

test("proof-writer PASS: a failing mutant check gives Broken 8", () => {
  const { fn, calls } = fakeCheck("PASS", { mutant: "FAIL" });
  expect(outcomeOf(proof("VERDICT: PASS\nMUTATION: caught\n"), fn)).toEqual({ kind: "Broken", sig: 8 });
  expect(calls).toEqual([MODEL, join(MODEL, "mutant")]);
});

test("proof-writer PASS: a failing model check gives Broken 8", () => {
  const { fn } = fakeCheck("ERROR");
  expect(outcomeOf(proof("VERDICT: PASS\nMUTATION: caught\n"), fn)).toEqual({ kind: "Broken", sig: 8 });
});

test("proof-writer PASS with MUTATION: not caught is Broken 9, and no check runs", () => {
  const { fn, calls } = fakeCheck("PASS");
  expect(outcomeOf(proof("VERDICT: PASS\nMUTATION: not caught\n"), fn)).toEqual({ kind: "Broken", sig: 9 });
  expect(calls).toEqual([]);
});

test("proof-writer COUNTEREXAMPLE with a Use case section and a passing cex check gives Cex", () => {
  const { fn, calls } = fakeCheck("PASS");
  const result = "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA user loses an order.\n";
  expect(outcomeOf(proof(result), fn)).toEqual({ kind: "Cex" });
  expect(calls).toEqual([join(MODEL, "cex")]);
});

test("proof-writer COUNTEREXAMPLE with a failing cex check gives Broken 8", () => {
  const { fn } = fakeCheck("FAIL");
  const result = "VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n## Use case\nA user loses an order.\n";
  expect(outcomeOf(proof(result), fn)).toEqual({ kind: "Broken", sig: 8 });
});

test("proof-writer COUNTEREXAMPLE with no Use case section gives Broken 6", () => {
  const { fn, calls } = fakeCheck("PASS");
  expect(outcomeOf(proof("VERDICT: COUNTEREXAMPLE\nMUTATION: n/a\n"), fn)).toEqual({ kind: "Broken", sig: 6 });
  expect(calls).toEqual([]);
});

test("proof-writer UNVERIFIED gives Broken 7", () => {
  const { fn } = fakeCheck("PASS");
  expect(outcomeOf(proof("VERDICT: UNVERIFIED\nMUTATION: n/a\n"), fn)).toEqual({ kind: "Broken", sig: 7 });
});

test("proof-writer with no result file gives Broken 6, and no check runs", () => {
  const { fn, calls } = fakeCheck("PASS");
  expect(outcomeOf(proof(null), fn)).toEqual({ kind: "Broken", sig: 6 });
  expect(calls).toEqual([]);
});

test("spec-fix: needs grill gives NeedsGrill", () => {
  const { fn } = fakeCheck("PASS");
  const out = "asked\nSTATUS: failed: needs grill: which API?\n";
  expect(outcomeOf({ role: "spec-fix", output: out, live: false }, fn)).toEqual({ kind: "NeedsGrill" });
});

test("spec-fix: a full output with every slug marked gives FixOk", () => {
  const { fn } = fakeCheck("PASS");
  const text = "## Fixes\n- rewrote D12\n## Invariants\n- a: same\n- b: changed: D12 changed\n";
  expect(outcomeOf(done("spec-fix", text, { specDraftExists: true, slugsBefore: ["a", "b"] }), fn)).toEqual({ kind: "FixOk" });
});

test("spec-fix: no Invariants section gives Broken 6", () => {
  const { fn } = fakeCheck("PASS");
  const text = "## Fixes\n- rewrote D12\n";
  expect(outcomeOf(done("spec-fix", text, { specDraftExists: true, slugsBefore: ["a"] }), fn)).toEqual({ kind: "Broken", sig: 6 });
});

test("spec-fix: one slug of the spec before the fix missing gives Broken 10", () => {
  const { fn } = fakeCheck("PASS");
  const text = "## Fixes\n- x\n## Invariants\n- a: same\n";
  expect(outcomeOf(done("spec-fix", text, { specDraftExists: true, slugsBefore: ["a", "b"] }), fn)).toEqual({ kind: "Broken", sig: 10 });
});

test("spec-fix: no SPEC.draft.md gives Broken 6", () => {
  const { fn } = fakeCheck("PASS");
  const text = "## Fixes\n- x\n## Invariants\n- a: same\n";
  expect(outcomeOf(done("spec-fix", text, { specDraftExists: false, slugsBefore: ["a"] }), fn)).toEqual({ kind: "Broken", sig: 6 });
});

test("approver: APPROVE, FIX and REGRILL give Approved, SendFix and Regrill", () => {
  const { fn } = fakeCheck("PASS");
  const body = "## Reason\nwhy\n## Findings\nnone\n";
  expect(outcomeOf(done("approver", `VERDICT: APPROVE\n${body}`), fn)).toEqual({ kind: "Approved" });
  expect(outcomeOf(done("approver", `VERDICT: FIX\n${body}`), fn)).toEqual({ kind: "SendFix" });
  expect(outcomeOf(done("approver", `VERDICT: REGRILL\n${body}`), fn)).toEqual({ kind: "Regrill" });
});

test("approver: a first line that is not a verdict gives Broken 6", () => {
  const { fn } = fakeCheck("PASS");
  expect(outcomeOf(done("approver", "Looks fine\n## Reason\nwhy\n## Findings\nnone\n"), fn)).toEqual({ kind: "Broken", sig: 6 });
});

test("triage: RETRY gives Retry, BLOCK gives GiveUp, neither gives Broken 6", () => {
  const { fn } = fakeCheck("PASS");
  expect(outcomeOf(done("triage", "RETRY: read the file with the Read tool"), fn)).toEqual({ kind: "Retry" });
  expect(outcomeOf(done("triage", "BLOCK: the repo has no test command"), fn)).toEqual({ kind: "GiveUp" });
  expect(outcomeOf(done("triage", "I looked at it"), fn)).toEqual({ kind: "Broken", sig: 6 });
});

test("sigText gives the signature text of each code", () => {
  expect(sigText(1, "no-loss")).toBe("counterexample no-loss");
  expect(sigText(2)).toBe("needs tool");
  expect(sigText(3)).toBe("wrong result for role");
  expect(sigText(4)).toBe("agent reported failure");
  expect(sigText(5)).toBe("agent gone");
  expect(sigText(6)).toBe("missing output parts");
  expect(sigText(7, "no-loss")).toBe("unverified no-loss");
  expect(sigText(8)).toBe("verdict not confirmed");
  expect(sigText(9)).toBe("vacuous model");
  expect(sigText(10)).toBe("invariant deleted");
});

test("statusOf returns the last STATUS line, or null", () => {
  expect(statusOf("a\nSTATUS: done\n")).toBe("done");
  expect(statusOf("a\nSTATUS: failed: needs curl\n")).toBe("failed: needs curl");
  expect(statusOf("no status here\n")).toBeNull();
});

test("summaryOf returns the SUMMARY line, or (no summary)", () => {
  expect(summaryOf("SUMMARY: fixed the cap\nSTATUS: done")).toBe("fixed the cap");
  expect(summaryOf("STATUS: done")).toBe("(no summary)");
});

test("fixMarks reads the same, changed and weakened marks", () => {
  const text = "## Invariants\n- a: same\n- b: changed: D12 changed\n- c: weakened: allows a stray\n";
  expect(fixMarks(text)).toEqual(new Map([["a", "same"], ["b", "changed"], ["c", "weakened"]]));
});

test("specInvariants reads the numbered lines under ## 5. and stops at the next heading", () => {
  const spec = [
    "# Spec",
    "## 4. Other",
    "1. nope: not this one",
    "## 5. Invariants",
    "1. no-loss: no order is lost",
    "2. one-cap: the cap holds",
    "## 6. Next",
    "3. after: ignored",
    "",
  ].join("\n");
  expect(specInvariants(spec)).toEqual([
    { slug: "no-loss", sentence: "no order is lost" },
    { slug: "one-cap", sentence: "the cap holds" },
  ]);
});

test("specInvariants reads a slug that has a note or bold marks before the colon", () => {
  const spec = [
    "## 5. Invariants",
    "1. one-btop (weakened): at most one terminal.",
    "2. fresh-survives: a cleanup never kills a new terminal.",
    "3. **paid-once** [changed in round 2]: an order is paid at most once.",
    "",
  ].join("\n");
  expect(specInvariants(spec)).toEqual([
    { slug: "one-btop", sentence: "at most one terminal." },
    { slug: "fresh-survives", sentence: "a cleanup never kills a new terminal." },
    { slug: "paid-once", sentence: "an order is paid at most once." },
  ]);
});
