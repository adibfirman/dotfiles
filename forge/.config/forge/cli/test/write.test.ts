import { describe, expect, test } from "bun:test";
import { agentDecisions, approveTask, fixTask, gateBlock, gateSpecMd, proveTask, summaryMd, triageTask, type FixStory, type InvRow } from "../src/write";

const rows: InvRow[] = [
  { index: 0, slug: "one-btop", sentence: "at most one", verdict: "PASS", mutation: "caught", resultPath: "/run/verify/models/one-btop/result.md", fixRounds: 2, summary: "Holds after the sweep" },
  { index: 1, slug: "no-orphan", sentence: "no orphan after close", verdict: "NOT VERIFIED", mutation: "not caught: none", resultPath: "/run/verify/models/no-orphan/result.md", fixRounds: 0, summary: "Skipped by the user" },
];

const stories: FixStory[] = [
  { slug: "one-btop", round: "r1", story: "the sweep read an empty list", fix: "D22 reads the core list", mark: "same" },
  { slug: "start-token", round: "r2", story: "a stale btop stayed live", fix: "D25 names one exception", mark: "weakened" },
  { slug: "own-kill", round: "r1", story: "a kill hit another terminal", fix: "D26 adds a label guard", mark: "changed" },
];

const spec = [
  "# Spec",
  "",
  "## 1. Goal",
  "Show the processes.",
  "",
  "## 3. Decisions",
  "",
  "- G1. Show the processes. `given` (`context.md`)",
  "- F1. The bar samples this computer. `fact` (`mods/system-monitor/main.js:9`)",
  "- D1. btop opens in a window. `agent-decision` (r1-q1). Reason: a window keeps tabs unchanged.",
  "- D2. The whole block is one target. `agent-decision` (r1-q2). Reason: the block is small.",
  "",
  "## 5. Invariants",
  "",
  "1. one-btop: at most one btop is shown. Verdict: PASS.",
  "2. no-orphan: no btop stays after a close. Verdict: PASS.",
  "",
  "## 7. Plan",
  "Change the bar.",
].join("\n");

describe("proveTask", () => {
  test("has the invariant line, the spec path, and the model folder", () => {
    const t = proveTask({ slug: "one-btop", line: "1. one-btop: at most one btop", specPath: "/run/verify/SPEC.draft.md", modelDir: "/run/verify/models/one-btop" });
    expect(t).toContain("Invariant: 1. one-btop: at most one btop");
    expect(t).toContain("Spec: /run/verify/SPEC.draft.md");
    expect(t).toContain("Model folder: /run/verify/models/one-btop");
    expect(t).not.toContain("Note:");
  });

  test("adds the note as one more line when given", () => {
    const t = proveTask({ slug: "one-btop", line: "1. one-btop: x", specPath: "/s.md", modelDir: "/m", note: "The spec changed: D25 added" });
    expect(t).toContain("Note: The spec changed: D25 added");
  });
});

describe("fixTask", () => {
  const base = { specPath: "/run/verify/SPEC.draft.md", failed: [{ slug: "one-btop", storyPath: "/run/verify/fixes/one-btop-r1.md" }], resultPaths: [{ slug: "one-btop", path: "/run/verify/models/one-btop/result.md" }] };

  test("round 1 with kind Free has no Fix round line", () => {
    const t = fixTask({ ...base, round: 1, kind: "Free" });
    expect(t).not.toContain("Fix round");
  });

  test("kind NoNewRule has the exact round 2 line", () => {
    const t = fixTask({ ...base, round: 2, kind: "NoNewRule" });
    expect(t).toContain("Fix round 2: remove the cause with no new rule, or weaken.");
  });

  test("kind WeakenOnly at round 3 has the exact line", () => {
    const t = fixTask({ ...base, round: 3, kind: "WeakenOnly" });
    expect(t).toContain("Fix round 3: weaken only.");
  });

  test("lists every failed slug with its story path, and every result path", () => {
    const t = fixTask({
      specPath: "/s.md", round: 1, kind: "Free",
      failed: [{ slug: "one-btop", storyPath: "/f/one-btop-r1.md" }, { slug: "own-kill", storyPath: "/f/own-kill-r1.md" }],
      resultPaths: [{ slug: "one-btop", path: "/m/one-btop/result.md" }, { slug: "own-kill", path: "/m/own-kill/result.md" }],
    });
    expect(t).toContain("- one-btop: /f/one-btop-r1.md");
    expect(t).toContain("- own-kill: /f/own-kill-r1.md");
    expect(t).toContain("- one-btop: /m/one-btop/result.md");
    expect(t).toContain("- own-kill: /m/own-kill/result.md");
  });

  test("with approverFindings it has the approver line and the findings", () => {
    const t = fixTask({ ...base, round: 1, kind: "Free", approverFindings: "- D12: the opener kills by address" });
    expect(t).toContain("These findings come from the approver agent, not from the user: tag what you decide agent-decision.");
    expect(t).toContain("- D12: the opener kills by address");
  });

  test("without approverFindings it has no approver line", () => {
    const t = fixTask({ ...base, round: 1, kind: "Free" });
    expect(t).not.toContain("approver agent");
  });
});

describe("summaryMd", () => {
  test("has one table row per invariant", () => {
    const out = summaryMd(rows, []);
    const dataRows = out.split("\n").filter((l) => /^\| \d+ \|/.test(l));
    expect(dataRows.length).toBe(rows.length);
    expect(dataRows[0]).toContain("| 1 | one-btop | PASS | caught | `/run/verify/models/one-btop/result.md` | 2 | Holds after the sweep |");
  });

  test("has no counterexample section when there are no stories", () => {
    expect(summaryMd(rows, [])).not.toContain("## Counterexamples and fixes");
  });

  test("has the counterexample section with one entry per story", () => {
    const out = summaryMd(rows, stories);
    expect(out).toContain("## Counterexamples and fixes");
    expect(out).toContain("### one-btop (same)");
    expect(out).toContain("### start-token (weakened)");
    expect(out).toContain("- Fix: D26 adds a label guard");
  });
});

describe("gateSpecMd", () => {
  const out = gateSpecMd({ spec, rows, stories, decisions: agentDecisions(spec) });

  test("the invariant lines carry the link and the verdict", () => {
    expect(out).toContain("1. one-btop: at most one btop is shown. Verdict: PASS. ([result](/run/verify/models/one-btop/result.md): PASS)");
    expect(out).toContain("2. no-orphan: no btop stays after a close. Verdict: PASS. ([result](/run/verify/models/no-orphan/result.md): NOT VERIFIED)");
  });

  test("the spec text before section 5 is unchanged", () => {
    const before = spec.slice(0, spec.indexOf("## 5. Invariants"));
    expect(out.startsWith(before)).toBe(true);
  });

  test("the weakened line comes before a changed story", () => {
    const weak = out.indexOf("Weakened invariants: check these");
    const changed = out.indexOf("### own-kill (changed)");
    expect(weak).toBeGreaterThan(-1);
    expect(changed).toBeGreaterThan(weak);
  });

  test("the decisions section lists the agent decisions", () => {
    const section = out.slice(out.indexOf("## Agent decisions to confirm"));
    expect(section).toContain("- D1: btop opens in a window.");
    expect(section).toContain("- D2: The whole block is one target.");
    expect(section).not.toContain("F1.");
  });

  test("has the verification section with the table", () => {
    expect(out).toContain("## Verification");
    expect(out).toContain("| 2 | no-orphan | NOT VERIFIED |");
  });
});

describe("agentDecisions", () => {
  test("reads the 2 agent decisions of section 3", () => {
    const d = agentDecisions(spec);
    expect(d.map((x) => x.id)).toEqual(["D1", "D2"]);
    expect(d[0].text).toContain("Reason: a window keeps tabs unchanged.");
  });

  test("reads none from a spec with only fact and given entries", () => {
    const small = ["## 3. Decisions", "", "- G1. Goal. `given` (`context.md`)", "- F1. Fact. `fact` (`a.ts:1`)"].join("\n");
    expect(agentDecisions(small)).toEqual([]);
  });
});

describe("gateBlock", () => {
  test("without why it has the three lines only", () => {
    expect(gateBlock("/run/gate/SPEC.md", null)).toBe(
      'GATE OPEN: /run/gate/SPEC.md\nApprove:  forge approve\nComment:  forge followup --source gate "<comment>"',
    );
  });

  test("with why it adds the agent gate line", () => {
    const t = gateBlock("/run/gate/SPEC.md", "the approver sent the spec back 2 times");
    expect(t.endsWith("The agent gate came back to you: the approver sent the spec back 2 times")).toBe(true);
  });
});

describe("approveTask and triageTask", () => {
  test("approveTask names the gate spec, the summary, and the request", () => {
    const t = approveTask({ gateSpecPath: "/g/SPEC.md", summaryPath: "/v/summary.md", request: "/c/context.md" });
    expect(t).toContain("Gate spec: /g/SPEC.md");
    expect(t).toContain("Verify summary: /v/summary.md");
    expect(t).toContain("Request: /c/context.md");
  });

  test("triageTask shows the screen as none when there is none", () => {
    const t = triageTask({ node: "prove-one-btop", role: "proof-writer", taskPath: "/t.md", outputPath: "/o.md", screenPath: null, sig: "missing output parts", fails: 2 });
    expect(t).toContain("Its screen: none");
    expect(t).toContain("Failures so far: 2");
  });
});
