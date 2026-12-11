import { test } from "node:test";
import assert from "node:assert/strict";
import { hardBreaks, isMarkdown, fenced, outputOverlay } from "../graph.js";

const questions = () => {
  const kinds = ["fact", "choice"];
  const lines = [];
  for (let i = 1; i <= 15; i++) lines.push(`Q${i} [${kinds[i % 2]}]: ${String.fromCharCode(96 + i)}`);
  return lines.join("\n");
};

test("R41: Q1 to Q15 lines each end with two spaces", () => {
  const out = hardBreaks(questions());
  const lines = out.split("\n");
  assert.equal(lines.length, 15);
  for (let i = 0; i < 14; i++) assert.ok(lines[i].endsWith("  "), `line ${i + 1}`);
  assert.equal(lines[14], "Q15 [choice]: o");
});

test("R40: a plain paragraph line outside a fence gets a hard break", () => {
  assert.equal(hardBreaks("a\nb"), "a  \nb");
});

test("R42: a blank line stays and adds nothing", () => {
  assert.equal(hardBreaks("a\n\nb"), "a\n\nb");
});

test("R43: a heading line is unchanged", () => {
  assert.equal(hardBreaks("# T\nbody\nx"), "# T\nbody  \nx");
});

test("R44: list items are unchanged in structure", () => {
  assert.equal(hardBreaks("- a\n- b\n1. c"), "- a  \n- b  \n1. c");
});

test("R45/R46: bold and link text stay as they are", () => {
  assert.equal(hardBreaks("**b** and [t](u)\nnext"), "**b** and [t](u)  \nnext");
});

test("R47: table rows are unchanged", () => {
  const t = "| a | b |\n| - | - |\n| 1 | 2 |";
  assert.equal(hardBreaks(t), t);
});

test("R48: fenced lines are unchanged", () => {
  for (const f of ["```", "~~~"]) {
    assert.equal(hardBreaks(`x\n${f}\nl1\nl2\n\nl3\n${f}\ny`), `x  \n${f}\nl1\nl2\n\nl3\n${f}\ny`);
  }
  assert.equal(hardBreaks("x\n````\n```\nl1\nl2\n````\ny"), "x  \n````\n```\nl1\nl2\n````\ny");
  assert.equal(hardBreaks("x\n```\na\nb\nc"), "x  \n```\na\nb\nc");
});

test("R49: CRLF equals LF", () => {
  const out = hardBreaks("a\r\nb\r\n\r\nc");
  assert.equal(out, hardBreaks("a\nb\n\nc"));
  assert.ok(!out.includes("\r"));
});

test("R50: a file that is not .md stays one code block", () => {
  assert.equal(isMarkdown("/r/out.txt"), false);
  assert.equal(fenced("a\nb"), "```\na\nb\n```");
});

test("a line that ends in two spaces or a backslash is not changed twice", () => {
  assert.equal(hardBreaks("a  \nb"), "a  \nb");
  assert.equal(hardBreaks("a\\\nb"), "a\\\nb");
});

test("idempotent: hardBreaks(hardBreaks(x)) equals hardBreaks(x)", () => {
  const x = questions();
  assert.equal(hardBreaks(hardBreaks(x)), hardBreaks(x));
});

test("a finished node's output opens as a modal dialog, so it shows on top of the run window", () => {
  const spec = outputOverlay({ id: "code-1", title: "Code", output: "/r/out.md" });
  assert.equal(spec.kind, "dialog");
  assert.equal(spec.modal, true);
  assert.deepEqual(spec.layout.children[0].content, { mod: "forge-window", props: { part: "output", file: "/r/out.md", title: "Code" } });
  assert.equal(outputOverlay({ id: "code-1", output: "/r/o" }).layout.children[0].content.props.title, "code-1");
});
