// Text templates of the flow: one task per node action, and report.md. Every function is pure:
// it takes values and returns a string. It reads no file and starts no program. Every path in a text is a path it got.
// Every task starts with a `# Task:` line, so a task never starts with `-`.

export type FixKind = "Free" | "NoNewRule" | "WeakenOnly";

/** Files of the run before a follow-up that started from an old cycle. Each is a path, or null when it does not exist. */
export interface OldInputs { context: string | null; spec: string | null; plan: string | null; findings: string | null }

export interface ReportData {
  changedLaws: { slug: string; mark: "changed" | "weakened"; reason: string; storyFirstLine: string }[];
  decisions: { id: string; text: string; reference: string; agent: boolean }[];
  laws: { slug: string; sentence: string; verdict: string; mutation: string; codeLine: string }[];
  noLaw: { id: string; reason: string }[];
  review: string;
  tests: string;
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
export function lawGenTask(a: { specPath: string; round: number; fixKind: FixKind; stories: string[]; earlierResults: string[]; lawsPath: string; currentLawsPath: string | null; modelPath: string; lawsRoot: string }): string {
  const lines = [
    `# Task: write the invariants and the laws, round ${a.round}`,
    "",
    `Spec: ${a.specPath}`,
    `Write laws.md at: ${a.lawsPath}, with the section ## Invariants (one line for each invariant: \`<number>. <slug>: <sentence>\`, each followed by \`   decision: D<k>\`) and the section ## Decisions (one line for each decision of the spec).`,
    `Write the shared model MODEL.bend at: ${a.modelPath}`,
    `Write one LAWS.bend for each invariant at: ${a.lawsRoot}/<slug>/LAWS.bend`,
    "Your output has the section ## Invariants with one line per slug `- <slug>: <mark>: <reason>`, where mark is new, same, changed, or weakened. Then the section ## Fixes, then a SUMMARY line and a STATUS line.",
  ];
  if (a.currentLawsPath) lines.push(`The laws before this round: read this file first: ${a.currentLawsPath}`);
  if (a.stories.length) {
    lines.push("", "Counterexample stories:");
    for (const s of a.stories) lines.push(`- ${s}`);
  }
  if (a.earlierResults.length) {
    lines.push("", "Earlier model results:");
    for (const r of a.earlierResults) lines.push(`- ${r}`);
  }
  if (a.fixKind === "NoNewRule") lines.push("", `Fix round ${a.round}: no new rule. Remove the cause, or weaken the failed invariant.`);
  if (a.fixKind === "WeakenOnly") lines.push("", `Fix round ${a.round}: weaken only.`);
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
export function briefTask(a: { specPath: string; lawsPath: string; lawFolders: string[]; earlierReportPath: string | null; briefsDir: string; planPath: string; worktrees: string[] }): string {
  const lines = ["# Task: write the briefs", "", `Spec: ${a.specPath}`, `Laws: ${a.lawsPath}`, "Law folders:"];
  for (const f of a.lawFolders) lines.push(`- ${f}`);
  if (a.earlierReportPath) lines.push("", `Earlier report: ${a.earlierReportPath}`);
  lines.push("", `Code worktrees of the run: ${a.worktrees.length ? a.worktrees.join(", ") : "none"}`);
  lines.push(
    "",
    `Write one brief file for each change in this folder: ${a.briefsDir}, named like 01-name.md.`,
    `Write the plan at: ${a.planPath}, with one line for each brief: \`- <id> | wave <n> | files: <a>, <b> | laws: <slug>, <slug>\`.`,
    "A brief has at most 2 files. Briefs of one wave share no file.",
  );
  return lines.join("\n") + "\n";
}

/** The task of an implement node: the brief, and the laws that the brief serves. */
export function implTask(a: { briefPath: string; laws: string[] }): string {
  return [
    "# Task: implement the brief",
    "",
    `Brief: ${a.briefPath}`,
    `Laws it serves: ${a.laws.length ? a.laws.join(", ") : "none"}`,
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

/** The task of a check node: the spec, the laws, the plan, the baseline and run tests, and the base commit of the run. */
export function checkTask(a: { specPath: string; lawsPath: string; planPath: string; baselinePath: string; testsPath: string; baseCommit: string; worktrees: string[] }): string {
  return [
    "# Task: check the run",
    "",
    `Spec: ${a.specPath}`,
    `Laws: ${a.lawsPath}`,
    `Plan: ${a.planPath}`,
    `Baseline tests: ${a.baselinePath}`,
    `Run tests: ${a.testsPath}`,
    `Base commit of the run: ${a.baseCommit}`,
    `Worktrees of the run: ${a.worktrees.join(", ")}`,
    "",
    "Review the diff of the run since the base commit in each worktree, with the code-review skill, in default mode, with security included.",
    "The first line of your output is `VERDICT: PASS` or `VERDICT: FAULT`.",
    "Write these sections: ## Laws (one line for each law: `- <slug> | <path>:<line> | holds|broken`), ## Review (groups Must fix and Comments), ## Tests (new failures against the baseline), and ## Faults (only for FAULT: what implement must fix).",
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

/** The task of a triage node for a failed install: the command, and the tail of its output. */
export function setupTriageTask(a: { command: string; outputTail: string }): string {
  return [
    "# Task: triage a failed install",
    "",
    `Install command: ${a.command}`,
    "Output tail:",
    a.outputTail.trimEnd(),
    "",
    "Your output has one line that starts with RETRY: or BLOCK:, and the reason after it.",
    "For RETRY, add the section ## Command with one command line: the install to run instead.",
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

/** report.md, in this order: changed laws, decisions, laws, review and tests, result. */
export function reportMd(d: ReportData): string {
  const out: string[] = ["# Run report", ""];

  out.push("## Changed laws", "");
  const weakened = d.changedLaws.filter((c) => c.mark === "weakened");
  const changed = d.changedLaws.filter((c) => c.mark === "changed");
  if (!d.changedLaws.length) out.push("None");
  for (const c of [...weakened, ...changed]) out.push(`- ${c.slug} (${c.mark}): ${c.reason}. Story: ${c.storyFirstLine}`);
  out.push("");

  out.push("## Decisions", "");
  if (!d.decisions.length) out.push("None");
  for (const x of d.decisions) {
    out.push(x.agent ? `- ${x.id}: ${x.text} Agent decision: ${x.reference}` : `- ${x.id}: ${x.text} Reference: ${x.reference}`);
  }
  out.push("");

  out.push("## Laws", "");
  if (!d.laws.length) out.push("None");
  else {
    out.push("| Slug | Sentence | Verdict | Mutation | Code line |", "|---|---|---|---|---|");
    for (const l of d.laws) out.push(`| ${cell(l.slug)} | ${cell(l.sentence)} | ${cell(l.verdict)} | ${cell(l.mutation)} | ${cell(l.codeLine)} |`);
  }
  out.push("", "Decisions without a law", "");
  if (!d.noLaw.length) out.push("None");
  for (const x of d.noLaw) out.push(`- ${x.id}: ${x.reason}`);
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
