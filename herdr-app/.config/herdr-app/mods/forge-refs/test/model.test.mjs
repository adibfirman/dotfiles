import { test } from "node:test";
import assert from "node:assert/strict";
import { addLines, cutNote, firstNew, newRefs, parseRefs, refAction, refPath, sizeLabel, splitLines } from "../model.js";

const ref = (over = {}) => ({
  n: 1, source: "docs/a.md", kind: "doc", file: "1-a.md", title: "A", bytes: 10, binary: false, cut: false, fetched: true,
  ...over,
});

test("parseRefs returns the list sorted by n", () => {
  const out = parseRefs(JSON.stringify([ref({ n: 3 }), ref({ n: 1 }), ref({ n: 2 })]));
  assert.deepEqual(out.map((r) => r.n), [1, 2, 3]);
});

test("parseRefs returns null for empty text, bad JSON, or a non-array", () => {
  assert.equal(parseRefs(""), null);
  assert.equal(parseRefs("oops"), null);
  assert.equal(parseRefs("{}"), null);
});

test("splitLines trims, drops blanks, and drops duplicates in order", () => {
  assert.deepEqual(splitLines("  a.md \n\n b.md\na.md\n   \nc.md  "), ["a.md", "b.md", "c.md"]);
});

test("addLines appends each dropped path once", () => {
  assert.deepEqual(addLines("a.md\nb.md", ["b.md", "c.md", "c.md"]), ["a.md", "b.md", "c.md"]);
  assert.deepEqual(addLines("", ["x.md"]), ["x.md"]);
});

test("refAction gives open for binary and text for text", () => {
  assert.equal(refAction(ref({ binary: true })), "open");
  assert.equal(refAction(ref({ binary: false })), "text");
});

test("sizeLabel shows bytes below 1024 and rounded KB above", () => {
  assert.equal(sizeLabel(0), "0 B");
  assert.equal(sizeLabel(1023), "1023 B");
  assert.equal(sizeLabel(1024), "1 KB");
  assert.equal(sizeLabel(1536), "2 KB");
});

test("refPath joins the run, refs folder, and file", () => {
  assert.equal(refPath("/runs/r1", ref({ file: "2-b.pdf" })), "/runs/r1/refs/2-b.pdf");
});

test("cutNote gives the note for a cut ref and null otherwise", () => {
  assert.equal(cutNote(ref({ cut: true })), "cut at 200 KB");
  assert.equal(cutNote(ref({ cut: false })), null);
});

test("newRefs and firstNew find refs added after the first list", () => {
  const before = [ref({ n: 1 }), ref({ n: 2 })];
  const after = [ref({ n: 1 }), ref({ n: 2 }), ref({ n: 3 }), ref({ n: 4 })];
  assert.deepEqual(newRefs(before, after).map((r) => r.n), [3, 4]);
  assert.equal(firstNew(before, after).n, 3);
});

test("newRefs and firstNew give empty and null when nothing is new", () => {
  const same = [ref({ n: 1 }), ref({ n: 2 })];
  assert.deepEqual(newRefs(same, same), []);
  assert.equal(firstNew(same, same), null);
});
