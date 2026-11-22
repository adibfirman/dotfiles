import { join } from "node:path";

// The outcome of one node, read from its files by fixed rules (design sections 4 and 6). The caller reads the files,
// passes their text in, and passes the machine checks in as functions. This module reads no file and starts no program.

export type Outcome =
  | { kind: "Waiting" } | { kind: "Pass" } | { kind: "More" } | { kind: "Cex" } | { kind: "Fault" }
  | { kind: "Retry" } | { kind: "GiveUp" } | { kind: "Broken"; sig: number; detail?: string };

/** The machine checks the caller gives. */
export interface Checks {
  /** The Bend proof verdict of a folder. */
  check(dir: string): "PASS" | "FAIL" | "ERROR";
  /** `ok` is true when Bend accepts the LAWS.bend in a folder. `out` is Bend's output. */
  lawCheck(dir: string): { ok: boolean; out: string };
  /** The number of lines of a file, or null when it does not exist. The path is as the reference gives it. */
  fileLines(path: string): number | null;
  /** true when the hash is a commit of a code worktree. */
  isCommit(hash: string): boolean;
  /** The sha256 of a file, or null when it does not exist. */
  sha(path: string): string | null;
}

interface Base {
  output: string | null; // the text of the node's output file; null when it is missing or older than the last start
  live: boolean;         // the node's terminal still runs
  idle?: boolean;        // the node's agent is idle: its turn ended and it waits at the prompt
}

/** One input type per role, with the texts and paths that role's judge rules need. */
export type NodeInput =
  | (Base & { role: "grill"; roundText: string | null; specText: string | null; last: boolean })
  | (Base & { role: "find-proof"; roundText: string | null })
  | (Base & { role: "law-generate"; lawsMd: string | null; specText: string | null; modelExists: boolean; lawsRoot: string; lawFiles: string[]; slugsBefore: string[] })
  | (Base & { role: "law-proof"; dir: string; modelPath: string; lawsPath: string; stored: { model: string; laws: string }; result: string | null })
  | (Base & { role: "brief"; planText: string | null; briefIds: string[] })
  | (Base & { role: "implement" })
  | (Base & { role: "check"; lawSlugs: string[] })
  | (Base & { role: "commit" })
  | (Base & { role: "triage"; setup: boolean });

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
    case 11: return "law changed";
    case 12: return "missing reference";
    case 13: return "bend rejects laws";
    case 14: return "no law";
    case 15: return "bad plan";
    case 16: return "commit not found";
    default: throw new Error(`unknown signature code ${code}`);
  }
}

// ---- tolerant reading: marks, list dashes, and headings ----

/** Removes the bold and code marks at the ends of a value, then a final period and the spaces around it. */
function clean(v: string): string {
  return v.replace(/^[*_`\s]+/, "").replace(/[*_`\s]+$/, "").replace(/\.$/, "").trim();
}

/** The value of a `LABEL: value` line. A list dash, bold or code marks, and a final period are allowed. Null when the line is not that label. */
export function labelled(line: string, label: string): string | null {
  const m = new RegExp(`^(?:[-*+]\\s+)?[*_\`]*${label}:[*_\`]*\\s*(.*)$`).exec(line.trim());
  if (!m) return null;
  return clean(m[1]);
}

/** The first line of a text that is not empty, trimmed. */
function firstNonEmpty(text: string): string {
  return (text.split("\n").find((l) => l.trim() !== "") ?? "").trim();
}

/** The words of a heading: the `#` marks and the bold or code marks go, and a note after ` — ` or ` - ` is cut. Null when the line is not a heading of level 2 or below. */
function headingTitle(line: string): string | null {
  const h = /^#{2,6}\s+(.*)$/.exec(line.trim());
  if (!h) return null;
  return h[1].replace(/[*_`]/g, "").split(/\s+[—–-]\s+/)[0].trim();
}

/** The last `STATUS:` value of an output: "done", "failed: <reason>", or null when the text has none. */
export function statusOf(text: string): string | null {
  const lines = text.split("\n");
  for (let i = lines.length - 1; i >= 0; i--) {
    const v = labelled(lines[i], "STATUS");
    if (v !== null) return v;
  }
  return null;
}

/** The `SUMMARY:` line of an output, or "(no summary)". */
export function summaryOf(text: string): string {
  const lines = text.split("\n");
  for (let i = lines.length - 1; i >= 0; i--) {
    const v = labelled(lines[i], "SUMMARY");
    if (v !== null && v !== "") return v;
  }
  return "(no summary)";
}

/** A line with the bold and code marks removed and the ends trimmed. */
function plain(line: string): string {
  return line.replace(/[*`]/g, "").trim();
}

/** The lines under the first heading whose title matches, up to the next heading of level 2 or below, or null when no heading matches. */
function section(text: string, title: RegExp): string[] | null {
  const lines = text.split("\n");
  const start = lines.findIndex((l) => {
    const t = headingTitle(l);
    return t !== null && title.test(t);
  });
  if (start < 0) return null;
  const out: string[] = [];
  for (const l of lines.slice(start + 1)) {
    if (headingTitle(l) !== null) break;
    out.push(l);
  }
  return out;
}

export interface Invariant {
  slug: string;
  sentence: string;
  decision: string | null; // the text of the `decision:` line under the invariant, e.g. "D1", or null
}

/**
 * The invariants of laws.md: the numbered lines under `## Invariants`, each `<number>. <slug>: <sentence>`,
 * with an optional `decision: <text>` line after it.
 */
export function specInvariants(laws: string): Invariant[] {
  const out: Invariant[] = [];
  for (const raw of section(laws, /^Invariants$/i) ?? []) {
    const l = plain(raw);
    // number, then the slug, then an optional note, then `: ` and the sentence
    const m = /^\d+\.\s+([a-z0-9][a-z0-9-]*)(.*)$/.exec(l);
    if (m) {
      const colon = m[2].indexOf(": ");
      if (colon < 0) continue;
      const sentence = m[2].slice(colon + 2).trim();
      if (sentence === "") continue;
      out.push({ slug: m[1], sentence, decision: null });
      continue;
    }
    const last = out[out.length - 1];
    if (last === undefined || last.decision !== null) continue;
    const d = labelled(raw, "decision");
    if (d) last.decision = d;
  }
  return out;
}

export interface RoundQuestion {
  n: number;
  kind: "fact" | "choice";
  text: string;
  decision: string | null; // from a `DECISION:` line under the question (mode auto)
  reason: string | null;   // from a `REASON:` line under the question (mode auto)
}

/** The questions of a round file: one `Q<n> [fact|choice]: <text>` line each, with its DECISION and REASON lines. */
export function roundQuestions(text: string): RoundQuestion[] {
  const out: RoundQuestion[] = [];
  for (const raw of text.split("\n")) {
    const q = /^(?:[-*+]\s+)?[*_`]*Q(\d+)\s*\[(fact|choice)\][*_`]*:[*_`]*\s*(.*?)[*_`\s]*$/.exec(raw.trim());
    if (q && q[3] !== "") {
      out.push({ n: Number(q[1]), kind: q[2] as "fact" | "choice", text: q[3], decision: null, reason: null });
      continue;
    }
    const last = out[out.length - 1];
    if (last === undefined) continue;
    const d = labelled(raw, "DECISION");
    if (d) last.decision = d;
    const r = labelled(raw, "REASON");
    if (r) last.reason = r;
  }
  return out;
}

export interface Answer {
  n: number;
  answer: string | null;
  refs: string[];
}

/** The answers of a find-proof output: one `## Q<n>` section each, with an ANSWER line and REF lines. */
export function findAnswers(text: string): Answer[] {
  const out: Answer[] = [];
  let cur: Answer | null = null;
  for (const raw of text.split("\n")) {
    const t = headingTitle(raw);
    if (t !== null) {
      const head = /^Q(\d+)$/.exec(t);
      if (head) {
        cur = { n: Number(head[1]), answer: null, refs: [] };
        out.push(cur);
      } else {
        cur = null;
      }
      continue;
    }
    if (cur === null) continue;
    const a = labelled(raw, "ANSWER");
    if (a) cur.answer = a;
    const r = labelled(raw, "REF");
    if (r) cur.refs.push(r);
  }
  return out;
}

export interface SpecDecision {
  id: string;
  sentence: string;
  ref: string | null;         // from a `REF:` line under the decision
  agentReason: string | null; // from an `AGENT-DECISION:` line under the decision
}

/**
 * The decisions of a spec: the `D<n>: <sentence>` lines under `## 2.`, with their REF or AGENT-DECISION lines.
 * The id may be bold or code-marked, the line may start with a list dash, and the id may be followed by a colon,
 * a dash (`-`, `–`, or `—`), or a period.
 */
export function specDecisions(text: string): SpecDecision[] {
  const out: SpecDecision[] = [];
  for (const raw of section(text, /^2\./) ?? []) {
    const d = /^(?:[-*+]\s+)?[*_`]*(D\d+)[*_`]*(?::|\s+[-–—]|\.)[*_`]*\s*(.*?)[*_`\s]*$/.exec(raw.trim());
    if (d && d[2] !== "") {
      out.push({ id: d[1], sentence: d[2], ref: null, agentReason: null });
      continue;
    }
    const last = out[out.length - 1];
    if (last === undefined) continue;
    const r = labelled(raw, "REF");
    if (r && last.ref === null) last.ref = r;
    const a = labelled(raw, "AGENT-DECISION");
    if (a && last.agentReason === null) last.agentReason = a;
  }
  return out;
}

export interface LawMark {
  mark: "new" | "same" | "changed" | "weakened";
  reason: string;
}

/** The marks of a law-generate output: slug to its mark and reason, from `- <slug>: <mark>: <reason>` under `## Invariants`. */
export function lawMarks(text: string): Map<string, LawMark> {
  const marks = new Map<string, LawMark>();
  for (const raw of section(text, /^Invariants$/i) ?? []) {
    const m = /^- ([a-z0-9][a-z0-9-]*):\s*(new|same|changed|weakened)\b:?\s*(.*\S)?\s*$/.exec(plain(raw));
    if (m) marks.set(m[1], { mark: m[2] as LawMark["mark"], reason: m[3] ?? "" });
  }
  return marks;
}

/** The slugs of laws.md, in order (see `specInvariants`). */
export function invariantSlugs(lawsMd: string): string[] {
  return specInvariants(lawsMd).map((i) => i.slug);
}

export interface DecisionLine {
  id: string;
  slugs: string[];      // the laws of the decision, from `D<k>: <slug>[, <slug>]`
  noLaw: string | null; // the reason, from `D<k>: no law: <reason>`; null when the line names laws
}

/**
 * The lines under `## Decisions` of laws.md: `D<k>: <slug>[, <slug>]` or `D<k>: no law: <reason>`. The words `no law`
 * may be written `no-law`, in any case, and with bold or code marks around them.
 */
export function decisionLines(laws: string): DecisionLine[] {
  const out: DecisionLine[] = [];
  for (const raw of section(laws, /^Decisions$/i) ?? []) {
    const m = /^(?:[-*+]\s+)?[*_`]*(D\d+)[*_`]*:[*_`]*\s*(.*?)[*_`\s]*$/.exec(raw.trim());
    if (!m) continue;
    const nl = /^[*_`]*no[ -]law(?![a-z])[*_`]*:?[*_`]*\s*(.*)$/i.exec(m[2]);
    if (nl) out.push({ id: m[1], slugs: [], noLaw: nl[1].trim() });
    else out.push({ id: m[1], slugs: list(m[2]), noLaw: null });
  }
  return out;
}

/**
 * The lines under the heading `Steps for you`. A trailing colon or a note in brackets on the heading is ignored.
 * A `SUMMARY:` or `STATUS:` line, in any form `labelled` reads, is dropped; the step lines around it are kept.
 */
function stepSection(text: string): string[] | null {
  const lines = section(text, /^Steps for you\s*(?:\[[^\]]*\])?\s*:?$/i);
  if (lines === null) return null;
  return lines.filter((l) => labelled(l, "SUMMARY") === null && labelled(l, "STATUS") === null);
}

/** The key of a step: no list dash, no bold, italic or code marks, one space between words, no trailing period, lower case. */
const stepKey = (s: string): string =>
  s.replace(/^[-*+]\s+/, "").replace(/[*_`]/g, "").replace(/\s+/g, " ").trim().replace(/\.+$/, "").trim().replace(/^[-*+–—]+$/, "").toLowerCase();

/** A line that says there is no step: `none`, `n/a`, or either one followed by a note. Takes a step key. */
const NO_STEP = /^(?:none|n\/a)(?![a-z])/;

/**
 * The lines under `## Steps for you` of an output: each step without its list dash. A no-step line is skipped. Two
 * steps with the same key (stepKey) are one step, and the first one stays.
 */
export function stepsOf(text: string): string[] {
  const seen = new Map<string, string>();
  for (const raw of stepSection(text) ?? []) {
    const s = raw.trim().replace(/^[-*+]\s+/, "").trim();
    const key = stepKey(s);
    if (key === "" || NO_STEP.test(key)) continue;
    if (!seen.has(key)) seen.set(key, s);
  }
  return [...seen.values()];
}

/**
 * The text under `## Steps for you` when no step could be read from it: its lines that are neither a step nor a
 * no-step line, shown as they are. Null when a step was read, or when the section has no such line.
 */
export function unreadableStepsOf(text: string): string | null {
  if (stepsOf(text).length > 0) return null;
  const lines = (stepSection(text) ?? []).map((l) => l.trim()).filter((l) => l !== "" && !NO_STEP.test(stepKey(l)));
  return lines.length > 0 ? lines.join("\n") : null;
}

/** The steps of several outputs, in order, with each repeated step kept once (stepKey). */
export function collectSteps(texts: string[]): string[] {
  const seen = new Map<string, string>();
  for (const s of texts.flatMap((t) => stepsOf(t))) {
    const key = stepKey(s);
    if (!seen.has(key)) seen.set(key, s);
  }
  return [...seen.values()];
}

export interface PlanLine {
  id: string;
  wave: number;
  files: string[];
  laws: string[];
}

function list(s: string): string[] {
  return s.split(",").map((x) => x.trim()).filter((x) => x !== "");
}

/** A slug with its bracket note removed: `no-loss (weakened)` gives `no-loss`. */
function stripNote(s: string): string {
  return s.replace(/\s*[(\[].*$/, "").trim();
}

/** The lines of plan.md: `- <id> | wave <n> | files: <a>, <b> | laws: <slug>, <slug>`. Null when a `- ` line does not parse. */
export function planLines(text: string): PlanLine[] | null {
  const out: PlanLine[] = [];
  for (const raw of text.split("\n")) {
    const l = plain(raw);
    if (!/^-\s/.test(l)) continue;
    const m = /^-\s+([0-9a-z][0-9a-z_-]*)\s*\|\s*wave\s+(\d+)\s*\|\s*files:\s*([^|]*)\|\s*laws:\s*(.*)$/.exec(l);
    if (!m) return null;
    out.push({ id: m[1], wave: Number(m[2]), files: list(m[3]), laws: list(m[4]).map(stripNote) });
  }
  return out;
}

export interface LawLine {
  slug: string;
  path: string;
  line: number;
  holds: boolean;
}

/** The lines under `## Laws` of a check output: `- <slug> | <path>:<line> | holds|broken`. */
export function checkLaws(text: string): LawLine[] {
  const out: LawLine[] = [];
  for (const raw of section(text, /^Laws$/i) ?? []) {
    const m = /^-\s+([a-z0-9][a-z0-9-]*)\s*\|\s*(.+):(\d+)\s*\|\s*(holds|broken)\s*$/.exec(plain(raw));
    if (m) out.push({ slug: m[1], path: m[2].trim(), line: Number(m[3]), holds: m[4] === "holds" });
  }
  return out;
}

export type RefKind =
  | { kind: "file"; path: string; line: number }
  | { kind: "commit"; hash: string }
  | { kind: "url" } | { kind: "none" } | { kind: "refs" } | { kind: "other" };

/**
 * The form of one reference: `<path>:<line>`, `commit <hash>`, an https URL, `none: ...`, `refs/...`, or other.
 * A file reference may carry a range (`path:10-20`) or a note (`path:42 (note)`); the first line is used.
 */
export function refKind(ref: string): RefKind {
  const r = ref.trim();
  const commit = /^commit\s+([0-9a-f]{7,40})$/.exec(r);
  if (commit) return { kind: "commit", hash: commit[1] };
  if (/^https:\/\//.test(r)) return { kind: "url" };
  if (/^none:/.test(r)) return { kind: "none" };
  if (/^refs\//.test(r)) return { kind: "refs" };
  const file = /^(.+?):(\d+)(?:-\d+)?(?:\s*\(.*\))?$/.exec(r);
  if (file) return { kind: "file", path: file[1], line: Number(file[2]) };
  return { kind: "other" };
}

const broken = (sig: number, detail: string): Outcome => ({ kind: "Broken", sig, detail });

/** The outcome of one node, by design section 6. Every Broken outcome carries a detail. */
export function outcomeOf(input: NodeInput, checks: Checks): Outcome {
  const { output } = input;
  const status = output === null ? null : statusOf(output);
  if (output !== null && status !== null) {
    if (status.startsWith("failed:")) return failedOutcome(status.slice("failed:".length).trim());
    if (status !== "done") return broken(6, `STATUS must be done or failed: <reason>, got: ${status}`);
    return doneOutcome(input, output, checks);
  }
  // A law-proof agent answers in result.md. Once its verdict is there and it is idle or gone, the node is judged.
  if (input.role === "law-proof" && proofAnswered(input)) return lawProofOutcome(input, checks);
  if (output === null) return input.live ? { kind: "Waiting" } : broken(5, "the output file is missing and the terminal is gone");
  return input.live ? { kind: "Waiting" } : broken(6, "there is no STATUS line and the terminal is gone");
}

/** True when a law-proof node has a fresh result with a VERDICT line, and its agent is idle or gone. */
function proofAnswered(input: Extract<NodeInput, { role: "law-proof" }>): boolean {
  if (input.result === null || verdictOf(input.result, "VERDICT", PROOF_VERDICTS) === null) return false;
  return !input.live || input.idle === true;
}

const PROOF_VERDICTS = ["PASS", "COUNTEREXAMPLE", "UNVERIFIED"];

/** The summary of a law-proof answer: its SUMMARY line, else one built from the slug, the verdict, and the mutant. */
export function proofSummary(result: string, slug: string): string {
  const s = summaryOf(result);
  if (s !== "(no summary)") return s;
  const verdict = verdictOf(result, "VERDICT", PROOF_VERDICTS) ?? "no verdict";
  const mutation = verdictOf(result, "MUTATION", ["caught", "not caught", "n/a"]);
  if (mutation === null || mutation === "n/a") return `${slug}: ${verdict}`;
  return `${slug}: ${verdict}, mutant ${mutation}`;
}

function failedOutcome(reason: string): Outcome {
  const detail = reason === "" ? "the agent gave no reason" : reason;
  if (reason.startsWith("needs ")) return broken(2, detail);
  return broken(4, detail);
}

function doneOutcome(input: NodeInput, text: string, checks: Checks): Outcome {
  switch (input.role) {
    case "grill": return grillOutcome(input, text);
    case "find-proof": return findOutcome(input, text, checks);
    case "law-generate": return lawGenOutcome(input, text, checks);
    case "law-proof": return lawProofOutcome(input, checks);
    case "brief": return briefOutcome(input);
    case "implement": return { kind: "Pass" };
    case "check": return checkOutcome(input, text, checks);
    case "commit": return commitOutcome(text, checks);
    case "triage": return triageOutcome(text, input.setup);
  }
}

/**
 * The first problem of the recap, or null. A problem is a missing section, no decision line, or a decision with
 * neither a REF nor an AGENT-DECISION line.
 */
export function recapProblem(spec: string): string | null {
  const names: [RegExp, string][] = [[/^1\./, "1. Goal"], [/^2\./, "2. Decisions"], [/^3\./, "3. Out of scope"]];
  for (const [re, name] of names) {
    if (section(spec, re) === null) return `SPEC.md has no section "${name}"`;
  }
  const decisions = specDecisions(spec);
  if (decisions.length === 0) return "the spec has no decision line of the form D<n>: <sentence>";
  for (const d of decisions) {
    if (d.ref === null && d.agentReason === null) return `decision ${d.id} has no REF or AGENT-DECISION line`;
  }
  return null;
}

function grillOutcome(input: Extract<NodeInput, { role: "grill" }>, text: string): Outcome {
  const next = labelled(firstNonEmpty(text), "NEXT");
  if (next === "questions") {
    if (input.last) return broken(6, "the last round must write the recap");
    if (input.roundText === null) return broken(6, "the round file is missing");
    if (roundQuestions(input.roundText).length === 0) return broken(6, "the round file has no question line");
    return { kind: "More" };
  }
  if (next === "recap") {
    if (input.specText === null) return broken(6, "SPEC.md is missing");
    const problem = recapProblem(input.specText);
    if (problem !== null) return broken(6, problem);
    return { kind: "Pass" };
  }
  return broken(6, "the first line must be NEXT: questions or NEXT: recap");
}

function findOutcome(input: Extract<NodeInput, { role: "find-proof" }>, text: string, checks: Checks): Outcome {
  if (input.roundText === null) return broken(12, "the round file is missing");
  const factNumbers = roundQuestions(input.roundText)
    .filter((q) => q.kind === "fact")
    .map((q) => q.n);
  const answers = findAnswers(text);
  for (const n of factNumbers) {
    const a = answers.find((x) => x.n === n);
    if (a === undefined || a.answer === null || a.refs.length === 0) return broken(12, `Q${n} has no ANSWER or no REF`);
  }
  for (const a of answers) {
    for (const ref of a.refs) {
      const r = refKind(ref);
      if (r.kind === "file") {
        const lines = checks.fileLines(r.path);
        if (lines === null) return broken(12, `REF ${ref}: the file does not exist`);
        if (lines < r.line) return broken(12, `REF ${ref}: the file has ${lines} lines`);
      }
      if (r.kind === "commit" && !checks.isCommit(r.hash)) return broken(12, `REF ${ref}: not a commit of a code worktree`);
    }
  }
  return { kind: "Pass" };
}

function lawGenOutcome(input: Extract<NodeInput, { role: "law-generate" }>, text: string, checks: Checks): Outcome {
  const lawsMd = input.lawsMd ?? "";
  const slugs = invariantSlugs(lawsMd);
  if (slugs.length < 1) return broken(14, "laws.md has no invariant, it needs at least 1");
  for (const slug of input.slugsBefore) {
    if (!slugs.includes(slug)) return broken(10, `the law ${slug} from before this round is missing from laws.md`);
  }
  if (input.specText === null) return broken(6, "grill/SPEC.md is missing");
  const decisionIds = specDecisions(input.specText).map((d) => d.id);
  for (const inv of specInvariants(lawsMd)) {
    const ids = list(inv.decision ?? "");
    if (ids.length === 0) return broken(3, `invariant ${inv.slug} names no decision`);
    for (const id of ids) {
      if (!decisionIds.includes(id)) return broken(3, `invariant ${inv.slug} names ${id}, which the spec does not have`);
    }
  }
  const lines = decisionLines(lawsMd);
  const invariants = specInvariants(lawsMd);
  for (const line of lines) {
    if (line.noLaw === "") return broken(6, `decision ${line.id}: the no law line has no reason`);
  }
  for (const line of lines) {
    for (const slug of line.slugs) {
      if (!slugs.includes(slug)) return broken(6, `## Decisions: ${line.id} names ${slug}, which is no invariant`);
      const inv = invariants.find((i) => i.slug === slug);
      if (inv !== undefined && !list(inv.decision ?? "").includes(line.id)) {
        return broken(6, `## Decisions: ${line.id} names ${slug}, but the decision: line of ${slug} does not name ${line.id}`);
      }
    }
  }
  for (const inv of invariants) {
    for (const id of list(inv.decision ?? "")) {
      const line = lines.find((l) => l.id === id);
      if (line !== undefined && !line.slugs.includes(inv.slug)) {
        return broken(6, `## Decisions: ${id} does not name ${inv.slug}, but the decision: line of ${inv.slug} names ${id}`);
      }
    }
  }
  for (const id of decisionIds) {
    const line = lines.find((l) => l.id === id);
    if (line === undefined) return broken(6, `decision ${id} has no line in ## Decisions`);
    if (line.noLaw !== null) {
      if (line.noLaw === "") return broken(6, `decision ${id}: the no law line has no reason`);
    } else if (line.slugs.length === 0) {
      return broken(6, `decision ${id} names no law and has no no law reason`);
    }
  }
  const marks = lawMarks(text);
  if (!input.modelExists) return broken(6, "verify/model/MODEL.bend is missing");
  for (const slug of slugs) {
    if (!marks.has(slug)) return broken(6, `## Invariants has no mark for ${slug}`);
    if (!input.lawFiles.includes(slug)) return broken(6, `laws/${slug}/LAWS.bend is missing`);
  }
  for (const slug of slugs) {
    const r = checks.lawCheck(join(input.lawsRoot, slug));
    if (!r.ok) return broken(13, `Bend rejects laws/${slug}/LAWS.bend: ${tail(r.out)}`);
  }
  return { kind: "Pass" };
}

/** The last five non-empty lines of a text, joined with ` | `. */
function tail(out: string): string {
  const lines = out.split("\n").map((l) => l.trim()).filter((l) => l !== "");
  return lines.slice(-5).join(" | ") || "(no output)";
}

function lawProofOutcome(input: Extract<NodeInput, { role: "law-proof" }>, checks: Checks): Outcome {
  if (checks.sha(input.modelPath) !== input.stored.model) return broken(11, "MODEL.bend changed after the law-generate round");
  if (checks.sha(input.lawsPath) !== input.stored.laws) return broken(11, "LAWS.bend changed after the law-generate round");
  return proofOutcome(input.result, input.dir, input.modelPath, checks);
}

/** The first line with the label and one of the values, or null. */
function verdictOf(text: string, label: string, values: string[]): string | null {
  for (const raw of text.split("\n")) {
    const v = labelled(raw, label);
    if (v !== null && values.includes(v)) return v;
  }
  return null;
}

/**
 * The proof rules of the law-proof node (signature codes 6, 7, 8, 9, and the Cex and Pass outcomes). A file that is
 * missing is a Broken outcome, never an error: each existence check uses the sha, which is null for a missing file.
 */
function proofOutcome(result: string | null, dir: string, modelPath: string, checks: Checks): Outcome {
  if (result === null) return broken(6, "result.md is missing");
  const verdict = verdictOf(result, "VERDICT", ["PASS", "COUNTEREXAMPLE", "UNVERIFIED"]);
  const mutation = verdictOf(result, "MUTATION", ["caught", "not caught", "n/a"]);
  if (!verdict || !mutation) return broken(6, "result.md has no VERDICT or no MUTATION line");
  if (verdict === "UNVERIFIED") return broken(7, "Bend could not verify the law");
  if (verdict === "PASS") {
    if (mutation === "not caught") return broken(9, "the mutant was not caught, so the model is vacuous");
    if (mutation !== "caught") return broken(9, "a PASS needs MUTATION: caught");
    const mutantModel = checks.sha(join(dir, "mutant", "MODEL.bend"));
    if (mutantModel !== null && mutantModel === checks.sha(modelPath)) return broken(9, "the mutant model equals the model");
    if (checks.sha(join(dir, "PROOF.bend")) === null) return broken(8, "PROOF.bend is missing");
    if (checks.sha(join(dir, "mutant", "PROOF.bend")) === null) return broken(9, "mutant/ has no PROOF.bend");
    if (checks.check(dir) !== "PASS") return broken(8, "Bend does not confirm the PASS verdict for PROOF.bend");
    if (checks.check(join(dir, "mutant")) !== "PASS") return broken(8, "Bend does not confirm the PASS verdict for mutant/");
    return { kind: "Pass" };
  }
  // COUNTEREXAMPLE
  if (section(result, /^Use case$/i) === null) return broken(6, "result.md has no ## Use case section");
  if (checks.sha(join(dir, "cex", "PROOF.bend")) === null) return broken(8, "cex/ has no PROOF.bend");
  if (checks.check(join(dir, "cex")) !== "PASS") return broken(8, "Bend does not confirm the counterexample in cex/");
  return { kind: "Cex" };
}

function briefOutcome(input: Extract<NodeInput, { role: "brief" }>): Outcome {
  if (input.planText === null) return broken(15, "plan.md is missing");
  const plan = planLines(input.planText);
  if (plan === null) return broken(15, "a line of plan.md does not parse");
  if (plan.length === 0) return broken(15, "plan.md has no plan line");
  const ids = new Set(input.briefIds);
  const filesByWave = new Map<number, Set<string>>();
  for (const p of plan) {
    if (!ids.has(p.id)) return broken(15, `plan line ${p.id} has no brief file`);
    const files = new Set(p.files);
    if (files.size > 2) return broken(15, `brief ${p.id} has more than 2 files`);
    const taken = filesByWave.get(p.wave) ?? new Set<string>();
    for (const f of files) {
      if (taken.has(f)) return broken(15, `wave ${p.wave}: the file ${f} is in two briefs`);
      taken.add(f);
    }
    filesByWave.set(p.wave, taken);
  }
  return { kind: "Pass" };
}

function checkOutcome(input: Extract<NodeInput, { role: "check" }>, text: string, checks: Checks): Outcome {
  if (input.lawSlugs.length === 0) return broken(6, "the cycle has no law");
  const verdict = verdictOf(firstNonEmpty(text), "VERDICT", ["PASS", "FAULT"]);
  if (verdict === null) return broken(6, "the first line is not VERDICT: PASS or VERDICT: FAULT");
  for (const [re, name] of [[/^Laws$/i, "Laws"], [/^Review$/i, "Review"], [/^Tests$/i, "Tests"]] as const) {
    if (section(text, re) === null) return broken(6, `the output has no ## ${name} section`);
  }
  const lines = checkLaws(text);
  for (const slug of input.lawSlugs) {
    if (!lines.some((l) => l.slug === slug)) return broken(6, `## Laws has no line for ${slug}`);
  }
  for (const l of lines) {
    const count = checks.fileLines(l.path);
    if (count === null) return broken(6, `REF ${l.path}:${l.line}: the file does not exist`);
    if (count < l.line) return broken(6, `REF ${l.path}:${l.line}: the file has ${count} lines`);
  }
  if (verdict === "PASS") return { kind: "Pass" };
  if (section(text, /^Faults$/i) === null) return broken(6, "VERDICT: FAULT has no ## Faults section");
  return { kind: "Fault" };
}

function commitOutcome(text: string, checks: Checks): Outcome {
  if (text.includes("nothing to commit")) return { kind: "Pass" };
  const body = section(text, /^Commit$/i);
  if (body === null) return broken(16, "the output has no ## Commit section");
  for (const raw of body) {
    for (const m of plain(raw).matchAll(/\b([0-9a-f]{7,40})\b/g)) {
      if (checks.isCommit(m[1])) return { kind: "Pass" };
    }
  }
  return broken(16, "## Commit names no commit of a code worktree");
}

function triageOutcome(text: string, setup: boolean): Outcome {
  const lines = text.split("\n");
  const retry = lines.some((l) => labelled(l, "RETRY") !== null);
  const needed = setup ? "Command" : "Task";
  if (retry && section(text, new RegExp(`^${needed}$`, "i")) !== null) return { kind: "Retry" };
  if (lines.some((l) => labelled(l, "BLOCK") !== null)) return { kind: "GiveUp" };
  return broken(3, retry ? `RETRY has no ## ${needed} section` : "the output has neither RETRY nor BLOCK");
}
