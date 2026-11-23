import { expect, test } from "bun:test";
import { join } from "node:path";
import {
  changedLines,
  checkLaws,
  collectSteps,
  constantInvariants,
  decisionLines,
  defLines,
  findAnswers,
  invariantSlugs,
  lawMarks,
  specConflicts,
  mergedChanges,
  outcomeOf,
  planLines,
  promiseLines,
  proofSummary,
  recapProblem,
  refKind,
  roundQuestions,
  sigText,
  specDecisions,
  specInvariants,
  specPromises,
  statusOf,
  stepsOf,
  summaryOf,
  unreadableStepsOf,
  usedInvariantNames,
  type Checks,
  type NodeInput,
} from "../src/facts";

const LAW_DIR = "/cycle/verify/laws/no-loss";
const MODEL = "/cycle/verify/model/MODEL.bend";
const LAWS = "/cycle/verify/laws/no-loss/LAWS.bend";

/** The hash of each file by default: the model, the mutant model (another file), and every other file. */
const shaOf = (p: string): string => (p.endsWith(join("mutant", "MODEL.bend")) ? "h3" : p.endsWith("MODEL.bend") ? "h1" : "h2");

/** Checks that pass by default. `calls` records each folder given to `check`. */
function fakeChecks(over: Partial<Checks> = {}) {
  const calls: string[] = [];
  const checks: Checks = {
    check: (dir) => {
      calls.push(dir);
      return "PASS";
    },
    lawCheck: () => ({ ok: true, out: "" }),
    fileLines: () => 10,
    isCommit: () => true,
    sha: shaOf,
    ...over,
  };
  return { checks, calls };
}

/** An output file that ends with a done status. */
const done = (body: string): string => `${body}\nSTATUS: done\n`;

const LAWS_MD = (slugs: string[]): string =>
  [
    "# Laws",
    "## Invariants",
    ...slugs.map((s, i) => `${i + 1}. ${s}: a sentence\n   promise: P1`),
    "## Promises",
    `P1: ${slugs.join(", ")}`,
    "## Decisions",
    "D1: modelled",
  ].join("\n");

const SPEC_OK = [
  "## 1. Goal",
  "Build it.",
  "## 2. Decisions",
  "D1: use the file",
  "REF: src/a.ts:1",
  "## 3. Promises",
  "P1: nothing is lost",
  "## 4. Out of scope",
  "none",
].join("\n");

const grill = (over: Partial<Extract<NodeInput, { role: "grill" }>> = {}): NodeInput => ({
  role: "grill",
  last: false,
  output: done("NEXT: recap"),
  live: false,
  roundText: null,
  specText: SPEC_OK,
  ...over,
});

const findProof = (roundText: string | null, output: string): NodeInput => ({
  role: "find-proof",
  output,
  live: false,
  roundText,
});

const lawGen = (over: Partial<Extract<NodeInput, { role: "law-generate" }>> = {}): NodeInput => ({
  role: "law-generate",
  output: done("## Invariants\n- no-loss: new: first time\n## Fixes\n- none"),
  live: false,
  lawsMd: LAWS_MD(["no-loss"]),
  specText: SPEC_OK,
  modelExists: true,
  lawsRoot: "/cycle/verify/laws",
  lawFiles: ["no-loss"],
  slugsBefore: [],
  round: 0,
  changedBefore: [],
  cexSlugs: [],
  untestableSlugs: [],
  modelText: null,
  modelSha: "h1",
  prevModelSha: null,
  lawTexts: [],
  ...over,
});

/** The laws of a fix round: the base laws with one new decision line each, and the given ## Changed decisions lines. */
const FIX_MD = (changes: string[], decisions: string[] = []): string =>
  ["# Laws", "## Invariants", "1. no-loss: a sentence", "   promise: P1", "## Promises", "P1: no-loss", "## Decisions", "D1: modelled", ...decisions, "## Changed decisions", ...changes].join("\n");

const proofResult = (verdict: string, mutation: string, extra = ""): string =>
  `VERDICT: ${verdict}\nMUTATION: ${mutation}\n${extra}`;

const lawProof = (result: string | null, over: Partial<Extract<NodeInput, { role: "law-proof" }>> = {}): NodeInput => ({
  role: "law-proof",
  output: done("work"),
  live: false,
  dir: LAW_DIR,
  modelPath: MODEL,
  lawsPath: LAWS,
  stored: { model: "h1", laws: "h2" },
  result,
  texts: { law: null, model: null, mutantLaw: null, mutantModel: null },
  ...over,
});

const CHECK_OK = ["VERDICT: PASS", "## Laws", "- no-loss | src/x.ts:3 | holds", "## Review", "none", "## Tests", "ok"].join("\n");

const check = (output: string, lawSlugs: string[] = ["no-loss"]): NodeInput => ({
  role: "check",
  output: done(output),
  live: false,
  lawSlugs,
});

const triage = (body: string): NodeInput => ({
  role: "triage",
  output: done(body),
  live: false,
});

// generic rules

test("no output: waiting while the terminal is live, agent gone when it is not", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "implement", output: null, live: true }, checks)).toEqual({ kind: "Waiting" });
  expect(outcomeOf({ role: "implement", output: null, live: false }, checks)).toMatchObject({ kind: "Broken", sig: 5 });
});

test("output with no STATUS line: waiting while live, Broken 6 when the agent is gone", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "commit", output: "still writing\n", live: true }, checks)).toEqual({ kind: "Waiting" });
  expect(outcomeOf({ role: "commit", output: "still writing\n", live: false }, checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("STATUS: failed: needs <tool> is Broken 2, another failed reason is Broken 4", () => {
  const { checks } = fakeChecks();
  const needs = "tried\nSTATUS: failed: needs curl\n";
  const other = "tried\nSTATUS: failed: the model does not type check\n";
  for (const role of ["implement", "check", "commit", "triage"] as const) {
    const base = { role, output: needs, live: false } as NodeInput;
    expect(outcomeOf(base, checks)).toMatchObject({ kind: "Broken", sig: 2 });
    expect(outcomeOf({ ...base, output: other } as NodeInput, checks)).toMatchObject({ kind: "Broken", sig: 4 });
  }
});

test("a STATUS that is neither done nor failed is Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "implement", output: "STATUS: maybe\n", live: false }, checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

// grill

test("grill NEXT: questions with a question line gives More", () => {
  const { checks } = fakeChecks();
  const out = grill({ output: done("NEXT: questions"), roundText: "Q1 [fact]: what is the cap?\n", specText: null });
  expect(outcomeOf(out, checks)).toEqual({ kind: "More" });
});

test("grill NEXT: questions with no round file or no question line gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(grill({ output: done("NEXT: questions"), roundText: null }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
  expect(outcomeOf(grill({ output: done("NEXT: questions"), roundText: "just text\n" }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("grill NEXT: recap with 4 sections, a promise, and a REF or AGENT-DECISION per decision gives Pass", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(grill(), checks)).toEqual({ kind: "Pass" });
  const agent = SPEC_OK.replace("REF: src/a.ts:1", "AGENT-DECISION: plain choice");
  expect(outcomeOf(grill({ specText: agent }), checks)).toEqual({ kind: "Pass" });
});

test("grill NEXT: recap with a decision that has no REF or AGENT-DECISION gives Broken 6", () => {
  const { checks } = fakeChecks();
  const noRef = SPEC_OK.replace("REF: src/a.ts:1\n", "");
  expect(outcomeOf(grill({ specText: noRef }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("grill NEXT: recap with a missing section or no spec file gives Broken 6", () => {
  const { checks } = fakeChecks();
  const noThree = SPEC_OK.replace("## 3. Promises\nP1: nothing is lost\n", "");
  expect(outcomeOf(grill({ specText: noThree }), checks)).toEqual({ kind: "Broken", sig: 6, detail: 'SPEC.md has no section "3. Promises"' });
  const noFour = SPEC_OK.replace("## 4. Out of scope\nnone", "");
  expect(outcomeOf(grill({ specText: noFour }), checks)).toEqual({ kind: "Broken", sig: 6, detail: 'SPEC.md has no section "4. Out of scope"' });
  expect(outcomeOf(grill({ specText: null }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("grill NEXT: recap with no promise line gives Broken 6 with a detail", () => {
  const { checks } = fakeChecks();
  const noPromise = SPEC_OK.replace("P1: nothing is lost", "");
  expect(outcomeOf(grill({ specText: noPromise }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "the spec has no promise line of the form P<n>: <sentence>",
  });
});

test("grill with another first line gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(grill({ output: done("I think") }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

// find-proof

test("find-proof: each fact answer with a valid file reference gives Pass, a choice needs no answer", () => {
  const { checks } = fakeChecks();
  const round = "Q1 [fact]: where?\nQ2 [choice]: which?\n";
  const out = done("## Q1\nANSWER: in the cap\nREF: src/a.ts:4\n");
  expect(outcomeOf(findProof(round, out), checks)).toEqual({ kind: "Pass" });
});

test("find-proof: a fact question with no answer gives Broken 12", () => {
  const { checks } = fakeChecks();
  const round = "Q1 [fact]: where?\n";
  expect(outcomeOf(findProof(round, done("## Q1\nANSWER: x\n")), checks)).toMatchObject({ kind: "Broken", sig: 12 });
});

test("find-proof: a file reference past the last line gives Broken 12, and fileLines gets the path as written", () => {
  const paths: string[] = [];
  const { checks } = fakeChecks({ fileLines: (p) => (paths.push(p), 3) });
  const round = "Q1 [fact]: where?\n";
  expect(outcomeOf(findProof(round, done("## Q1\nANSWER: x\nREF: src/a.ts:9\n")), checks)).toMatchObject({ kind: "Broken", sig: 12 });
  expect(paths).toEqual(["src/a.ts"]);
});

test("find-proof: a commit reference that is not a commit of a worktree gives Broken 12", () => {
  const { checks } = fakeChecks({ isCommit: () => false });
  const round = "Q1 [fact]: when?\n";
  expect(outcomeOf(findProof(round, done("## Q1\nANSWER: x\nREF: commit abc1234\n")), checks)).toMatchObject({ kind: "Broken", sig: 12 });
});

// law-generate

test("law-generate: a complete output gives Pass", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen(), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: 0 invariants gives Broken 14, and any number from 1 gives no upper limit", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen({ lawsMd: "## Invariants\n" }), checks)).toMatchObject({ kind: "Broken", sig: 14 });
  const slugs = ["a", "b", "c", "d", "e", "f"];
  const out = done(["## Invariants", ...slugs.map((s) => `- ${s}: new: x`), "## Fixes", "- none"].join("\n"));
  expect(outcomeOf(lawGen({ output: out, lawsMd: LAWS_MD(slugs), lawFiles: slugs }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: an invariant with no promise gives Broken 3 and names the slug", () => {
  const { checks } = fakeChecks();
  const laws = LAWS_MD(["no-loss"]).replace("   promise: P1", "");
  expect(outcomeOf(lawGen({ lawsMd: laws }), checks)).toEqual({ kind: "Broken", sig: 3, detail: "invariant no-loss names no promise" });
});

test("law-generate: an invariant that names a promise the spec does not have gives Broken 3 with the id", () => {
  const { checks } = fakeChecks();
  const laws = LAWS_MD(["no-loss"]).replace("   promise: P1", "   promise: P9");
  expect(outcomeOf(lawGen({ lawsMd: laws }), checks)).toEqual({ kind: "Broken", sig: 3, detail: "invariant no-loss names P9, which the spec does not have" });
});

test("law-generate: a promise of the spec with no line in ## Promises gives Broken 6 with its id", () => {
  const { checks } = fakeChecks();
  const spec = SPEC_OK.replace("P1: nothing is lost", "P1: nothing is lost\nP2: nothing is doubled");
  expect(outcomeOf(lawGen({ specText: spec }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "promise P2 has no line in ## Promises" });
});

test("law-generate: a promise line that names a slug that is no invariant gives Broken 6 with the slug", () => {
  const { checks } = fakeChecks();
  const laws = LAWS_MD(["no-loss"]).replace("P1: no-loss", "P1: no-loss, ghost");
  expect(outcomeOf(lawGen({ lawsMd: laws }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "## Promises: P1 names ghost, which is no invariant" });
});

test("law-generate: a promise line and its invariant must name each other, both ways", () => {
  const { checks } = fakeChecks();
  const spec = SPEC_OK.replace("P1: nothing is lost", "P1: nothing is lost\nP2: nothing is doubled");
  const inv = LAWS_MD(["no-loss"]).replace("   promise: P1", "   promise: P2");
  expect(outcomeOf(lawGen({ lawsMd: inv, specText: spec }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "## Promises: P1 names no-loss, but the promise: line of no-loss does not name P1",
  });
  const line = LAWS_MD(["no-loss"]).replace("P1: no-loss", "P1: no-loss\nP2: no-loss");
  expect(outcomeOf(lawGen({ lawsMd: line, specText: spec }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "## Promises: P2 names no-loss, but the promise: line of no-loss does not name P2",
  });
});

test("law-generate: a decision of the spec with no line in ## Decisions gives Broken 6 with its id", () => {
  const { checks } = fakeChecks();
  const spec = SPEC_OK.replace("D1: use the file", "D1: use the file\nD2: keep the total");
  const laws = LAWS_MD(["no-loss"]);
  expect(outcomeOf(lawGen({ lawsMd: laws, specText: spec }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "decision D2 has no line in ## Decisions" });
});

test("law-generate: a decision that is not modelled with no reason gives Broken 6 with its id", () => {
  const { checks } = fakeChecks();
  const laws = LAWS_MD(["no-loss"]).replace("D1: modelled", "D1: not modelled:");
  expect(outcomeOf(lawGen({ lawsMd: laws }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "decision D1: not modelled has no reason" });
});

test("law-generate: a decision that is not modelled with a reason, beside a modelled one, gives Pass", () => {
  const { checks } = fakeChecks();
  const spec = SPEC_OK.replace("D1: use the file", "D1: use the file\nD2: the file is named paid.ts");
  const laws = LAWS_MD(["no-loss"]) + "\nD2: not modelled: a file name";
  expect(outcomeOf(lawGen({ lawsMd: laws, specText: spec }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: a decision line with neither form gives Broken 6 with its id", () => {
  const { checks } = fakeChecks();
  const laws = LAWS_MD(["no-loss"]).replace("D1: modelled", "D1: maybe");
  expect(outcomeOf(lawGen({ lawsMd: laws }), checks)).toEqual({ kind: "Broken", sig: 6, detail: 'decision D1: the line must be "modelled" or "not modelled: <reason>"' });
});

test("law-generate: a fix round needs ## Changed decisions; round 0 needs none", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen({ round: 1 }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "## Changed decisions is missing or empty in a fix round" });
  expect(outcomeOf(lawGen({ round: 0 }), checks)).toEqual({ kind: "Pass" });
  const changed = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nD1: use the file, then lock it | was: use the file | why: two callers write at once";
  expect(outcomeOf(lawGen({ lawsMd: changed, round: 1 }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: a changed line with no why part, or a promise marked new, gives Broken 6", () => {
  const { checks } = fakeChecks();
  const noWhy = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nD1: a sentence | was: old";
  expect(outcomeOf(lawGen({ lawsMd: noWhy, round: 1 }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "## Changed decisions: D1 has no why: part" });
  const newPromise = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nP2: a sentence | new | why: x";
  expect(outcomeOf(lawGen({ lawsMd: newPromise, round: 1 }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "## Changed decisions: P2 is a promise, it cannot be new" });
});

test("law-generate: round 2 adds no new rule, round 3 changes no rule, and a weaker promise is allowed in each round", () => {
  const { checks } = fakeChecks();
  const newRule = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nD2: a new rule | new | why: x";
  expect(outcomeOf(lawGen({ lawsMd: newRule, round: 2 }), checks)).toEqual({ kind: "Broken", sig: 3, detail: "fix round 2 adds no new rule, but D2 is new" });
  const ruleChange = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nD1: a rule | was: x | why: y";
  expect(outcomeOf(lawGen({ lawsMd: ruleChange, round: 2 }), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf(lawGen({ lawsMd: ruleChange, round: 3 }), checks)).toEqual({ kind: "Broken", sig: 3, detail: "fix round 3 only weakens a promise, but D1 changes a rule" });
  const weaker = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nP1: a weaker promise | was: nothing is lost | why: z";
  expect(outcomeOf(lawGen({ lawsMd: weaker, round: 3 }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: the changes of an earlier round must stay in the next round", () => {
  const { checks } = fakeChecks();
  const before = changedLines("## Changed decisions\nD1: a rule | was: x | why: y\nP1: weaker | was: nothing is lost | why: z");
  const kept = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nD1: a rule | was: x | why: y\nP1: weaker | was: nothing is lost | why: z";
  expect(outcomeOf(lawGen({ lawsMd: kept, round: 2, changedBefore: before }), checks)).toEqual({ kind: "Pass" });
  const dropped = LAWS_MD(["no-loss"]) + "\n## Changed decisions\nP1: weaker | was: nothing is lost | why: z";
  expect(outcomeOf(lawGen({ lawsMd: dropped, round: 2, changedBefore: before }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "## Changed decisions: the change of D1 from the earlier round is missing",
  });
});

test("law-generate: a line carried from round 1 is never judged by the limit; each new line of a later round is", () => {
  const { checks } = fakeChecks();
  const d5 = "D5: a new rule | new | why: a gap";
  const r1 = FIX_MD([d5], ["D5: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: r1, round: 1 }), checks)).toEqual({ kind: "Pass" });
  const d2 = "D2: keep the total | was: keep the total twice | why: a double refund";
  const r2 = FIX_MD([d5, d2], ["D5: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: r2, round: 2, changedBefore: changedLines(r1) }), checks)).toEqual({ kind: "Pass" });
  const r2New = FIX_MD([d5, d2, "D6: another rule | new | why: y"], ["D5: modelled", "D6: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: r2New, round: 2, changedBefore: changedLines(r1) }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "fix round 2 adds no new rule, but D6 is new",
  });
  const r3 = FIX_MD([d5, d2, "P1: weaker | was: nothing is lost | why: z"], ["D5: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: r3, round: 3, changedBefore: changedLines(r2) }), checks)).toEqual({ kind: "Pass" });
  const r3Rule = FIX_MD([d5, d2, "D2: keep the total once | was: keep the total | why: a double refund again"], ["D5: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: r3Rule, round: 3, changedBefore: changedLines(r2) }), checks)).toMatchObject({ kind: "Broken", sig: 3 });
});

test("law-generate: a new rule of a fix round needs a modelled line, and an id that the spec or an earlier round has is Broken 6", () => {
  const { checks } = fakeChecks();
  const noLine = FIX_MD(["D5: a new rule | new | why: a gap"]);
  expect(outcomeOf(lawGen({ lawsMd: noLine, round: 1 }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: '## Decisions: the new rule D5 needs a line "D5: modelled"',
  });
  const inSpec = FIX_MD(["D1: a new rule | new | why: a gap"], ["D1: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: inSpec, round: 1 }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "## Changed decisions: the new rule D1 is already a rule of the spec or of an earlier round",
  });
  const r1 = FIX_MD(["D5: a new rule | new | why: a gap"], ["D5: modelled"]);
  const again = FIX_MD(["D5: a new rule | new | why: a gap", "D5: the rule again | new | why: x"], ["D5: modelled"]);
  expect(outcomeOf(lawGen({ lawsMd: again, round: 1, changedBefore: changedLines(r1) }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "## Changed decisions: the new rule D5 is already a rule of the spec or of an earlier round",
  });
});

test("law-generate: a weakened law needs a P line of its promise, and a changed law with a counterexample needs a new D or P line", () => {
  const { checks } = fakeChecks();
  const weakened = done("## Invariants\n- no-loss: weakened: now allows a second refund\n## Fixes\n- none");
  expect(outcomeOf(lawGen({ output: weakened }), checks)).toEqual({
    kind: "Broken",
    sig: 6,
    detail: "no-loss is marked weakened, but no promise of it has a line in ## Changed decisions",
  });
  const withP = FIX_MD(["P1: weaker | was: nothing is lost | why: z"]);
  expect(outcomeOf(lawGen({ output: weakened, lawsMd: withP, round: 1 }), checks)).toEqual({ kind: "Pass" });

  const changed = done("## Invariants\n- no-loss: changed: stricter\n## Fixes\n- fix 1: x");
  const carriedLine = "D1: a rule | was: x | why: y";
  const lawsMd = FIX_MD([carriedLine]);
  expect(outcomeOf(lawGen({ output: changed, lawsMd, round: 1, changedBefore: changedLines(lawsMd), cexSlugs: ["no-loss"] }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "the fix round changed no rule and no promise",
  });
  expect(outcomeOf(lawGen({ output: changed, lawsMd, round: 1, cexSlugs: ["no-loss"] }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: a law-generate of the first round of a cycle may drop a slug of the copied laws; a fix round may not", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen({ slugsBefore: ["gone"], round: 0 }), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf(lawGen({ slugsBefore: ["gone"], round: 1, changedBefore: changedLines("## Changed decisions\nD1: a rule | was: x | why: y"), lawsMd: FIX_MD(["D1: a rule | was: x | why: y"]) }), checks)).toEqual({
    kind: "Broken",
    sig: 10,
    detail: "the law gone from before this round is missing from laws.md",
  });
});

test("tolerant reading: a promise, decision, or invariant line with marks, a capital Promise label, a note, or a trailing period", () => {
  const { checks } = fakeChecks();
  expect(promiseLines("## Promises\n**P1**: `no-loss`, **one-refund**.\n")).toEqual([{ id: "P1", slugs: ["no-loss", "one-refund"] }]);
  expect(decisionLines("## Decisions\nD3: modelled (a note)\nD4: Not modelled: a label.\nD5: **not modelled**: reason here\nD6: not-modelled: r6\n")).toEqual([
    { id: "D3", state: "modelled", reason: null },
    { id: "D4", state: "not-modelled", reason: "a label" },
    { id: "D5", state: "not-modelled", reason: "reason here" },
    { id: "D6", state: "not-modelled", reason: "r6" },
  ]);
  expect(specInvariants("## Invariants\n1. no-loss: a sentence\n   Promise: P1\n")).toEqual([{ slug: "no-loss", sentence: "a sentence", promise: "P1" }]);
  const spec = SPEC_OK.replace("P1: nothing is lost", "P1: nothing is lost\nP2: nothing is doubled");
  const both = [
    "## Invariants", "1. no-loss: a sentence", "   promise: **P1**, **P2**.", "## Promises", "P1: no-loss", "P2: no-loss", "## Decisions", "D1: modelled.",
  ].join("\n");
  expect(outcomeOf(lawGen({ lawsMd: both, specText: spec }), checks)).toEqual({ kind: "Pass" });
  const trailing = LAWS_MD(["no-loss"]).replace("P1: no-loss", "P1: no-loss.");
  expect(outcomeOf(lawGen({ lawsMd: trailing }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: a promise line whose sentence is on the next line gives Broken 6 with the id", () => {
  const { checks } = fakeChecks();
  const split = LAWS_MD(["no-loss"]).replace("P1: no-loss", "P1:\nno-loss");
  expect(outcomeOf(lawGen({ lawsMd: split }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "promise P1 has no law" });
});

test("changedLines and mergedChanges: two lines for one id give one change with the newest sentence, the first was, and both reasons", () => {
  const text = "## Changed decisions\nD2: first | was: old | why: r1\nD2: newest | was: first | why: r2\nP1: weaker | was: a | why: w\n";
  expect(mergedChanges(changedLines(text))).toEqual([
    { id: "D2", sentence: "newest", isNew: false, was: "old", whys: ["r1", "r2"] },
    { id: "P1", sentence: "weaker", isNew: false, was: "a", whys: ["w"] },
  ]);
});

test("decisionLines reads each D line: modelled, not modelled with its reason, or neither", () => {
  const text = "## Decisions\nD1: modelled\nD2: not modelled: a label\n- **D3**: not-modelled\nD4: maybe\n## Fixes\nD9: x\n";
  expect(decisionLines(text)).toEqual([
    { id: "D1", state: "modelled", reason: null },
    { id: "D2", state: "not-modelled", reason: "a label" },
    { id: "D3", state: "not-modelled", reason: "" },
    { id: "D4", state: null, reason: null },
  ]);
});

test("decisionLines accepts modelled in any case, and with bold marks", () => {
  const text = "## Decisions\nD4: Modelled\nD5: **modelled**\nD6: not MODELLED: r6\n";
  expect(decisionLines(text)).toEqual([
    { id: "D4", state: "modelled", reason: null },
    { id: "D5", state: "modelled", reason: null },
    { id: "D6", state: "not-modelled", reason: "r6" },
  ]);
});

test("promiseLines reads each P line with its slugs, and changedLines reads the parts of each change", () => {
  const text = "## Promises\nP1: no-loss, one-refund\n## Changed decisions\nD2: a rule | was: old | why: a counterexample\nP1: weaker | was: strong | why: a story\nD3: a new rule | new | why: a gap\n";
  expect(promiseLines(text)).toEqual([{ id: "P1", slugs: ["no-loss", "one-refund"] }]);
  expect(changedLines(text)).toEqual([
    { id: "D2", sentence: "a rule", isNew: false, was: "old", why: "a counterexample", text: "D2: a rule | was: old | why: a counterexample" },
    { id: "P1", sentence: "weaker", isNew: false, was: "strong", why: "a story", text: "P1: weaker | was: strong | why: a story" },
    { id: "D3", sentence: "a new rule", isNew: true, was: null, why: "a gap", text: "D3: a new rule | new | why: a gap" },
  ]);
});

test("specPromises reads the P lines under ## 3., with bold or code marks", () => {
  const spec = "## 2. Decisions\nD1: x\n## 3. Promises\nP1: nothing is lost\n**P2**: nothing is doubled\n- `P3`: nothing is late\n## 4. Out of scope\nP9: no\n";
  expect(specPromises(spec)).toEqual([
    { id: "P1", sentence: "nothing is lost" },
    { id: "P2", sentence: "nothing is doubled" },
    { id: "P3", sentence: "nothing is late" },
  ]);
});

test("law-generate: a slug of the laws before a fix round that is missing gives Broken 10", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen({ slugsBefore: ["gone"], round: 1 }), checks)).toMatchObject({ kind: "Broken", sig: 10 });
});

test("law-generate: a slug with no mark, a missing MODEL.bend, or a missing LAWS.bend gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawGen({ output: done("## Invariants\n## Fixes\n- x") }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
  expect(outcomeOf(lawGen({ modelExists: false }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
  expect(outcomeOf(lawGen({ lawFiles: [] }), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("law-generate: Bend rejects a LAWS.bend gives Broken 13, and lawCheck gets the slug folder", () => {
  const dirs: string[] = [];
  const { checks } = fakeChecks({ lawCheck: (d) => (dirs.push(d), { ok: false, out: "Error: syntax" }) });
  expect(outcomeOf(lawGen(), checks)).toMatchObject({ kind: "Broken", sig: 13 });
  expect(dirs).toEqual([join("/cycle/verify/laws", "no-loss")]);
});

// law-proof

test("law-proof: the hashes match and both checks pass gives Pass, and the checks get the folder and mutant", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: MUTANT_OK }), checks)).toEqual({ kind: "Pass" });
  expect(calls).toEqual([LAW_DIR, join(LAW_DIR, "mutant")]);
});

test("law-proof: MODEL.bend or LAWS.bend changed since the law-generate node gives Broken 11", () => {
  const { checks, calls } = fakeChecks({ sha: (p) => (p.endsWith("MODEL.bend") ? "other" : "h2") });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught")), checks)).toMatchObject({ kind: "Broken", sig: 11 });
  const laws = fakeChecks({ sha: (p) => (p.endsWith("MODEL.bend") ? "h1" : "other") });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught")), laws.checks)).toMatchObject({ kind: "Broken", sig: 11 });
  expect(calls).toEqual([]);
});

test("law-proof: PASS with MUTATION: not caught gives Broken 9, and no check runs", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "not caught")), checks)).toMatchObject({ kind: "Broken", sig: 9 });
  expect(calls).toEqual([]);
});

test("law-proof: PASS with MUTATION: n/a gives Broken 9, and no check runs", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "n/a")), checks)).toMatchObject({ kind: "Broken", sig: 9 });
  expect(calls).toEqual([]);
});

test("law-proof: a mutant model equal to the model gives Broken 9, and no check runs", () => {
  const { checks, calls } = fakeChecks({ sha: (p) => (p.endsWith("MODEL.bend") ? "h1" : "h2") });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught")), checks)).toEqual({ kind: "Broken", sig: 9, detail: "the mutant model equals the model" });
  expect(calls).toEqual([]);
});

test("law-proof: a PASS with no PROOF.bend in the law folder gives Broken 8 and never throws", () => {
  const { checks, calls } = fakeChecks({ sha: (p) => (p === join(LAW_DIR, "PROOF.bend") ? null : shaOf(p)) });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught")), checks)).toEqual({ kind: "Broken", sig: 8, detail: "PROOF.bend is missing" });
  expect(calls).toEqual([]);
});

test("law-proof: a PASS with no mutant/PROOF.bend gives Broken 9 and never throws", () => {
  const { checks, calls } = fakeChecks({ sha: (p) => (p === join(LAW_DIR, "mutant", "PROOF.bend") ? null : p.endsWith(join("mutant", "MODEL.bend")) ? "h3" : p.endsWith("MODEL.bend") ? "h1" : "h2") });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught")), checks)).toEqual({ kind: "Broken", sig: 9, detail: "mutant/ has no PROOF.bend" });
  expect(calls).toEqual([]);
});

test("law-proof: a COUNTEREXAMPLE with no cex/PROOF.bend gives Broken 8 and never throws", () => {
  const { checks, calls } = fakeChecks({ sha: (p) => (p === join(LAW_DIR, "cex", "PROOF.bend") ? null : p.endsWith("MODEL.bend") ? "h1" : "h2") });
  const result = proofResult("COUNTEREXAMPLE", "n/a", "## Use case\nA user loses an order.\n");
  expect(outcomeOf(lawProof(result), checks)).toEqual({ kind: "Broken", sig: 8, detail: "cex/ has no PROOF.bend" });
  expect(calls).toEqual([]);
});

test("law-proof: a failing folder check or mutant check gives Broken 8", () => {
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: MUTANT_OK }), fakeChecks({ check: () => "ERROR" }).checks)).toMatchObject({ kind: "Broken", sig: 8 });
  const mutantFail = fakeChecks({ check: (d) => (d.endsWith("mutant") ? "FAIL" : "PASS") });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: MUTANT_OK }), mutantFail.checks)).toMatchObject({ kind: "Broken", sig: 8 });
});

test("law-proof: COUNTEREXAMPLE with a Use case section and a passing cex check gives Cex", () => {
  const { checks, calls } = fakeChecks();
  const result = proofResult("COUNTEREXAMPLE", "n/a", "## Use case\nA user loses an order.\n");
  expect(outcomeOf(lawProof(result), checks)).toEqual({ kind: "Cex" });
  expect(calls).toEqual([join(LAW_DIR, "cex")]);
});

test("law-proof: COUNTEREXAMPLE with no Use case section gives Broken 6, and a failing cex check gives Broken 8", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("COUNTEREXAMPLE", "n/a")), checks)).toMatchObject({ kind: "Broken", sig: 6 });
  const bad = fakeChecks({ check: () => "FAIL" });
  const result = proofResult("COUNTEREXAMPLE", "n/a", "## Use case\nx\n");
  expect(outcomeOf(lawProof(result), bad.checks)).toMatchObject({ kind: "Broken", sig: 8 });
});

test("law-proof: UNVERIFIED gives Broken 7, no result file gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("UNVERIFIED", "n/a")), checks)).toMatchObject({ kind: "Broken", sig: 7 });
  expect(outcomeOf(lawProof(null), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("law-proof: a fresh result with a VERDICT, and an idle or gone agent, is judged with no output file", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { output: null, live: true, idle: true, texts: MUTANT_OK }), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { output: null, live: false, texts: MUTANT_OK }), checks)).toEqual({ kind: "Pass" });
  expect(calls).toEqual([LAW_DIR, join(LAW_DIR, "mutant"), LAW_DIR, join(LAW_DIR, "mutant")]);
});

test("law-proof: a working agent with a fresh result is Waiting, and a result with no VERDICT is no answer", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { output: null, live: true, idle: false }), checks)).toEqual({ kind: "Waiting" });
  expect(outcomeOf(lawProof("MUTATION: caught\n", { output: null, live: true, idle: true }), checks)).toEqual({ kind: "Waiting" });
  expect(outcomeOf(lawProof("MUTATION: caught\n", { output: null, live: false }), checks)).toMatchObject({ kind: "Broken", sig: 5 });
  expect(calls).toEqual([]);
});

test("law-proof: a failed STATUS in the output file still fails the node, with a fresh PASS result", () => {
  const { checks } = fakeChecks();
  const input = lawProof(proofResult("PASS", "caught"), { output: "STATUS: failed: the tool broke\n", live: false, idle: true });
  expect(outcomeOf(input, checks)).toMatchObject({ kind: "Broken", sig: 4 });
});

test("law-proof: the summary is the SUMMARY line of the result, else one built from the slug, the verdict, and the mutant", () => {
  expect(proofSummary(proofResult("PASS", "caught", "SUMMARY: all good\n"), "no-loss")).toBe("all good");
  expect(proofSummary(proofResult("PASS", "caught"), "no-lost-ref")).toBe("no-lost-ref: PASS, mutant caught");
  expect(proofSummary(proofResult("COUNTEREXAMPLE", "n/a"), "no-loss")).toBe("no-loss: COUNTEREXAMPLE");
});

test("stepsOf: a SUMMARY or STATUS line is dropped, and the step lines around it are kept up to the next heading", () => {
  expect(stepsOf("## Steps for you\n- Run the app and check: a `data/` image draws.\n\nSUMMARY: Laws hold.\nSTATUS: done\n"))
    .toEqual(["Run the app and check: a `data/` image draws."]);
  expect(stepsOf("## Steps for you\n- one\n- **STATUS:** done\n- two\n")).toEqual(["one", "two"]);
  expect(stepsOf("## Steps for you\n- one\nSUMMARY: x\n- two\n## Next\n- three\n")).toEqual(["one", "two"]);
});

// brief

const brief = (planText: string | null, briefIds: string[] = ["01-a", "02-b"]): NodeInput => ({
  role: "brief",
  output: done("planned"),
  live: false,
  planText,
  briefIds,
});

test("brief: a plan with 2 briefs that share no file in one wave gives Pass", () => {
  const { checks } = fakeChecks();
  const plan = "- 01-a | wave 1 | files: x.ts, y.ts | laws: no-loss\n- 02-b | wave 1 | files: z.ts | laws: \n";
  expect(outcomeOf(brief(plan), checks)).toEqual({ kind: "Pass" });
});

test("brief: a shared file in one wave gives Broken 15, in two waves is fine", () => {
  const { checks } = fakeChecks();
  const same = "- 01-a | wave 1 | files: x.ts | laws: \n- 02-b | wave 1 | files: x.ts | laws: \n";
  expect(outcomeOf(brief(same), checks)).toMatchObject({ kind: "Broken", sig: 15 });
  const two = "- 01-a | wave 1 | files: x.ts | laws: \n- 02-b | wave 2 | files: x.ts | laws: \n";
  expect(outcomeOf(brief(two), checks)).toEqual({ kind: "Pass" });
});

test("brief: 3 files in one brief, a missing brief file, an empty plan, or a bad line gives Broken 15", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(brief("- 01-a | wave 1 | files: a, b, c | laws: \n"), checks)).toMatchObject({ kind: "Broken", sig: 15 });
  expect(outcomeOf(brief("- 01-a | wave 1 | files: a | laws: \n", ["02-b"]), checks)).toMatchObject({ kind: "Broken", sig: 15 });
  expect(outcomeOf(brief(""), checks)).toMatchObject({ kind: "Broken", sig: 15 });
  expect(outcomeOf(brief("- nope\n"), checks)).toMatchObject({ kind: "Broken", sig: 15 });
});

// implement and check

test("implement: STATUS: done gives Pass", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "implement", output: done("wrote it"), live: false }, checks)).toEqual({ kind: "Pass" });
});

test("check: VERDICT: PASS with the 3 sections and each law line gives Pass", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(check(CHECK_OK), checks)).toEqual({ kind: "Pass" });
});

test("check: a missing section gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(check(CHECK_OK.replace("## Tests\nok", "")), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("check: a law slug with no line in ## Laws gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(check(CHECK_OK, ["no-loss", "other"]), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("check: a law line whose path:line is past the end of the file gives Broken 6", () => {
  const { checks } = fakeChecks({ fileLines: () => 2 });
  expect(outcomeOf(check(CHECK_OK), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("check: VERDICT: FAULT with ## Faults gives Fault, without it gives Broken 6", () => {
  const { checks } = fakeChecks();
  const fault = CHECK_OK.replace("VERDICT: PASS", "VERDICT: FAULT") + "\n## Faults\nfix x\n";
  expect(outcomeOf(check(fault), checks)).toEqual({ kind: "Fault" });
  expect(outcomeOf(check(CHECK_OK.replace("VERDICT: PASS", "VERDICT: FAULT")), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

test("check: a first line that is no verdict gives Broken 6", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(check("looks fine\n" + CHECK_OK.split("\n").slice(1).join("\n")), checks)).toMatchObject({ kind: "Broken", sig: 6 });
});

// commit

test("commit: a hash that is a commit of a worktree gives Pass, nothing to commit gives Pass", () => {
  const { checks } = fakeChecks();
  const ok: NodeInput = { role: "commit", output: done("## Commit\nabc1234 done\n## Files\n- a.ts"), live: false };
  expect(outcomeOf(ok, checks)).toEqual({ kind: "Pass" });
  const none: NodeInput = { role: "commit", output: done("nothing to commit"), live: false };
  expect(outcomeOf(none, checks)).toEqual({ kind: "Pass" });
});

test("commit: a hash that is not a commit gives Broken 16", () => {
  const { checks } = fakeChecks({ isCommit: () => false });
  const bad: NodeInput = { role: "commit", output: done("## Commit\nabc1234\n"), live: false };
  expect(outcomeOf(bad, checks)).toMatchObject({ kind: "Broken", sig: 16 });
});

// triage

test("triage: RETRY with a ## Task section gives Retry, BLOCK gives GiveUp", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(triage("RETRY: run again\n## Task\nfix it"), checks)).toEqual({ kind: "Retry" });
  expect(outcomeOf(triage("BLOCK: the repo has no test command"), checks)).toEqual({ kind: "GiveUp" });
});

test("triage: RETRY with no ## Task gives Broken 3, and a RETRY with ## Task is a retry", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(triage("RETRY: run again"), checks)).toMatchObject({ kind: "Broken", sig: 3 });
  expect(outcomeOf(triage("RETRY: run again\n## Task\nx"), checks)).toEqual({ kind: "Retry" });
});

test("specConflicts: a CONFLICT line under a decision is listed with that decision id", () => {
  const spec = [
    "# Spec", "", "## 1. Goal", "x", "", "## 2. Decisions", "",
    "D1: The list is sorted.", "REF: src/list.ts:4", "CONFLICT: src/list.ts:9 sorts by id, not by name.", "",
    "D2: The list is paged.", "AGENT-DECISION: the page size is a guess.", "",
    "## 3. Promises", "P1: x",
  ].join("\n");
  expect(specConflicts(spec)).toEqual([{ id: "D1", text: "src/list.ts:9 sorts by id, not by name" }]);
  expect(specConflicts("## 2. Decisions\n\nD1: a.\nREF: a.ts:1\n")).toEqual([]);
});

test("triage: neither RETRY nor BLOCK gives Broken 3", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(triage("I looked at it"), checks)).toMatchObject({ kind: "Broken", sig: 3 });
});

// sigText, statusOf, summaryOf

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
  expect(sigText(11)).toBe("law changed");
  expect(sigText(12)).toBe("missing reference");
  expect(sigText(13)).toBe("bend rejects laws");
  expect(sigText(14)).toBe("no law");
  expect(sigText(15)).toBe("bad plan");
  expect(sigText(16)).toBe("commit not found");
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

// parsers, with tolerant cases

test("specInvariants reads the numbered lines under ## Invariants with their promise line, and stops at the next heading", () => {
  const laws = [
    "# Laws",
    "## Promises",
    "1. nope: not this one",
    "## Invariants",
    "1. no-loss: no order is lost",
    "   promise: P1",
    "2. one-cap: the cap holds",
    "## Fixes",
    "3. after: ignored",
    "",
  ].join("\n");
  expect(specInvariants(laws)).toEqual([
    { slug: "no-loss", sentence: "no order is lost", promise: "P1" },
    { slug: "one-cap", sentence: "the cap holds", promise: null },
  ]);
});

test("specInvariants reads a slug with a note or bold marks, and a promise line that is bold", () => {
  const laws = [
    "## Invariants",
    "1. one-btop (weakened): at most one terminal.",
    "   **promise:** P4",
    "2. fresh-survives: a cleanup never kills a new terminal.",
    "3. **paid-once** [changed in round 2]: an order is paid at most once.",
    "   promise: P7",
    "",
  ].join("\n");
  expect(specInvariants(laws)).toEqual([
    { slug: "one-btop", sentence: "at most one terminal.", promise: "P4" },
    { slug: "fresh-survives", sentence: "a cleanup never kills a new terminal.", promise: null },
    { slug: "paid-once", sentence: "an order is paid at most once.", promise: "P7" },
  ]);
});

test("roundQuestions reads fact and choice lines with bold marks, and DECISION and REASON under a question", () => {
  const text = "**Q1 [fact]**: what is X?\n  Q2  [choice]:  which?\nDECISION: a\nREASON: b\n";
  expect(roundQuestions(text)).toEqual([
    { n: 1, kind: "fact", text: "what is X?", decision: null, reason: null },
    { n: 2, kind: "choice", text: "which?", decision: "a", reason: "b" },
  ]);
});

test("findAnswers reads each ## Q section with bold labels, and its REF lines", () => {
  const text = "## Q1\n**ANSWER:** yes\nREF: src/a.ts:4\nREF: none: searched\n## Q2\nANSWER: no\n";
  expect(findAnswers(text)).toEqual([
    { n: 1, answer: "yes", refs: ["src/a.ts:4", "none: searched"] },
    { n: 2, answer: "no", refs: [] },
  ]);
});

test("specDecisions reads D lines under ## 2. with REF or AGENT-DECISION, bold ids allowed", () => {
  const text = "## 2. Decisions\n**D1**: first\nREF: src/a.ts:1\nD2: second\nAGENT-DECISION: plain choice\n## 3. Out of scope\nD9: no\nREF: x\n";
  expect(specDecisions(text)).toEqual([
    { id: "D1", sentence: "first", ref: "src/a.ts:1", agentReason: null },
    { id: "D2", sentence: "second", ref: null, agentReason: "plain choice" },
  ]);
});

test("specDecisions accepts D<n> with a colon, bold or code marks, a list dash, a dash, or a period", () => {
  const text = [
    "## 2. Decisions",
    "D1: colon form",
    "**D2**: bold form",
    "- D3: list form",
    "D4 - dash form",
    "D5 — em dash form",
    "D6. period form",
    "## 3. Out of scope",
    "",
  ].join("\n");
  expect(specDecisions(text).map((d) => [d.id, d.sentence])).toEqual([
    ["D1", "colon form"],
    ["D2", "bold form"],
    ["D3", "list form"],
    ["D4", "dash form"],
    ["D5", "em dash form"],
    ["D6", "period form"],
  ]);
});

test("recapProblem: a spec with no decision line of the form D<n>: <sentence> is a problem", () => {
  const spec = "## 1. Goal\nBuild it.\n## 2. Decisions\nNothing is decided yet.\n## 3. Promises\nP1: nothing is lost\n## 4. Out of scope\nNone\n";
  expect(recapProblem(spec)).toBe("the spec has no decision line of the form D<n>: <sentence>");
  expect(recapProblem("## 1. Goal\nBuild it.\n## 2. Decisions\nD1: use the file\nREF: src/a.ts:1\n## 3. Promises\nP1: nothing is lost\n## 4. Out of scope\nNone\n")).toBeNull();
});

test("lawMarks reads new, same, changed and weakened, with bold slugs and an optional reason", () => {
  const text = "## Invariants\n- **a**: new: first time\n- b: changed: D3 changed\n- c: same\n";
  expect(lawMarks(text)).toEqual(
    new Map([
      ["a", { mark: "new", reason: "first time" }],
      ["b", { mark: "changed", reason: "D3 changed" }],
      ["c", { mark: "same", reason: "" }],
    ]),
  );
});

test("invariantSlugs reads the numbered slugs under ## Invariants, with a note after the slug", () => {
  const text = "## Invariants\n1. no-loss (weakened): no order is lost\n   promise: P1\n2. **one-cap**: the cap holds\n## Promises\n3. no: no\n";
  expect(invariantSlugs(text)).toEqual(["no-loss", "one-cap"]);
});

test("planLines reads each plan line with extra spaces, bold marks, and a note after a slug", () => {
  const text = "- **01-a** | wave 1 | files:  x.ts ,y.ts | laws: no-loss (weakened), one-cap\n";
  expect(planLines(text)).toEqual([{ id: "01-a", wave: 1, files: ["x.ts", "y.ts"], laws: ["no-loss", "one-cap"] }]);
});

test("planLines returns null when a - line does not parse", () => {
  expect(planLines("- 01-a | wave x\n")).toBeNull();
});

test("checkLaws reads the law lines under ## Laws, with bold slugs", () => {
  const text = "## Laws\n- **a** | src/x.ts:12 | holds\n- b | a/b.ts:3 | broken\n";
  expect(checkLaws(text)).toEqual([
    { slug: "a", path: "src/x.ts", line: 12, holds: true },
    { slug: "b", path: "a/b.ts", line: 3, holds: false },
  ]);
});

test("checkLaws: words after holds or broken are allowed, and the result is the first word", () => {
  const text = "## Laws\n- paid-once | src/x.ts:12 | holds (checked by hand: no proof)\n- b | a/b.ts:3 | broken (see the notes)\n";
  expect(checkLaws(text)).toEqual([
    { slug: "paid-once", path: "src/x.ts", line: 12, holds: true },
    { slug: "b", path: "a/b.ts", line: 3, holds: false },
  ]);
});

test("refKind gives the form of each reference", () => {
  expect(refKind("src/a.ts:4")).toEqual({ kind: "file", path: "src/a.ts", line: 4 });
  expect(refKind("commit abc1234")).toEqual({ kind: "commit", hash: "abc1234" });
  expect(refKind("https://example.com/x")).toEqual({ kind: "url" });
  expect(refKind("none: grep")).toEqual({ kind: "none" });
  expect(refKind("refs/notes.md")).toEqual({ kind: "refs" });
  expect(refKind("plain words")).toEqual({ kind: "other" });
});

// ---- the steps for the user ----

test("the judge accepts an output with and without a Steps for you section", () => {
  const { checks } = fakeChecks();
  const steps = "\n## Steps for you\n- run `herdr worktree create` for the mod\n";
  expect(outcomeOf(check(CHECK_OK + steps), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf(check(CHECK_OK), checks)).toEqual({ kind: "Pass" });
  const plan = "- 01-a | wave 1 | files: x.ts | laws: \n";
  expect(outcomeOf(brief(plan), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf({ ...brief(plan), output: done("planned\n## Steps for you\n- link the mod\n") }, checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf({ role: "implement", output: done("## Steps for you\nnone\n"), live: false }, checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf({ role: "implement", output: done("wrote it"), live: false }, checks)).toEqual({ kind: "Pass" });
});

test("stepsOf reads the lines under Steps for you, without list dashes, and skips none", () => {
  expect(stepsOf("## Changes\nx\n## Steps for you\n- step one\n- `cmd two`\n\n## Result\nno\n")).toEqual(["step one", "`cmd two`"]);
  expect(stepsOf("## Steps for you\nnone\n")).toEqual([]);
  expect(stepsOf("## Changes\nx\n")).toEqual([]);
});

test("stepsOf matches the heading by its words, with a trailing colon or a bracket note", () => {
  expect(stepsOf("## Steps for you:\n- a\n")).toEqual(["a"]);
  expect(stepsOf("## Steps for you [after the run]\n- b\n")).toEqual(["b"]);
});

test("stepsOf: None., n/a, and none followed by a note are no step", () => {
  expect(stepsOf("## Steps for you\nNone.\n")).toEqual([]);
  expect(stepsOf("## Steps for you\nn/a\n")).toEqual([]);
  expect(stepsOf("## Steps for you\nnone - nothing to run\n")).toEqual([]);
  expect(stepsOf("## Steps for you\nnonetheless run the migration\n")).toEqual(["nonetheless run the migration"]);
});

test("stepsOf: steps that differ only in case, spacing, a trailing period, or marks are one step", () => {
  expect(stepsOf("## Steps for you\n- Log in.\n- **log in**\n- `Log  in`\n- deploy\n")).toEqual(["Log in.", "deploy"]);
});

test("unreadableStepsOf: a section with text that no step can be read from is shown as it is", () => {
  expect(unreadableStepsOf("## Steps for you\n-\n")).toBe("-");
  expect(unreadableStepsOf("## Steps for you\nnone\n")).toBeNull();
  expect(unreadableStepsOf("## Steps for you\n- run it\n-\n")).toBeNull();
});

test("collectSteps joins the steps of several outputs in order and keeps each line once", () => {
  const a = "## Steps for you\n- link the mod\n- log in\n";
  const b = "## Steps for you\n- log in\n- deploy\n";
  expect(collectSteps([a, "", b, "## Steps for you\nnone\n"])).toEqual(["link the mod", "log in", "deploy"]);
});

// ---- the last grill round, the details, tolerant reading, and the no-law check ----

test("grill: the last round must write the recap; a question round there is Broken 6 with its detail", () => {
  const { checks } = fakeChecks();
  const r = outcomeOf(grill({ last: true, output: done("NEXT: questions"), roundText: "Q1 [fact]: is it?" }), checks);
  expect(r).toEqual({ kind: "Broken", sig: 6, detail: "the last round must write the recap" });
  expect(outcomeOf(grill({ last: false, output: done("NEXT: questions"), roundText: "Q1 [fact]: is it?" }), checks)).toEqual({ kind: "More" });
});

test("grill: a decision with no REF names the decision in the detail", () => {
  const { checks } = fakeChecks();
  const spec = SPEC_OK.replace("REF: src/a.ts:1", "");
  expect(outcomeOf(grill({ specText: spec }), checks)).toEqual({ kind: "Broken", sig: 6, detail: "decision D1 has no REF or AGENT-DECISION line" });
});

test("a failed STATUS gives the agent's reason as the detail", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "implement", output: "STATUS: failed: needs node\n", live: false }, checks)).toEqual({ kind: "Broken", sig: 2, detail: "needs node" });
});

test("find-proof: a reference past the end gives the line count in the detail", () => {
  const { checks } = fakeChecks({ fileLines: () => 30 });
  const out = done("## Q1\nANSWER: yes\nREF: src/a.ts:42\n");
  expect(outcomeOf(findProof("Q1 [fact]: is it?", out), checks)).toEqual({ kind: "Broken", sig: 12, detail: "REF src/a.ts:42: the file has 30 lines" });
});

test("find-proof: a reference with a range or a note is checked at its first line", () => {
  const seen: string[] = [];
  const { checks } = fakeChecks({ fileLines: (p) => (seen.push(p), 50) });
  const out = done("## Q1\nANSWER: yes\nREF: src/a.ts:10-20\nREF: src/b.ts:42 (note)\n");
  expect(outcomeOf(findProof("Q1 [fact]: is it?", out), checks)).toEqual({ kind: "Pass" });
  expect(seen).toEqual(["src/a.ts", "src/b.ts"]);
});

test("tolerant reading: bold marks, a list dash, a final period, and a heading note are accepted", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf({ role: "implement", output: "- **STATUS:** done.\n", live: false }, checks)).toEqual({ kind: "Pass" });
  const spec = "### **1. Goal** — the aim\nBuild it.\n## 2. Decisions\n- **D1:** use the file\n  - REF: src/a.ts:1\n## 3. Promises\n- **P1:** nothing is lost\n## 4. Out of scope\nnone\n";
  expect(outcomeOf(grill({ output: done("NEXT: recap"), specText: spec }), checks)).toEqual({ kind: "Pass" });
});

test("commit: the judge tries each hash until one is a commit of a worktree", () => {
  const { checks } = fakeChecks({ isCommit: (h) => h === "bbbbbbb" });
  expect(outcomeOf({ role: "commit", output: done("## Commit\naaaaaaa and bbbbbbb\n## Files\n- x"), live: false }, checks)).toEqual({ kind: "Pass" });
});

test("check: a cycle with no law is Broken 6 with its detail", () => {
  const { checks } = fakeChecks();
  const out = done("VERDICT: PASS\n## Laws\n## Review\n## Tests\n");
  expect(outcomeOf({ role: "check", lawSlugs: [], output: out, live: false }, checks)).toEqual({ kind: "Broken", sig: 6, detail: "the cycle has no law" });
});

test("law-generate: a rejected LAWS.bend gives the last lines of Bend's output in the detail", () => {
  const { checks } = fakeChecks({ lawCheck: () => ({ ok: false, out: "a\nError: bad\n" }) });
  expect(outcomeOf(lawGen(), checks)).toEqual({ kind: "Broken", sig: 13, detail: "Bend rejects laws/no-loss/LAWS.bend: a | Error: bad" });
});

// A law that reads the state, its shared model, and a mutant whose step changed but whose invariant did not.
const LAW_NO_LOSS = "import Base\nimport ../../model/MODEL.bend as M\n\nlaw no_loss:\n  for es: List<M.Ev>\n  {M.inv_no_loss(M.run(es, M.init())) == True{} : Bool}\n";
const MODEL_NO_LOSS = "import Base\n\ndef inv_no_loss(s: State) -> Bool:\n  match s:\n    case S{n}:\n      False{}\n\ndef step(s: State, e: Ev) -> State:\n  s\n";
const MUTANT_OK = { law: LAW_NO_LOSS, model: MODEL_NO_LOSS, mutantLaw: LAW_NO_LOSS, mutantModel: MODEL_NO_LOSS.replace("  s\n", "  S{0n}\n") };

test("law-proof: a mutant that changes only step, and keeps the invariant, gives Pass", () => {
  const { checks, calls } = fakeChecks();
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: MUTANT_OK }), checks)).toEqual({ kind: "Pass" });
  expect(calls).toEqual([LAW_DIR, join(LAW_DIR, "mutant")]);
});

test("law-proof: PASS with a mutant law that uses another invariant gives Broken 9, and no check runs", () => {
  const { checks, calls } = fakeChecks();
  const texts = { ...MUTANT_OK, mutantLaw: LAW_NO_LOSS.replace("inv_no_loss", "inv_other") };
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts }), checks)).toEqual({
    kind: "Broken",
    sig: 9,
    detail: "the mutant does not break this law: mutant/LAWS.bend does not use inv_no_loss",
  });
  expect(calls).toEqual([]);
});

test("law-proof: PASS with a mutant that changed the def of the invariant gives Broken 9, and no check runs", () => {
  const { checks, calls } = fakeChecks();
  const texts = { ...MUTANT_OK, mutantModel: MODEL_NO_LOSS.replace("      False{}", "      True{}") };
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts }), checks)).toEqual({
    kind: "Broken",
    sig: 9,
    detail: "the mutant changed the invariant inv_no_loss: remove a rule from step, do not change the invariant",
  });
  expect(calls).toEqual([]);
});

/** Checks where cex/PROOF.bend is missing, so the law has no real counterexample. */
const NO_CEX = { sha: (p: string) => (p.includes("/cex/") ? null : shaOf(p)) };

test("law-proof: UNTESTABLE with MUTATION: not caught and a confirmed proof gives Cex with the untestable flag, and no mutant check runs", () => {
  const { checks, calls } = fakeChecks(NO_CEX);
  const result = proofResult("UNTESTABLE", "not caught", "## Blocked\nNo mutant breaks the law.\n");
  expect(outcomeOf(lawProof(result), checks)).toEqual({ kind: "Cex", untestable: true });
  expect(calls).toEqual([LAW_DIR]);
});

test("law-proof: UNTESTABLE with an unconfirmed proof gives Broken 8, and UNTESTABLE with MUTATION: caught gives Broken 9", () => {
  const bad = fakeChecks({ ...NO_CEX, check: () => "FAIL" });
  expect(outcomeOf(lawProof(proofResult("UNTESTABLE", "not caught", "## Blocked\nx\n")), bad.checks)).toMatchObject({ kind: "Broken", sig: 8 });
  const caught = fakeChecks(NO_CEX);
  expect(outcomeOf(lawProof(proofResult("UNTESTABLE", "caught")), caught.checks)).toMatchObject({ kind: "Broken", sig: 9 });
});

test("law-proof: UNTESTABLE with a real counterexample in cex/ gives a plain Cex, with no untestable flag, and never hides it", () => {
  const { checks, calls } = fakeChecks();
  const result = proofResult("UNTESTABLE", "not caught", "## Blocked\nNo mutant breaks the law.\n");
  expect(outcomeOf(lawProof(result), checks)).toEqual({ kind: "Cex" });
  expect(calls).toEqual([join(LAW_DIR, "cex")]);
});

test("law-proof: a law that uses no invariant of the model gives Broken 9 on PASS, and the law-generate judge refuses it with Broken 3", () => {
  const { checks, calls } = fakeChecks();
  const comment = "import Base\nimport ../../model/MODEL.bend as M\n\nlaw no_loss:\n  for es: List<M.Ev>\n  # M.inv_no_loss is not used here\n  {True{} == True{} : Bool}\n";
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: { ...MUTANT_OK, law: comment } }), checks)).toEqual({
    kind: "Broken",
    sig: 9,
    detail: "the law uses no invariant of the model",
  });
  expect(calls).toEqual([]);
  expect(outcomeOf(lawGen({ modelText: MODEL_NO_LOSS, lawTexts: [{ slug: "no-loss", text: comment }] }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "law no-loss uses no invariant of the model: put the invariant in MODEL.bend and use it as M.<name>",
  });
});

test("law-proof: a mutant law that names the invariant only in a comment does not break the law, so PASS gives Broken 9", () => {
  const { checks, calls } = fakeChecks();
  const commentOnly = "import Base\nimport ../../model/MODEL.bend as M\n\nlaw no_loss:\n  for es: List<M.Ev>\n  # M.inv_no_loss is named only here\n  {True{} == True{} : Bool}\n";
  const texts = { ...MUTANT_OK, mutantLaw: commentOnly };
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts }), checks)).toEqual({
    kind: "Broken",
    sig: 9,
    detail: "the mutant does not break this law: mutant/LAWS.bend does not use inv_no_loss",
  });
  expect(calls).toEqual([]);
});

/** A model whose invariant has a column-0 comment in the middle of its def: the body after the comment still belongs to the def. */
const MODEL_COL0 = "import Base\n\ndef inv_no_loss(s: State) -> Bool:\n  match s:\n    case S{n}:\n# note\n      False{}\n\ndef step(s: State, e: Ev) -> State:\n  s\n";

test("law-proof: a column-0 comment inside a def does not end it, so a changed body after it is Broken 9, and a changed comment alone is not", () => {
  const { checks } = fakeChecks();
  const changedBody = { ...MUTANT_OK, model: MODEL_COL0, mutantModel: MODEL_COL0.replace("      False{}", "      True{}") };
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: changedBody }), checks)).toEqual({
    kind: "Broken",
    sig: 9,
    detail: "the mutant changed the invariant inv_no_loss: remove a rule from step, do not change the invariant",
  });
  const changedComment = { ...MUTANT_OK, model: MODEL_COL0, mutantModel: MODEL_COL0.replace("# note", "# another note") };
  expect(outcomeOf(lawProof(proofResult("PASS", "caught"), { texts: changedComment }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: a column-0 comment inside a def does not hide an always-true body after it: Broken 3", () => {
  const { checks } = fakeChecks();
  const modelText = "import Base\n\ndef inv_no_loss(s: State) -> Bool:\n# note\n  True{}\n\ndef step(s: State, e: Ev) -> State:\n  s\n";
  expect(outcomeOf(lawGen({ modelText, lawTexts: [{ slug: "no-loss", text: LAW_NO_LOSS }] }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "the invariant inv_no_loss is always true, so law no-loss tests nothing: make it read the state",
  });
});

test("usedInvariantNames: lower-case names used as M.<name>, without run, init, step, or a comment", () => {
  expect(usedInvariantNames("for es: List<M.Ev>\n  {M.inv_a(M.run(es, M.init())) == True{} : Bool}")).toEqual(["inv_a"]);
  expect(usedInvariantNames("# M.inv_a is not used\n  {M.inv_b(M.step(s, e)) : Bool} # M.inv_c")).toEqual(["inv_b"]);
  expect(usedInvariantNames("  {M.inv_a(s) == True{} : Bool}\n  {M.inv_a(s) == True{} : Bool}")).toEqual(["inv_a"]);
});

test("defLines: the def line and its body, with each comment removed; a column-0 comment is not a line and does not end the def", () => {
  const text = "def inv_a(s: State) -> Bool: # the invariant\n  match s:\n# note\n    case S{n}:\n      False{} # no\n\ndef step(s: State, e: Ev) -> State:\n  s\n";
  expect(defLines(text, "inv_a")).toEqual(["def inv_a(s: State) -> Bool: ", "  match s:", "    case S{n}:", "      False{} ", ""]);
  expect(defLines(text, "missing")).toBeNull();
});

test("constantInvariants: a name used by two laws is reported once, with the slug of the first law", () => {
  const laws = [
    { slug: "one", text: LAW_NO_LOSS },
    { slug: "two", text: LAW_NO_LOSS },
  ];
  const modelText = MODEL_CONST;
  expect(constantInvariants(modelText, laws)).toEqual([{ name: "inv_no_loss", slug: "one" }]);
});

// law-generate: a constant invariant, and the remodelled mark

const MODEL_CONST = "import Base\n\ndef inv_no_loss(s: State) -> Bool:\n  # always true\n\n  True{}\n\ndef step(s: State, e: Ev) -> State:\n  s\n";

test("law-generate: an invariant that is always True{} gives Broken 3 with the detail, and one that reads the state passes", () => {
  const { checks } = fakeChecks();
  const lawTexts = [{ slug: "no-loss", text: LAW_NO_LOSS }];
  expect(outcomeOf(lawGen({ modelText: MODEL_CONST, lawTexts }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "the invariant inv_no_loss is always true, so law no-loss tests nothing: make it read the state",
  });
  expect(outcomeOf(lawGen({ modelText: MODEL_NO_LOSS, lawTexts }), checks)).toEqual({ kind: "Pass" });
});

const REMODEL_OUT = done("## Invariants\n- no-loss: remodelled: the model cannot test it\n## Fixes\n- fix 2: the state counts the windows");

/** A fix round where no-loss is untestable and remodelled, with no line under ## Changed decisions. */
const remodelRound = (over: Partial<Extract<NodeInput, { role: "law-generate" }>> = {}): NodeInput =>
  lawGen({ output: REMODEL_OUT, round: 2, lawsMd: FIX_MD([]), cexSlugs: ["no-loss"], untestableSlugs: ["no-loss"], modelSha: "new", prevModelSha: "old", ...over });

test("law-generate: a remodelled untestable law with a changed model passes in fix rounds 2 and 3, with no Changed decisions line", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(remodelRound(), checks)).toEqual({ kind: "Pass" });
  expect(outcomeOf(remodelRound({ round: 3 }), checks)).toEqual({ kind: "Pass" });
});

test("law-generate: remodelled with an unchanged model gives Broken 3, and remodelled on a real counterexample law gives Broken 3", () => {
  const { checks } = fakeChecks();
  expect(outcomeOf(remodelRound({ prevModelSha: "new" }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "no-loss is marked remodelled, but MODEL.bend has no changed hash in this round",
  });
  expect(outcomeOf(remodelRound({ untestableSlugs: [] }), checks)).toEqual({
    kind: "Broken",
    sig: 3,
    detail: "no-loss is marked remodelled, but its last proof is not untestable",
  });
});

test("lawMarks reads the remodelled mark", () => {
  expect(lawMarks("## Invariants\n- no-loss: remodelled: the model cannot test it\n")).toEqual(
    new Map([["no-loss", { mark: "remodelled", reason: "the model cannot test it" }]]),
  );
});
