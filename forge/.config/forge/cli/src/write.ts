// Text templates of the verify phase: the node tasks, verify/summary.md, and gate/SPEC.md. Every function is pure:
// it takes values and returns a string. It reads no file and starts no program. Every path in a text is a path it got.

export interface InvRow { index: number; slug: string; sentence: string; verdict: "PASS" | "NOT VERIFIED" | "COUNTEREXAMPLE"; mutation: string; resultPath: string; fixRounds: number; summary: string }
export interface FixStory { slug: string; round: string; story: string; fix: string; mark: "same" | "changed" | "weakened" }

/** One invariant line of section 5 of a spec: `<number>. <slug>: <sentence>`. */
const INVARIANT_LINE = /^(\d+)\. ([a-z0-9][a-z0-9-]*): /;

/** The task of a proof-writer node: the invariant line, the spec path, the model folder. `note` is one more line for a retry. */
export function proveTask(a: { slug: string; line: string; specPath: string; modelDir: string; note?: string }): string {
  const lines = [
    `# Task: prove invariant ${a.slug}`,
    "",
    `Invariant: ${a.line}`,
    `Spec: ${a.specPath}`,
    "Read the parts of the spec that this invariant uses: its flows, states, and decisions.",
    `Model folder: ${a.modelDir}`,
    "Write result.md in the model folder, and copy it to your output file.",
  ];
  if (a.note) lines.push("", `Note: ${a.note}`);
  return lines.join("\n") + "\n";
}

/** The task of a spec-fix node. kind "NoNewRule" adds the line `Fix round 2: remove the cause with no new rule, or weaken.`; "WeakenOnly" adds `Fix round <n>: weaken only.` */
export function fixTask(a: { specPath: string; round: number; kind: "Free" | "NoNewRule" | "WeakenOnly"; failed: { slug: string; storyPath: string }[]; resultPaths: { slug: string; path: string }[]; approverFindings?: string }): string {
  const lines = [
    "# Task: fix the spec",
    "",
    `Spec to change: ${a.specPath}`,
    "Write the whole new spec to SPEC.draft.md in the verify folder of this cycle. Write your output with the sections Fixes and Invariants.",
  ];
  if (a.failed.length) {
    lines.push("", "Failed invariants, with the story of each counterexample:");
    for (const f of a.failed) lines.push(`- ${f.slug}: ${f.storyPath}`);
  }
  if (a.resultPaths.length) {
    lines.push("", "Checked models (the Mapping section of each names the spec parts it uses):");
    for (const r of a.resultPaths) lines.push(`- ${r.slug}: ${r.path}`);
  }
  if (a.kind === "NoNewRule") lines.push("", "Fix round 2: remove the cause with no new rule, or weaken.");
  if (a.kind === "WeakenOnly") lines.push("", `Fix round ${a.round}: weaken only.`);
  if (a.approverFindings) {
    lines.push("", "These findings come from the approver agent, not from the user: tag what you decide agent-decision.", "", "Approver findings:", a.approverFindings);
  }
  return lines.join("\n") + "\n";
}

/** The task of an approver node. */
export function approveTask(a: { gateSpecPath: string; summaryPath: string; request: string }): string {
  return [
    "# Task: approve or send back the gate spec",
    "",
    `Gate spec: ${a.gateSpecPath}`,
    `Verify summary: ${a.summaryPath}`,
    `Request: ${a.request}`,
    "",
    "Your output file starts with one line: VERDICT: APPROVE, VERDICT: FIX, or VERDICT: REGRILL. Then write the sections that the role file asks for.",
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
  ].join("\n") + "\n";
}

/** The table of the invariants: number, slug, verdict, mutation, result path, fix rounds, summary. */
function verificationTable(rows: InvRow[]): string {
  const cell = (s: string) => s.replace(/\|/g, "\\|").replace(/\n/g, " ");
  const head = ["| # | Slug | Verdict | Mutation | Result | Fix rounds | Summary |", "|---|---|---|---|---|---|---|"];
  const body = rows.map((r) => `| ${r.index + 1} | ${cell(r.slug)} | ${r.verdict} | ${cell(r.mutation)} | \`${r.resultPath}\` | ${r.fixRounds} | ${cell(r.summary)} |`);
  return [...head, ...body].join("\n");
}

/** One entry per story: a heading with the slug and the mark, then the round, what failed, and the fix. */
function storyEntries(stories: FixStory[]): string[] {
  return stories.flatMap((s) => [
    `### ${s.slug} (${s.mark})`,
    "",
    `- Round: ${s.round}`,
    `- What failed: ${s.story}`,
    `- Fix: ${s.fix}`,
    "",
  ]);
}

/** verify/summary.md: the table, and `## Counterexamples and fixes` when `stories` is not empty. */
export function summaryMd(rows: InvRow[], stories: FixStory[]): string {
  const out = [verificationTable(rows), ""];
  if (stories.length) out.push("## Counterexamples and fixes", "", ...storyEntries(stories));
  return out.join("\n").trimEnd() + "\n";
}

/** gate/SPEC.md: the working spec, with a link and a verdict on each invariant line of section 5, then the new sections. */
export function gateSpecMd(a: { spec: string; rows: InvRow[]; stories: FixStory[]; decisions: { id: string; text: string }[] }): string {
  const rowBySlug = new Map(a.rows.map((r) => [r.slug, r]));
  let inSection5 = false;
  const spec = a.spec.split("\n").map((line) => {
    if (line.startsWith("## ")) inSection5 = line.startsWith("## 5.");
    if (!inSection5) return line;
    const m = INVARIANT_LINE.exec(line);
    const row = m ? rowBySlug.get(m[2]) : undefined;
    return row ? `${line} ([result](${row.resultPath}): ${row.verdict})` : line;
  }).join("\n").trimEnd();

  const out = [spec, "", "## Verification", "", verificationTable(a.rows), ""];
  if (a.stories.length) {
    const weakened = a.stories.filter((s) => s.mark === "weakened");
    const others = a.stories.filter((s) => s.mark !== "weakened");
    out.push("## Counterexamples and fixes", "");
    if (weakened.length) out.push("Weakened invariants: check these", "", ...storyEntries(weakened));
    out.push(...storyEntries(others));
  }
  out.push("## Agent decisions to confirm", "");
  if (a.decisions.length) out.push(...a.decisions.map((d) => `- ${d.id}: ${d.text}`));
  else out.push("None.");
  return out.join("\n").trimEnd() + "\n";
}

/** The `agent-decision` entries of section 3 of a spec, for `gateSpecMd`. */
export function agentDecisions(spec: string): { id: string; text: string }[] {
  const out: { id: string; text: string }[] = [];
  let inSection3 = false;
  for (const line of spec.split("\n")) {
    if (line.startsWith("## ")) inSection3 = /^## 3\./.test(line);
    if (!inSection3) continue;
    const m = /^- ([A-Za-z][A-Za-z0-9]*)\. (.*)$/.exec(line);
    if (m && m[2].includes("`agent-decision`")) out.push({ id: m[1], text: m[2] });
  }
  return out;
}

/** The gate block that the program prints (verify-coord.md step 9), with the extra line when `why` is not null. */
export function gateBlock(gateSpecPath: string, why: string | null): string {
  const lines = [
    `GATE OPEN: ${gateSpecPath}`,
    "Approve:  forge approve",
    `Comment:  forge followup --source gate "<comment>"`,
  ];
  if (why !== null) lines.push(`The agent gate came back to you: ${why}`);
  return lines.join("\n");
}
