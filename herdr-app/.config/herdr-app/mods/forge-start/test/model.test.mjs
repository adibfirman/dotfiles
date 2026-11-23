import { test } from "node:test";
import assert from "node:assert/strict";
import { pasteLine, pasteName } from "../model.js";

test("pasteName uses the local date and time, zero padded", () => {
  assert.equal(pasteName(new Date(2026, 10, 23, 9, 5, 7)), "pasted-20261123-090507.png");
});

test("pasteLine gives the path only for exit code 0", () => {
  assert.equal(pasteLine(0, "/p/a.png"), "/p/a.png");
  assert.equal(pasteLine(1, "/p/a.png"), null);
  assert.equal(pasteLine(2, "/p/a.png"), null);
  assert.equal(pasteLine(null, "/p/a.png"), null);
});
