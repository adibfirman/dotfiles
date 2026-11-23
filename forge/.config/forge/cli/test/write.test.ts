import { describe, expect, test } from "bun:test";
import { briefTask, checkTask, commitTask, findTask, fixTask, grillTask, implTask, lawGenTask, proofTask, reportMd, routeTask, triageTask, type ReportData } from "../src/write";

const reportData = (over: Partial<ReportData> = {}): ReportData => ({
  changedPromises: [],
  changedRules: [],
  decisions: [{ id: "D1", text: "sell tea", reference: "src/a.ts:1", agent: false }],
  promises: [{ id: "P1", sentence: "nothing is lost", laws: [] }],
  laws: [{ slug: "a", sentence: "s", verdict: "PASS", mutation: "caught", codeLine: "n/a" }],
  notModelled: [{ id: "D2", reason: "a label" }],
  review: "",
  tests: "",
  fixRounds: 0,
  steps: [],
  commit: "abc1234",
  stopReason: null,
  ...over,
});

test("reportMd: laws from an earlier cycle print one line in place of the promise and not-modelled lists; the laws table still prints", () => {
  const line = "The laws of this cycle come from an earlier cycle; they have no promise and decision lists.";
  const earlier = reportMd(reportData({ earlierLaws: true }));
  expect(earlier.split(line).length - 1).toBe(2);
  expect(earlier).not.toContain("Laws: none");
  expect(earlier).not.toContain("- D2: a label");
  expect(earlier).toContain("| a | s | PASS | caught | n/a |");
  const current = reportMd(reportData({ earlierLaws: false }));
  expect(current).toContain("- P1: nothing is lost Laws: none");
  expect(current).toContain("- D2: a label");
  expect(current).not.toContain(line);
});

describe("grillTask", () => {
  test("names the request, the earlier rounds, finds, and spec", () => {
    const t = grillTask({ mode: "auto", round: 2, last: false, request: "/c/context.md", earlierRounds: ["/g/round-1.md"], earlierFinds: ["/g/find-r1.md"], earlierSpec: "/c/old/SPEC.md", roundPath: "/g/round-2.md", roundDir: "/g", specPath: "/g/SPEC.md" });
    expect(t).toContain("Request: /c/context.md");
    expect(t).toContain("- /g/round-1.md");
    expect(t).toContain("- /g/find-r1.md");
    expect(t).toContain("Earlier spec: /c/old/SPEC.md");
  });

  test("names the round file and the recap file to write", () => {
    const t = grillTask({ mode: "auto", round: 2, last: false, request: "r", earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: "/g/round-2.md", roundDir: "/g", specPath: "/g/SPEC.md" });
    expect(t).toContain("Round file to write: /g/round-2.md");
    expect(t).toContain("Recap file to write: /g/SPEC.md");
    expect(t).toContain("`NEXT: questions`");
    expect(t).toContain("`NEXT: recap`");
  });

  test("the last round adds the recap line", () => {
    const base = { mode: "auto" as const, request: "r", earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: "/g/round-3.md", roundDir: "/g", specPath: "/g/SPEC.md" };
    expect(grillTask({ ...base, round: 3, last: true })).toContain("This is the last round: write the recap.");
    expect(grillTask({ ...base, round: 1, last: false })).not.toContain("last round");
  });

  test("never starts with a dash", () => {
    expect(grillTask({ mode: "me", round: 1, last: false, request: "- a list", earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: "/g/round-1.md", roundDir: "/g", specPath: "/g/SPEC.md" }).startsWith("-")).toBe(false);
  });
});

describe("findTask", () => {
  test("names the round file and every fact question", () => {
    const t = findTask({ roundPath: "/g/round-1.md", questions: ["Q1 [fact]: where is the bar?", "Q4 [fact]: which file starts btop?"] });
    expect(t).toContain("Round file: /g/round-1.md");
    expect(t).toContain("- Q1 [fact]: where is the bar?");
    expect(t).toContain("- Q4 [fact]: which file starts btop?");
  });
});

describe("lawGenTask", () => {
  const base = {
    specPath: "/c/grill/SPEC.md",
    stories: ["/v/fixes/one-btop-r1.md"],
    earlierResults: ["/v/laws/one-btop/result.md"],
    lawsPath: "/v/laws.md",
    currentLawsPath: "/v/laws.md",
    modelPath: "/v/model/MODEL.bend",
    lawsRoot: "/v/laws",
  };

  test("names the spec, the stories, the earlier results, and every path to write", () => {
    const t = lawGenTask({ ...base, round: 1, fixKind: "Free" });
    expect(t).toContain("Spec: /c/grill/SPEC.md");
    expect(t).toContain("- /v/fixes/one-btop-r1.md");
    expect(t).toContain("- /v/laws/one-btop/result.md");
    expect(t).toContain("Write laws.md at: /v/laws.md");
    expect(t).toContain("Write the shared model MODEL.bend at: /v/model/MODEL.bend");
    expect(t).toContain("Write one LAWS.bend for each invariant at: /v/laws/<slug>/LAWS.bend");
    expect(t).toContain("The laws before this round: read this file first: /v/laws.md");
  });

  test("no current laws line when there is no copy", () => {
    expect(lawGenTask({ ...base, currentLawsPath: null, round: 0, fixKind: "Free" })).not.toContain("The laws before this round");
  });

  test("Free has no fix line", () => {
    expect(lawGenTask({ ...base, round: 0, fixKind: "Free" })).not.toContain("Fix round");
  });

  test("an untestable law names the cannot-test line and its ## Blocked text in place of a story", () => {
    const t = lawGenTask({
      ...base,
      stories: [],
      untestable: [{ slug: "one-btop", promise: "P1", blocked: "No mutant breaks the law." }],
      round: 2,
      fixKind: "NoNewRule",
    });
    expect(t).toContain(
      "- Law one-btop (promise P1): the model cannot test it. Its invariant holds for every variant of the model. Make the invariant read the state, and add the missing state to the model.",
    );
    expect(t).toContain("  No mutant breaks the law.");
    expect(t).not.toContain("Counterexample stories");
    expect(t).toContain("mark is new, same, changed, weakened, or remodelled");
  });

  test("NoNewRule has the exact fix line with its round", () => {
    expect(lawGenTask({ ...base, round: 2, fixKind: "NoNewRule" })).toContain("Fix round 2: no new rule. Remove the cause, or weaken the failed invariant.");
  });

  test("WeakenOnly has the exact fix line with its round", () => {
    expect(lawGenTask({ ...base, round: 3, fixKind: "WeakenOnly" })).toContain("Fix round 3: weaken only.");
  });
});

describe("proofTask", () => {
  test("names the law folder, the model, and the spec", () => {
    const t = proofTask({ slug: "one-btop", lawFolder: "/v/laws/one-btop", modelPath: "/v/model/MODEL.bend", specPath: "/c/grill/SPEC.md" });
    expect(t).toContain("Law folder: /v/laws/one-btop");
    expect(t).toContain("Law file: /v/laws/one-btop/LAWS.bend");
    expect(t).toContain("Model: /v/model/MODEL.bend");
    expect(t).toContain("Spec: /c/grill/SPEC.md");
    expect(t).not.toContain("Note:");
  });

  test("adds the note when given", () => {
    expect(proofTask({ slug: "a", lawFolder: "/l", modelPath: "/m", specPath: "/s", note: "the model changed" })).toContain("Note: the model changed");
  });
});

describe("briefTask", () => {
  test("names the spec, the laws, every law folder, the briefs folder, the plan, and the earlier report", () => {
    const t = briefTask({ specPath: "/c/grill/SPEC.md", lawsPath: "/c/verify/laws.md", lawFolders: ["/c/verify/laws/one-btop"], earlierReportPath: "/old/report.md", briefsDir: "/c/exec/briefs", planPath: "/c/exec/plan.md", worktrees: ["/w/one"] });
    expect(t).toContain("Spec: /c/grill/SPEC.md");
    expect(t).toContain("Laws: /c/verify/laws.md");
    expect(t).toContain("- /c/verify/laws/one-btop");
    expect(t).toContain("Earlier report: /old/report.md");
    expect(t).toContain("this folder: /c/exec/briefs,");
    expect(t).toContain("Write the plan at: /c/exec/plan.md,");
  });

  test("has no earlier report line when there is none", () => {
    expect(briefTask({ specPath: "/s", lawsPath: "/l", lawFolders: [], earlierReportPath: null, briefsDir: "/b", planPath: "/p", worktrees: [] })).not.toContain("Earlier report");
  });
});

describe("implTask", () => {
  test("names the brief and the laws it serves", () => {
    const t = implTask({ briefPath: "/c/exec/briefs/01-bar.md", laws: ["one-btop", "no-orphan"], lawsPath: "/c/verify/laws.md" });
    expect(t).toContain("Brief: /c/exec/briefs/01-bar.md");
    expect(t).toContain("Laws it serves: one-btop, no-orphan");
  });

  test("says none when the brief serves no law", () => {
    expect(implTask({ briefPath: "/b.md", laws: [], lawsPath: "/l.md" })).toContain("Laws it serves: none");
  });

  test("names the laws file, and says its ## Changed decisions wins over the spec", () => {
    const t = implTask({ briefPath: "/b.md", laws: [], lawsPath: "/c/verify/laws.md" });
    expect(t).toContain("Laws file: /c/verify/laws.md. Its section ## Changed decisions wins over the same decision or promise in the spec.");
  });
});

describe("lawGenTask and the grill input of a follow-up", () => {
  const gen = { specPath: "/g/SPEC.md", fixKind: "Free" as const, stories: [], earlierResults: [], lawsPath: "/v/laws.md", currentLawsPath: null, modelPath: "/v/model/MODEL.bend", lawsRoot: "/v/laws" };

  test("the first round asks for promise and decision lines, and no ## Changed decisions", () => {
    const t = lawGenTask({ ...gen, round: 0 });
    expect(t).toContain("each followed by `   promise: P<k>`");
    expect(t).toContain("`D<k>: modelled` or `D<k>: not modelled: <reason>`");
    expect(t).not.toContain("## Changed decisions");
  });

  test("a fix round asks for the ## Changed decisions lines with the why part, and keeps the earlier lines", () => {
    const t = lawGenTask({ ...gen, round: 1, fixKind: "Free" });
    expect(t).toContain("Fix round 1: the section ## Changed decisions of laws.md is required.");
    expect(t).toContain("`P<k>: <new sentence> | was: <old sentence> | why: <the counterexample in one line>`");
    expect(t).toContain("Keep every line of ## Changed decisions from the laws before this round.");
  });

  test("a follow-up grill names the earlier laws and says its changes win", () => {
    const t = grillTask({ mode: "auto", round: 1, last: false, request: "r", earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: "/g/round-1.md", roundDir: "/g", specPath: "/g/SPEC.md", inputs: { context: null, spec: null, plan: null, findings: null, laws: "/old/verify/laws.md" } });
    expect(t).toContain("- Laws of the run before this follow-up: /old/verify/laws.md");
    expect(t).toContain("Its section ## Changed decisions holds the changes of the earlier fix rounds.");
  });
});

describe("fixTask", () => {
  test("names the check output and the faults", () => {
    const t = fixTask({ faults: "- the bar reads the wrong file", checkPath: "/c/exec/check-r1.md" });
    expect(t).toContain("Check output: /c/exec/check-r1.md");
    expect(t).toContain("- the bar reads the wrong file");
  });
});

describe("checkTask", () => {
  test("names every path, the worktrees, and the base commit", () => {
    const t = checkTask({ specPath: "/s.md", lawsPath: "/l.md", planPath: "/p.md", testsPath: "/t.json", baseCommit: "abc1234", worktrees: ["/w/one"] });
    for (const v of ["/s.md", "/l.md", "/p.md", "/t.json", "abc1234", "Worktrees of the run: /w/one"]) expect(t).toContain(v);
    expect(t.startsWith("# Task:")).toBe(true);
  });

  test("names no baseline, and asks for the TESTS: not run line and the ENV notes", () => {
    const t = checkTask({ specPath: "/s.md", lawsPath: "/l.md", planPath: "/p.md", testsPath: "/t.json", baseCommit: "abc1234", worktrees: ["/w/one"] });
    expect(t).not.toContain("aseline");
    expect(t).toContain("TESTS: not run: <reason>");
    expect(t).toContain("ENV: <what failed>");
  });
});

describe("commitTask", () => {
  test("names the plan, the check output, the worktrees, and the staging rule", () => {
    const t = commitTask({ planPath: "/p.md", checkPath: "/c.md", worktrees: ["/w/one"] });
    expect(t).toContain("Plan: /p.md");
    expect(t).toContain("Check output: /c.md");
    expect(t).toContain("Code worktrees: /w/one");
    expect(t).toContain("Stage only the files that the plan lists");
  });
});

describe("triageTask", () => {
  test("shows the screen as none when there is none", () => {
    const t = triageTask({ node: "prove-one-btop", role: "law-proof", taskPath: "/t.md", outputPath: "/o.md", screenPath: null, sig: "missing output parts", fails: 2 });
    expect(t).toContain("Its screen: none");
    expect(t).toContain("Failures so far: 2");
  });

  test("asks a RETRY for the ## Task section", () => {
    const t = triageTask({ node: "prove-one-btop", role: "law-proof", taskPath: "/t.md", outputPath: "/o.md", screenPath: null, sig: "missing output parts", fails: 2 });
    expect(t).toContain("## Task");
  });
});

describe("routeTask", () => {
  test("names the follow-up id, its source, its text, the newest spec, and the route file", () => {
    const t = routeTask({ followupId: "f42", text: "also show the clock", source: "user", specPath: "/c/grill/SPEC.md", outputPath: "/c/route-f42.md" });
    expect(t).toContain("Follow-up id: f42");
    expect(t).toContain("Source: user");
    expect(t).toContain("Newest spec: /c/grill/SPEC.md");
    expect(t).toContain("Write your route file at: /c/route-f42.md");
    expect(t).toContain("also show the clock");
    expect(t).toContain('"followup":"f42"');
  });

  test("says none when there is no spec yet", () => {
    expect(routeTask({ followupId: "f1", text: "x", source: "user", specPath: null, outputPath: "/c/route-f1.md" })).toContain("Newest spec: none");
  });
});

describe("reportMd", () => {
  const data: ReportData = {
    changedPromises: [{ id: "P2", sentence: "one exception at most", was: "no exception", why: "a stale btop stayed live" }],
    changedRules: [
      { id: "D4", sentence: "the kill targets one terminal", isNew: false, why: "the kill hit another terminal" },
      { id: "D5", sentence: "a cleanup runs first", isNew: true, why: "a window stayed open" },
    ],
    decisions: [
      { id: "D1", text: "btop opens in a window.", reference: "AGENT-DECISION: a window keeps tabs unchanged", agent: true },
      { id: "D2", text: "The bar reads the core list.", reference: "`mods/bar.js:9`", agent: false },
    ],
    promises: [{ id: "P1", sentence: "there is never more than one btop window", laws: ["one-btop"] }],
    laws: [{ slug: "one-btop", sentence: "at most one btop", verdict: "PASS", mutation: "caught", codeLine: "/w/main.js:4" }],
    notModelled: [{ id: "D3", reason: "the badge is red" }],
    review: "### Must fix\n- none",
    tests: "0 new failures",
    fixRounds: 1,
    steps: ["link the mod into ~/.config/herdr-app/mods/", "log in to the cloud console"],
    commit: "abc1234",
    stopReason: null,
  };

  test("prints the sections in order", () => {
    const out = reportMd(data);
    const order = ["## Changed promises and decisions", "## Decisions", "## Promises", "## Laws", "## Review and tests", "## Steps for you", "## Result"].map((h) => out.indexOf(h));
    for (const i of order) expect(i).toBeGreaterThan(-1);
    expect([...order].sort((x, y) => x - y)).toEqual(order);
  });

  test("lists weaker promises first, then the changed and new rules, each with its reason", () => {
    const out = reportMd(data);
    expect(out).toContain("- P2 (weaker): one exception at most. Was: no exception. Reason: a stale btop stayed live");
    expect(out.indexOf("- P2 (weaker)")).toBeLessThan(out.indexOf("- D4 (changed)"));
    expect(out).toContain("- D5 (new): a cleanup runs first. Reason: a window stayed open");
  });

  test("prints None for an empty changed section", () => {
    const out = reportMd({ ...data, changedPromises: [], changedRules: [] });
    expect(out.split("## Decisions")[0]).toContain("## Changed promises and decisions\n\nNone\n");
  });

  test("lists each promise with its laws", () => {
    const out = reportMd(data);
    expect(out).toContain("## Promises\n\n- P1: there is never more than one btop window Laws: one-btop\n");
    expect(reportMd({ ...data, promises: [] })).toContain("## Promises\n\nNone\n");
  });

  test("marks agent decisions and gives the commit hash", () => {
    const out = reportMd(data);
    expect(out).toContain("- D1: btop opens in a window. Agent decision: AGENT-DECISION: a window keeps tabs unchanged");
    expect(out).toContain("Commit: abc1234");
    expect(out).toContain("Fix rounds used: 1");
  });

  test("prints the stop reason when there is no commit", () => {
    const out = reportMd({ ...data, commit: null, stopReason: "the check still finds faults after the fix rounds" });
    expect(out).toContain("Stopped: the check still finds faults after the fix rounds");
  });

  test("starts with the Tests not run section when the check gave the reason, and has none otherwise", () => {
    const out = reportMd({ ...data, testsNotRun: "no test command is set" });
    expect(out.startsWith("# Run report\n\n## Tests not run\n\nno test command is set\n")).toBe(true);
    expect(reportMd({ ...data, testsNotRun: null })).not.toContain("## Tests not run");
    expect(reportMd(data)).not.toContain("## Tests not run");
  });

  test("lists the decisions that are not in the model below the laws table", () => {
    const out = reportMd(data);
    const block = out.split("## Laws")[1].split("## Review and tests")[0];
    expect(block).toContain("Decisions that are not in the model\n\n- D3: the badge is red\n");
    expect(block.indexOf("| Slug |")).toBeLessThan(block.indexOf("Decisions that are not in the model"));
    expect(reportMd({ ...data, notModelled: [] })).toContain("Decisions that are not in the model\n\nNone\n");
  });

  test("lists each step, and prints None when there are none", () => {
    const out = reportMd(data);
    expect(out).toContain("## Steps for you\n\n- link the mod into ~/.config/herdr-app/mods/\n- log in to the cloud console\n\n## Result");
    expect(reportMd({ ...data, steps: [] })).toContain("## Steps for you\n\nNone\n\n## Result");
    expect(reportMd({ ...data, steps: [], stepsText: "**run the tool**\n-" })).toContain("## Steps for you\n\n**run the tool**\n-\n\n## Result");
  });
});

test("grill, mode me: the task states the round file rule and that forge sends the answers path after each round", () => {
  const t = grillTask({ mode: "me", round: 1, last: false, request: "r", earlierRounds: [], earlierFinds: [], earlierSpec: null, roundPath: "/g/round-1.md", roundDir: "/g", specPath: "/g/SPEC.md" });
  expect(t).toContain("every round writes /g/round-<k>.md, with k from 1");
  expect(t).toContain("answers file /g/find-r<k>.md");
});

describe("proof gaps, conflicts, and the package manager line (D4, D5, D6)", () => {
  test("reportMd: the Tests not run, Proof gaps, and Conflicts sections come first, in this order", () => {
    const out = reportMd(reportData({
      testsNotRun: "no test script",
      proofGaps: [{ slug: "paid-once", promise: "P1", reason: "no mutant is caught" }],
      conflicts: [{ id: "D1", text: "src/a.ts:9 sorts by id" }],
    }));
    const order = ["## Tests not run", "## Proof gaps", "## Conflicts with your decisions", "## Changed promises and decisions"].map((h) => out.indexOf(h));
    for (const i of order) expect(i).toBeGreaterThan(-1);
    expect([...order].sort((x, y) => x - y)).toEqual(order);
    expect(out).toContain("- paid-once (promise P1): no mutant is caught");
    expect(out).toContain("- D1: src/a.ts:9 sorts by id");
  });

  test("reportMd: the gap and conflict sections are left out when there is nothing to name", () => {
    const out = reportMd(reportData());
    expect(out).not.toContain("## Proof gaps");
    expect(out).not.toContain("## Conflicts with your decisions");
  });

  test("briefTask: the package manager line of each worktree, and each proof gap", () => {
    const t = briefTask({
      specPath: "/s.md", lawsPath: "/l.md", lawFolders: [], earlierReportPath: null, briefsDir: "/b", planPath: "/p.md", worktrees: ["/w/one", "/w/two"],
      packageManagers: [{ worktree: "/w/one", command: "pm" }, { worktree: "/w/two", command: null }],
      gaps: ["Proof gap: paid-once (promise P1): no mutant is caught"],
    });
    expect(t).toContain("Package manager command: pm (worktree /w/one)");
    expect(t).toContain("Package manager command: none (worktree /w/two: no lockfile found)");
    expect(t).toContain("- Proof gap: paid-once (promise P1): no mutant is caught");
  });

  test("checkTask: each proof gap is named, and the check line for it is asked for", () => {
    const t = checkTask({ specPath: "/s.md", lawsPath: "/l.md", planPath: "/p.md", testsPath: "/t.json", baseCommit: "abc1234", worktrees: ["/w/one"], gaps: ["Proof gap: paid-once (promise P1): no mutant is caught"] });
    expect(t).toContain("- Proof gap: paid-once (promise P1): no mutant is caught");
    expect(t).toContain("Check its promise in the code by hand");
  });
});
