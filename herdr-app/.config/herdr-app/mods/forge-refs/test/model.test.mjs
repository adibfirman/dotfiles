import { test } from "node:test";
import assert from "node:assert/strict";
import {
  DETAIL_DEFAULT, DETAIL_MIN, LIST_MIN, addLines, clampDetailHeight, cutNote, detailPrefsText, firstNew, fitSize, fnv1a, imageSize,
  isImage, needsCopy, newRefs, parseDetailHeight, parseRefs, pasteLine, pasteName, refAction, refPath, sizeLabel, splitLines, viewPath, viewTracker,
} from "../model.js";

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

test("isImage is true for image binaries, any case, and false otherwise", () => {
  assert.equal(isImage(ref({ binary: true, file: "a.png" })), true);
  assert.equal(isImage(ref({ binary: true, file: "B.JPG" })), true);
  assert.equal(isImage(ref({ binary: true, file: "c.jpeg" })), true);
  assert.equal(isImage(ref({ binary: true, file: "d.gif" })), true);
  assert.equal(isImage(ref({ binary: true, file: "e.webp" })), true);
  assert.equal(isImage(ref({ binary: true, file: "f.pdf" })), false);
  assert.equal(isImage(ref({ binary: false, file: "a.png" })), false);
  assert.equal(isImage(ref({ binary: true, file: "README" })), false);
});

test("refAction gives image, open, and text", () => {
  assert.equal(refAction(ref({ binary: true, file: "x.png" })), "image");
  assert.equal(refAction(ref({ binary: true, file: "x.pdf" })), "open");
  assert.equal(refAction(ref({ binary: false, file: "a.md" })), "text");
});

test("fnv1a gives 8 hex characters, the same for the same text, and another for other text", () => {
  assert.match(fnv1a("/x/runs/abc"), /^[0-9a-f]{8}$/);
  assert.equal(fnv1a("/x/runs/abc"), fnv1a("/x/runs/abc"));
  assert.notEqual(fnv1a("/x/runs/abc"), fnv1a("/y/runs/abc"));
  assert.equal(fnv1a(""), "811c9dc5");
});

test("viewPath joins the view folder, the run folder name, a hash of the full path, and the file", () => {
  const out = viewPath("/x/runs/abc", { file: "02-a.png" });
  assert.match(out, /^data\/forge-refs\/view\/abc-[0-9a-f]{8}\/02-a\.png$/);
  assert.equal(viewPath("/x/runs/abc/", { file: "02-a.png" }), out);
});

test("viewPath gives 2 run folders with the same name in other repos other copy paths", () => {
  const a = viewPath("/repo-a/.forge/runs/abc", { file: "02-a.png" });
  const b = viewPath("/repo-b/.forge/runs/abc", { file: "02-a.png" });
  assert.notEqual(a, b);
  assert.match(a, /^data\/forge-refs\/view\/abc-/);
  assert.match(b, /^data\/forge-refs\/view\/abc-/);
});

test("needsCopy: no copy, unreadable copy, other length, or a changed byte need a copy; same bytes do not", () => {
  const src = Uint8Array.from([1, 2, 3]);
  assert.equal(needsCopy(false, src, null), true);
  assert.equal(needsCopy(true, src, null), true);
  assert.equal(needsCopy(true, src, Uint8Array.from([1, 2, 3])), false);
  assert.equal(needsCopy(true, src, Uint8Array.from([1, 9, 3])), true);
  assert.equal(needsCopy(true, src, Uint8Array.from([1, 2])), true);
  assert.equal(needsCopy(true, src, Uint8Array.from([1, 2, 3, 4])), true);
});

test("parseDetailHeight gives 160 for null, a missing key, bad JSON, and values that are not a number above 0", () => {
  assert.equal(DETAIL_DEFAULT, 160);
  assert.equal(parseDetailHeight(null), 160);
  assert.equal(parseDetailHeight("oops"), 160);
  assert.equal(parseDetailHeight("{}"), 160);
  assert.equal(parseDetailHeight('{"detailHeight":0}'), 160);
  assert.equal(parseDetailHeight('{"detailHeight":-5}'), 160);
  assert.equal(parseDetailHeight('{"detailHeight":"300"}'), 160);
  assert.equal(parseDetailHeight('{"detailHeight":NaN}'), 160);
  assert.equal(parseDetailHeight('{"detailHeight":null}'), 160);
});

test("parseDetailHeight gives the saved number", () => {
  assert.equal(parseDetailHeight('{"detailHeight":220}'), 220);
});

test("parseDetailHeight ignores an old file that has only listHeight", () => {
  assert.equal(parseDetailHeight('{"listHeight":757}'), 160);
});

test("clampDetailHeight gives at least the detail minimum", () => {
  assert.equal(DETAIL_MIN, 100);
  assert.equal(clampDetailHeight(10, 600), 100);
  assert.equal(clampDetailHeight(99, 600), 100);
  assert.equal(clampDetailHeight(100, 600), 100);
});

test("clampDetailHeight leaves the list at least 30 when the space allows", () => {
  assert.equal(LIST_MIN, 30);
  assert.equal(clampDetailHeight(500, 400), 370);
  assert.equal(clampDetailHeight(370, 400), 370);
  assert.equal(clampDetailHeight(150, 600), 150);
});

test("clampDetailHeight lets the detail minimum win when the space is too small", () => {
  assert.equal(clampDetailHeight(200, 100), 100);
  assert.equal(clampDetailHeight(200, 129), 100);
});

test("clampDetailHeight without a usable space applies only the minimum", () => {
  assert.equal(clampDetailHeight(10, 0), 100);
  assert.equal(clampDetailHeight(10, NaN), 100);
  assert.equal(clampDetailHeight(10, undefined), 100);
  assert.equal(clampDetailHeight(500, 0), 500);
  assert.equal(clampDetailHeight(150, NaN), 150);
});

test("detailPrefsText writes the detailHeight key and round trips through parseDetailHeight", () => {
  assert.equal(detailPrefsText(200), '{"detailHeight":200}');
  assert.equal(parseDetailHeight(detailPrefsText(275)), 275);
});

/** A WebP file: RIFF header, then one chunk with its payload from byte 20 on. Padded so every header fits. */
const webp = (fourcc, payload) => {
  const body = [...Buffer.from("WEBP"), ...Buffer.from(fourcc), 0, 0, 0, 0, ...payload, ...new Array(8).fill(0)];
  return Uint8Array.from([...Buffer.from("RIFF"), 0, 0, 0, 0, ...body]);
};

test("imageSize reads PNG, GIF, JPEG, and WebP headers", () => {
  const png = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 13, ...Buffer.from("IHDR"),
    0, 0, 0, 3, 0, 0, 0, 2, 8, 6, 0, 0, 0]);
  assert.deepEqual(imageSize(png), { w: 3, h: 2 });

  const gif = Uint8Array.from([...Buffer.from("GIF89a"), 5, 0, 4, 0]);
  assert.deepEqual(imageSize(gif), { w: 5, h: 4 });

  const jpeg = Uint8Array.from([0xff, 0xd8, 0xff, 0xe0, 0x00, 0x04, 0x00, 0x00,
    0xff, 0xc0, 0x00, 0x0b, 0x08, 0x00, 0x06, 0x00, 0x07, 0x01, 0x01, 0x11]);
  assert.deepEqual(imageSize(jpeg), { w: 7, h: 6 });

  const lossy = webp("VP8 ", [0, 0, 0, 0x9d, 0x01, 0x2a, 0x07, 0xc0, 0x09, 0x00]);
  assert.deepEqual(imageSize(lossy), { w: 7, h: 9 });

  const lossless = webp("VP8L", [0x2f, 0x02, 0x40, 0x00, 0x00]);
  assert.deepEqual(imageSize(lossless), { w: 3, h: 2 });

  const extended = webp("VP8X", [0, 0, 0, 0, 9, 0, 0, 19, 0, 0]);
  assert.deepEqual(imageSize(extended), { w: 10, h: 20 });
});

test("imageSize gives null for empty, unknown, and short bytes", () => {
  assert.equal(imageSize(new Uint8Array([])), null);
  assert.equal(imageSize(Uint8Array.from([1, 2, 3])), null);
  const png = Uint8Array.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0, 0]);
  assert.equal(imageSize(png), null);
});

test("fitSize scales down to the room and never scales up", () => {
  assert.deepEqual(fitSize(1000, 500, 500), { w: 500, h: 250 });
  assert.deepEqual(fitSize(100, 50, 500), { w: 100, h: 50 });
  assert.deepEqual(fitSize(333, 111, 100), { w: 100, h: 33 });
});

test("pasteName uses the local date and time, zero padded", () => {
  assert.equal(pasteName(new Date(2026, 10, 23, 9, 5, 7)), "pasted-20261123-090507.png");
});

test("viewTracker counts each path once and is ready only after its copy is marked", () => {
  const t = viewTracker();
  assert.equal(t.ready("v/a.png"), false);
  t.markCopied("v/a.png");
  t.markCopied("v/a.png");
  assert.equal(t.ready("v/a.png"), true);
  assert.equal(t.ready("v/b.png"), false);
  assert.equal(t.copies(), 1);
});

test("pasteLine gives the path only for exit code 0", () => {
  assert.equal(pasteLine(0, "/p/a.png"), "/p/a.png");
  assert.equal(pasteLine(1, "/p/a.png"), null);
  assert.equal(pasteLine(2, "/p/a.png"), null);
  assert.equal(pasteLine(null, "/p/a.png"), null);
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
