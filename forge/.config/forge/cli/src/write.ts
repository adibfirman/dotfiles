// Text templates of the flow: one task per node action, and report.md. Every function is pure:
// it takes values and returns a string. It reads no file and starts no program. Every path in a text is a path it got.
// Every task starts with a `# Task:` line, so a task never starts with `-`.

export type FixKind = "Free" | "NoNewRule" | "WeakenOnly";

/** Files of the run before a follow-up that started from an old cycle. Each is a path, or null when it does not exist. */
export interface OldInputs { context: string | null; spec: string | null; plan: string | null; findings: string | null; laws: string | null }

export interface ReportData {
  /** The promises that a fix round weakened, from the `## Changed decisions` lines that start with P. */
  changedPromises: { id: string; sentence: string; was: string | null; why: string }[];
  /** The rules that a fix round changed or added, from the `## Changed decisions` lines that start with D. */
  changedRules: { id: string; sentence: string; isNew: boolean; why: string }[];
  decisions: { id: string; text: string; reference: string; agent: boolean }[];
  promises: { id: string; sentence: string; laws: string[] }[];
  laws: { slug: string; sentence: string; verdict: string; mutation: string; codeLine: string }[];
  /** The decisions that are not in the model, with the reason from their `not modelled` line. */
  notModelled: { id: string; reason: string }[];
  /** True when laws.md has no ## Promises section: the report then prints one line in place of the promise and decision lists. */
  earlierLaws?: boolean;
  review: string;
  tests: string;
  /** The reason of the `TESTS: not run: <reason>` line of the newest check output, or null when tests ran. */
  testsNotRun?: string | null;
  /** The laws whose proof ended with a gap: the promise of the law, and the reason. */
  proofGaps?: { slug: string; promise: string; reason: string }[];
  /** The CONFLICT lines of the spec: the decision and the line that the code shows against it. */
  conflicts?: { id: string; text: string }[];
  fixRounds: number;
  steps: string[];
  /** The text of the Steps for you sections when no step could be read from it, shown as it is. Null otherwise. */
  stepsText?: string | null;
  commit: string | null;
  stopReason: string | null;
}

/** The task of a grill node. Mode "auto" writes one round file or the recap. Mode "me" talks with the user in its terminal. */
export function grillTask(a: { mode: "auto" | "me"; round: number; last: boolean; request: string; earlierRounds: string[]; earlierFinds: string[]; earlierSpec: string | null; roundPath: string; roundDir: string; specPath: string; inputs?: OldInputs | null }): string {
  const lines = [`# Task: grill, mode ${a.mode}, round ${a.round}`, "", `Request: ${a.request}`, `Round file to write: ${a.roundPath}`, `Recap file to write: ${a.specPath}`];
  if (a.earlierRounds.length) {
    lines.push("", "Earlier round files:");
    for (const p of a.earlierRounds) lines.push(`- ${p}`);
  }
  if (a.earlierFinds.length) {
    lines.push("", "Earlier find files:");
    for (const p of a.earlierFinds) lines.push(`- ${p}`);
  }
  if (a.earlierSpec) lines.push("", `Earlier spec: ${a.earlierSpec}`);
  if (a.inputs) {
    lines.push("", "Inputs of the run before this follow-up. Read them first, and do not ask for a fact that they answer.");
    if (a.inputs.context) lines.push(`- Request of the first cycle: ${a.inputs.context}`);
    if (a.inputs.spec) lines.push(`- Earlier spec: ${a.inputs.spec}`);
    if (a.inputs.plan) lines.push(`- Earlier plan: ${a.inputs.plan}`);
    if (a.inputs.findings) lines.push(`- Findings of an earlier, unfinished grill: ${a.inputs.findings}`);
    if (a.inputs.laws) {
      lines.push(
        `- Laws of the run before this follow-up: ${a.inputs.laws}`,
        "  Its section ## Changed decisions holds the changes of the earlier fix rounds. Those changes win over the same decision or promise in the earlier spec. Take them into the new recap.",
      );
    }
  }
  lines.push("");
  if (a.mode === "auto") {
    lines.push(
      "Either write the round file, then your output with the first line `NEXT: questions`. Or write the recap file, then your output with the first line `NEXT: recap`.",
      "Round file format: one line per question, `Q<n> [fact]: <text>` or `Q<n> [choice]: <text>`.",
      "After each choice question, write `DECISION: <text>` and `REASON: <text>`.",
    );
  } else {
    lines.push(
      "Talk with the user in this terminal. Write the round file, wait for the message from forge that names the find file, then repeat.",
      `Round files: every round writes ${a.roundDir}/round-<k>.md, with k from 1 for the first round.`,
      `After each round, forge sends you a message that names the answers file ${a.roundDir}/find-r<k>.md for that round.`,
      "At the end, write the recap file, then your output with the first line `NEXT: recap`.",
    );
  }
  if (a.last) lines.push("This is the last round: write the recap.");
  return lines.join("\n") + "\n";
}

/** The task of a find-proof node: the round file and the fact questions of that round. */
export function findTask(a: { roundPath: string; questions: string[] }): string {
  const lines = [
    "# Task: find the answers to the fact questions",
    "",
    `Round file: ${a.roundPath}`,
    "Fact questions:",
  ];
  for (const q of a.questions) lines.push(`- ${q}`);
  lines.push(
    "",
    "Write one section `## Q<n>` for each fact question. Each section has one line `ANSWER: <text>` and one or more lines `REF: <reference>`.",
    "Reference forms: `<path>:<line>`, `commit <hash>`, `refs/<file>`, an `https://` URL, or `none: <what was searched>`.",
  );
  return lines.join("\n") + "\n";
}

/** The task of a law-generate node: the spec, the round, the fix kind line, the counterexample stories, the earlier model results. */
export function lawGenTask(a: { specPath: string; round: number; fixKind: FixKind; stories: string[]; untestable?: { slug: string; promise: string; blocked: string }[]; earlierResults: string[]; lawsPath: string; currentLawsPath: string | null; modelPath: string; lawsRoot: string }): string {
  const lines = [
    `# Task: write the invariants and the laws, round ${a.round}`,
    "",
    `Spec: ${a.specPath}`,
    `Write laws.md at: ${a.lawsPath}, with the section ## Invariants (one line for each invariant: \`<number>. <slug>: <sentence>\`, each followed by \`   promise: P<k>\`), the section ## Promises (one line for each promise of the spec: \`P<k>: <slug>[, <slug>]\`), the section ## Decisions (one line for each decision of the spec: \`D<k>: modelled\` or \`D<k>: not modelled: <reason>\`).`,
    "Each law states one promise, in the words of the promise, and nothing more. The model has only the rules marked modelled. Never add a guard that no decision states.",
    `Write the shared model MODEL.bend at: ${a.modelPath}`,
    `Write one LAWS.bend for each invariant at: ${a.lawsRoot}/<slug>/LAWS.bend`,
    "Your output has the section ## Invariants with one line per slug `- <slug>: <mark>: <reason>`, where mark is new, same, changed, weakened, or remodelled. Then the section ## Fixes, then a SUMMARY line and a STATUS line.",
  ];
  if (a.currentLawsPath) lines.push(`The laws before this round: read this file first: ${a.currentLawsPath}`);
  if (a.stories.length) {
    lines.push("", "Counterexample stories:");
    for (const s of a.stories) lines.push(`- ${s}`);
  }
  if (a.untestable?.length) {
    lines.push("", "Untestable laws: mark each one remodelled, and change the model in this round.");
    for (const u of a.untestable) {
      lines.push(`- Law ${u.slug} (promise ${u.promise}): the model cannot test it. Its invariant holds for every variant of the model. Make the invariant read the state, and add the missing state to the model.`);
      lines.push("  Its ## Blocked text:", ...u.blocked.split("\n").map((l) => `  ${l}`));
    }
  }
  if (a.earlierResults.length) {
    lines.push("", "Earlier model results:");
    for (const r of a.earlierResults) lines.push(`- ${r}`);
  }
  if (a.fixKind === "NoNewRule") lines.push("", `Fix round ${a.round}: no new rule. Remove the cause, or weaken the failed invariant.`);
  if (a.fixKind === "WeakenOnly") lines.push("", `Fix round ${a.round}: weaken only.`);
  if (a.round >= 1) {
    lines.push(
      "",
      `Fix round ${a.round}: the section ## Changed decisions of laws.md is required. Write one line for each change of a rule or a promise, with the counterexample as the reason:`,
      "- a changed rule: `D<k>: <new sentence> | was: <old sentence> | why: <the counterexample in one line>`",
      "- a new rule: `D<k>: <sentence> | new | why: <the counterexample in one line>`",
      "- a weaker promise: `P<k>: <new sentence> | was: <old sentence> | why: <the counterexample in one line>`",
      "Keep every line of ## Changed decisions from the laws before this round.",
    );
  }
  return lines.join("\n") + "\n";
}

/** The task of a law-proof node: the law folder, the model, the spec, and an optional note. */
export function proofTask(a: { slug: string; lawFolder: string; modelPath: string; specPath: string; note?: string }): string {
  const lines = [
    `# Task: prove the law ${a.slug}`,
    "",
    `Law folder: ${a.lawFolder}`,
    `Law file: ${a.lawFolder}/LAWS.bend`,
    `Model: ${a.modelPath}`,
    `Spec: ${a.specPath}`,
    "Do not change the model or the law file.",
    "Write PROOF.bend, cex/, mutant/, and result.md in the law folder. result.md is your answer: write that one file, with no copy.",
  ];
  if (a.note) lines.push("", `Note: ${a.note}`);
  return lines.join("\n") + "\n";
}

/** The task of a brief node: the spec, the laws, the law folders, and the earlier report when there is one. */
export function briefTask(a: { specPath: string; lawsPath: string; lawFolders: string[]; earlierReportPath: string | null; briefsDir: string; planPath: string; worktrees: string[]; gaps?: string[]; packageManagers?: { worktree: string; command: string | null }[] }): string {
  const lines = ["# Task: write the briefs", "", `Spec: ${a.specPath}`, `Laws: ${a.lawsPath}`, "Law folders:"];
  for (const f of a.lawFolders) lines.push(`- ${f}`);
  if (a.earlierReportPath) lines.push("", `Earlier report: ${a.earlierReportPath}`);
  lines.push(
    "",
    "The section ## Changed decisions of the laws file wins over the same decision or promise in the spec.",
    `Code worktrees of the run: ${a.worktrees.length ? a.worktrees.join(", ") : "none"}`,
  );
  for (const p of a.packageManagers ?? []) {
    lines.push(p.command === null
      ? `Package manager command: none (worktree ${p.worktree}: no lockfile found)`
      : `Package manager command: ${p.command} (worktree ${p.worktree})`);
  }
  if (a.gaps?.length) {
    lines.push("", "Proof gaps: a law below has no proof. Name each gap in the brief of the unit that touches its promise.");
    for (const g of a.gaps) lines.push(`- ${g}`);
  }
  lines.push(
    "",
    `Write one brief file for each change in this folder: ${a.briefsDir}, named like 01-name.md.`,
    `Write the plan at: ${a.planPath}, with one line for each brief: \`- <id> | wave <n> | files: <a>, <b> | laws: <slug>, <slug>\`.`,
    "A brief has at most 2 files. Briefs of one wave share no file.",
  );
  return lines.join("\n") + "\n";
}

/** The task of an implement node: the brief, and the laws that the brief serves. */
export function implTask(a: { briefPath: string; laws: string[]; lawsPath: string }): string {
  return [
    "# Task: implement the brief",
    "",
    `Brief: ${a.briefPath}`,
    `Laws it serves: ${a.laws.length ? a.laws.join(", ") : "none"}`,
    `Laws file: ${a.lawsPath}. Its section ## Changed decisions wins over the same decision or promise in the spec.`,
    "",
    "Do only the steps in the brief.",
    "The last line of your output is `STATUS: done`, or `STATUS: failed: <reason>`.",
  ].join("\n") + "\n";
}

/** The task of a fix node after a failed check: the faults, and the check output that holds them. */
export function fixTask(a: { faults: string; checkPath: string }): string {
  return [
    "# Task: fix the faults",
    "",
    `Check output: ${a.checkPath}`,
    "Faults to fix:",
    a.faults,
    "",
    "Fix only these faults.",
    "The last line of your output is `STATUS: done`, or `STATUS: failed: <reason>`.",
  ].join("\n") + "\n";
}

/** The task of a check node: the spec, the laws, the plan, the run tests, and the base commit of the run. */
export function checkTask(a: { specPath: string; lawsPath: string; planPath: string; testsPath: string; baseCommit: string; worktrees: string[]; gaps?: string[] }): string {
  const gapLines = a.gaps?.length
    ? ["", "Proof gaps: a law below has no proof. Check its promise in the code by hand. Its line in ## Laws has the normal form `- <slug> | <path>:<line> | holds` or `broken`. Add the line `checked by hand, no proof: <slug>` under ## Notes.", ...a.gaps.map((g) => `- ${g}`)]
    : [];
  return [
    "# Task: check the run",
    "",
    `Spec: ${a.specPath}`,
    `Laws: ${a.lawsPath}`,
    `Plan: ${a.planPath}`,
    `Run tests: ${a.testsPath}`,
    `Base commit of the run: ${a.baseCommit}`,
    `Worktrees of the run: ${a.worktrees.join(", ")}`,
    ...gapLines,
    "",
    "The section ## Changed decisions of the laws file wins over the same decision or promise in the spec.",
    "Review the diff of the run since the base commit in each worktree, with the code-review skill, in default mode, with security included.",
    "The first line of your output is `VERDICT: PASS` or `VERDICT: FAULT`.",
    "Write these sections: ## Laws (one line for each law: `- <slug> | <path>:<line> | holds|broken`), ## Review (groups Must fix and Comments), ## Tests (each test or typecheck failure that links to a changed file of the run, and no dash in front of the line `TESTS: not run: <reason>` when no test ran or every failure is of the environment). A changed file is a file that `git diff --name-only <base>` lists, in each worktree of the run. A failure links to a changed file when the failing test file is one, or the failure output names one, or the failing test imports or calls a file from that list. ## Notes (one line `ENV: <what failed>` for each failure of the environment: only a command that cannot start, or a package name (not a path that starts with ./ or ../) that node_modules does not have. A missing file of the repo, and a test that runs and fails on an assertion, are never ENV: judge them by the link rule. Also one line `checked by hand, no proof: <slug>` for each proof gap), and ## Faults (only for FAULT: what implement must fix). A failure of the environment is never a FAULT.",
  ].join("\n") + "\n";
}

/** The task of a commit node: the plan and the check output of the run. */
export function commitTask(a: { planPath: string; checkPath: string; worktrees: string[] }): string {
  return [
    "# Task: commit the run",
    "",
    `Plan: ${a.planPath}`,
    `Check output: ${a.checkPath}`,
    `Code worktrees: ${a.worktrees.join(", ")}`,
    "",
    "Stage only the files that the plan lists in its files parts, in each code worktree. Commit them, in the commit message style of the recent commits.",
    "Your output has the section ## Commit with the hash, and the section ## Files.",
    "If nothing changed, write `nothing to commit` in the section ## Commit.",
  ].join("\n") + "\n";
}

/** The task of a triage node: the failed node, its task, its output, its screen file, the signature, how often it failed. */
export function triageTask(a: { node: string; role: string; taskPath: string; outputPath: string; screenPath: string | null; sig: string; fails: number }): string {
  return [
    `# Task: triage the failed node ${a.node}`,
    "",
    `Role of the node: ${a.role}`,
    `Its task: ${a.taskPath}`,
    `Its output: ${a.outputPath}`,
    `Its screen: ${a.screenPath ?? "none"}`,
    `Signature: ${a.sig}`,
    `Failures so far: ${a.fails}`,
    "",
    "Your output has one line that starts with RETRY: (the node runs again) or BLOCK: (the user decides), and the reason after it.",
    "For RETRY, add the section ## Task with the full new task for the node.",
  ].join("\n") + "\n";
}

/** The task of the route agent for one follow-up: the follow-up id, its text, and its source. */
export function routeTask(a: { followupId: string; text: string; source: string; specPath: string | null; outputPath: string }): string {
  return [
    "# Task: route the follow-up",
    "",
    `Follow-up id: ${a.followupId}`,
    `Source: ${a.source}`,
    `Newest spec: ${a.specPath ?? "none"}`,
    `Write your route file at: ${a.outputPath}`,
    "Text:",
    a.text,
    "",
    "Choose grill when the spec changes. Choose exec when only the code changes.",
    `Then run: forge append cycle_open --data '{"start":"<grill|exec>","slug":"<2 to 4 words>","reason":"<one line>","followup":"${a.followupId}"}'`,
    "Then run forge coord.",
  ].join("\n") + "\n";
}

/** The text of a table cell: no line break, and every pipe escaped. */
function cell(s: string): string {
  return s.replace(/\|/g, "\\|").replace(/\n/g, " ");
}

/** The one line that replaces the promise and decision lists when the laws come from an earlier cycle. */
const EARLIER_LAWS = "The laws of this cycle come from an earlier cycle; they have no promise and decision lists.";

/** report.md, in this order: changed laws, decisions, laws, review and tests, result. */
export function reportMd(d: ReportData): string {
  const out: string[] = ["# Run report", ""];

  if (d.testsNotRun !== undefined && d.testsNotRun !== null) out.push("## Tests not run", "", d.testsNotRun, "");

  if (d.proofGaps?.length) {
    out.push("## Proof gaps", "");
    for (const g of d.proofGaps) out.push(`- ${g.slug} (promise ${g.promise}): ${g.reason}`);
    out.push("");
  }

  if (d.conflicts?.length) {
    out.push("## Conflicts with your decisions", "");
    for (const c of d.conflicts) out.push(`- ${c.id}: ${c.text}`);
    out.push("");
  }

  out.push("## Changed promises and decisions", "");
  if (!d.changedPromises.length && !d.changedRules.length) out.push("None");
  for (const p of d.changedPromises) out.push(`- ${p.id} (weaker): ${p.sentence}. Was: ${p.was ?? "none"}. Reason: ${p.why}`);
  for (const r of d.changedRules) out.push(`- ${r.id} (${r.isNew ? "new" : "changed"}): ${r.sentence}. Reason: ${r.why}`);
  out.push("");

  out.push("## Decisions", "");
  if (!d.decisions.length) out.push("None");
  for (const x of d.decisions) {
    out.push(x.agent ? `- ${x.id}: ${x.text} Agent decision: ${x.reference}` : `- ${x.id}: ${x.text} Reference: ${x.reference}`);
  }
  out.push("");

  out.push("## Promises", "");
  if (d.earlierLaws) out.push(EARLIER_LAWS);
  else {
    if (!d.promises.length) out.push("None");
    for (const p of d.promises) out.push(`- ${p.id}: ${p.sentence} Laws: ${p.laws.length ? p.laws.join(", ") : "none"}`);
  }
  out.push("");

  out.push("## Laws", "");
  if (!d.laws.length) out.push("None");
  else {
    out.push("| Slug | Sentence | Verdict | Mutation | Code line |", "|---|---|---|---|---|");
    for (const l of d.laws) out.push(`| ${cell(l.slug)} | ${cell(l.sentence)} | ${cell(l.verdict)} | ${cell(l.mutation)} | ${cell(l.codeLine)} |`);
  }
  out.push("", "Decisions that are not in the model", "");
  if (d.earlierLaws) out.push(EARLIER_LAWS);
  else {
    if (!d.notModelled.length) out.push("None");
    for (const x of d.notModelled) out.push(`- ${x.id}: ${x.reason}`);
  }
  out.push("");

  out.push("## Review and tests", "", `Fix rounds used: ${d.fixRounds}`, "", "### Review", "", d.review.trim() || "None", "", "### Tests", "", d.tests.trim() || "None", "");

  out.push("## Steps for you", "");
  if (!d.steps.length) out.push(d.stepsText ?? "None");
  for (const s of d.steps) out.push(`- ${s}`);
  out.push("");

  out.push("## Result", "");
  out.push(d.commit !== null ? `Commit: ${d.commit}` : `Stopped: ${d.stopReason ?? "no reason given"}`);

  return out.join("\n") + "\n";
}
