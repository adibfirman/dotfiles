import { join } from "node:path";

// The outcome of one verify node, read from its files by fixed rules (design sections 4 and 5). The caller reads
// the files and passes the machine check; this module reads no file and starts no program.

export type Outcome =
  | { kind: "Waiting" } | { kind: "Pass" } | { kind: "Cex" } | { kind: "FixOk" } | { kind: "NeedsGrill" }
  | { kind: "Approved" } | { kind: "SendFix" } | { kind: "Regrill" } | { kind: "Retry" } | { kind: "GiveUp" }
  | { kind: "Broken"; sig: number };

export interface NodeFiles {
  role: "proof-writer" | "spec-fix" | "approver" | "triage";
  output: string | null;        // the text of verify/<node id>.md, or null when the file is missing
  live: boolean;                // the node's terminal still runs
  slug?: string;                // proof-writer: its invariant
  result?: string | null;       // proof-writer: the text of verify/models/<slug>/result.md
  modelDir?: string;            // proof-writer: the absolute path of verify/models/<slug>
  specDraftExists?: boolean;    // spec-fix: verify/SPEC.draft.md exists
  slugsBefore?: string[];       // spec-fix: the slugs of the spec before the fix
}

type Check = (dir: string) => "PASS" | "FAIL" | "ERROR";

/** The signature text of a code (design section 4). `slug` fills codes 1 and 7. */
export function sigText(code: number, slug?: string): string {
  const need = (): string => {
    if (slug === undefined) throw new Error(`signature code ${code} needs a slug`);
    return slug;
  };
  switch (code) {
    case 1: return `counterexample ${need()}`;
    case 2: return "needs tool";
    case 3: return "wrong result for role";
    case 4: return "agent reported failure";
    case 5: return "agent gone";
    case 6: return "missing output parts";
    case 7: return `unverified ${need()}`;
    case 8: return "verdict not confirmed";
    case 9: return "vacuous model";
    case 10: return "invariant deleted";
    default: throw new Error(`unknown signature code ${code}`);
  }
}

/** The last `STATUS:` line of an output: "done", "failed: <reason>", or null when the text has none. */
export function statusOf(text: string): string | null {
  const lines = text.split("\n");
  for (let i = lines.length - 1; i >= 0; i--) {
    const m = /^STATUS:\s*(.*?)\s*$/.exec(lines[i]);
    if (m) return m[1];
  }
  return null;
}

/** The `SUMMARY:` line of an output, or "(no summary)". */
export function summaryOf(text: string): string {
  const lines = text.split("\n");
  for (let i = lines.length - 1; i >= 0; i--) {
    const m = /^SUMMARY:\s*(.*?)\s*$/.exec(lines[i]);
    if (m && m[1] !== "") return m[1];
  }
  return "(no summary)";
}

/** The lines under the first heading that matches, up to the next `## ` heading, or null when no heading matches. */
function section(text: string, heading: RegExp): string[] | null {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => heading.test(l));
  if (start < 0) return null;
  const out: string[] = [];
  for (const l of lines.slice(start + 1)) {
    if (/^## /.test(l)) break;
    out.push(l);
  }
  return out;
}

/** The marks of a spec-fix output: slug to "same" | "changed" | "weakened", from its `## Invariants` section. */
export function fixMarks(text: string): Map<string, "same" | "changed" | "weakened"> {
  const marks = new Map<string, "same" | "changed" | "weakened">();
  for (const l of section(text, /^## Invariants\s*$/) ?? []) {
    const m = /^- ([a-z0-9][a-z0-9-]*): (same|changed|weakened)\b/.exec(l);
    if (m) marks.set(m[1], m[2] as "same" | "changed" | "weakened");
  }
  return marks;
}

/** The invariants of a spec: the numbered lines under the heading that starts with `## 5.`. */
export function specInvariants(spec: string): { slug: string; sentence: string }[] {
  const out: { slug: string; sentence: string }[] = [];
  for (const l of section(spec, /^## 5\./) ?? []) {
    // number, then the slug (bold or code marks around it are skipped), then a note, then `: ` and the sentence
    const m = /^\d+\.\s+[*_`]*([a-z0-9][a-z0-9-]*)(.*)$/.exec(l);
    if (!m) continue;
    const colon = m[2].indexOf(": ");
    if (colon < 0) continue;
    const sentence = m[2].slice(colon + 2).trim();
    if (sentence === "") continue;
    out.push({ slug: m[1], sentence });
  }
  return out;
}

const broken = (sig: number): Outcome => ({ kind: "Broken", sig });

/** The outcome of one node, by design section 4. `check` runs the machine check on a folder. */
export function outcomeOf(f: NodeFiles, check: Check): Outcome {
  if (f.output === null) return f.live ? { kind: "Waiting" } : broken(5);
  const status = statusOf(f.output);
  if (status === null) return f.live ? { kind: "Waiting" } : broken(5);
  if (status.startsWith("failed:")) return failedOutcome(f, status.slice("failed:".length).trim());
  if (status !== "done") return broken(6);
  return doneOutcome(f, f.output, check);
}

function failedOutcome(f: NodeFiles, reason: string): Outcome {
  if (f.role === "spec-fix" && /^needs grill:/.test(reason)) return { kind: "NeedsGrill" };
  if (reason.startsWith("needs ")) return broken(2);
  return broken(4);
}

function doneOutcome(f: NodeFiles, text: string, check: Check): Outcome {
  switch (f.role) {
    case "proof-writer": return proofOutcome(f, check);
    case "spec-fix": return fixOutcome(f, text);
    case "approver": return approverOutcome(text);
    case "triage": return triageOutcome(text);
  }
}

function proofOutcome(f: NodeFiles, check: Check): Outcome {
  const result = f.result ?? null;
  if (result === null || f.modelDir === undefined) return broken(6);
  const verdict = /^VERDICT:\s*(PASS|COUNTEREXAMPLE|UNVERIFIED)\s*$/m.exec(result)?.[1];
  const mutation = /^MUTATION:\s*(caught|not caught|n\/a)\s*$/m.exec(result)?.[1];
  if (!verdict || !mutation) return broken(6);
  if (verdict === "UNVERIFIED") return broken(7);
  if (verdict === "PASS") {
    if (mutation === "not caught") return broken(9);
    if (check(f.modelDir) !== "PASS") return broken(8);
    if (check(join(f.modelDir, "mutant")) !== "PASS") return broken(8);
    return { kind: "Pass" };
  }
  // COUNTEREXAMPLE
  if (section(result, /^## Use case\s*$/) === null) return broken(6);
  if (check(join(f.modelDir, "cex")) !== "PASS") return broken(8);
  return { kind: "Cex" };
}

function fixOutcome(f: NodeFiles, text: string): Outcome {
  if (f.specDraftExists !== true) return broken(6);
  if (section(text, /^## Fixes\s*$/) === null || section(text, /^## Invariants\s*$/) === null) return broken(6);
  const marks = fixMarks(text);
  for (const slug of f.slugsBefore ?? []) {
    if (!marks.has(slug)) return broken(10);
  }
  return { kind: "FixOk" };
}

function approverOutcome(text: string): Outcome {
  const first = text.split("\n")[0] ?? "";
  const verdict = /^VERDICT:\s*(APPROVE|FIX|REGRILL)\s*$/.exec(first)?.[1];
  if (!verdict) return broken(6);
  if (section(text, /^## Reason\s*$/) === null || section(text, /^## Findings\s*$/) === null) return broken(6);
  if (verdict === "APPROVE") return { kind: "Approved" };
  if (verdict === "FIX") return { kind: "SendFix" };
  return { kind: "Regrill" };
}

function triageOutcome(text: string): Outcome {
  for (const l of text.split("\n")) {
    if (/^RETRY:/.test(l)) return { kind: "Retry" };
    if (/^BLOCK:/.test(l)) return { kind: "GiveUp" };
  }
  return broken(6);
}
