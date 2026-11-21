import { afterEach, beforeEach, expect, test } from "bun:test";
import { chmodSync, mkdirSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { bend } from "../src/bend";

// fakeBend() sets FORGE_BEND for the rest of the process. Put back the value each test started with.
let savedBend: string | undefined;
beforeEach(() => {
  savedBend = process.env.FORGE_BEND;
});
afterEach(() => {
  if (savedBend === undefined) delete process.env.FORGE_BEND;
  else process.env.FORGE_BEND = savedBend;
});

/** A fake bend that prints its arguments, the telemetry setting, and one result line. Returns an empty model folder. */
function fakeBend(line: string): string {
  const dir = mkdtempSync(join(tmpdir(), "forge-bend-"));
  const bin = join(dir, "bend");
  writeFileSync(bin, `#!/bin/sh\necho "args: $@ telemetry=$BEND_NO_TELEMETRY"\necho "${line}"\n`);
  chmodSync(bin, 0o755);
  const model = join(dir, "model");
  mkdirSync(model);
  process.env.FORGE_BEND = bin;
  return model;
}

test("forge bend: PASS only when bend prints ALL PROOFS CHECK; it runs the verdict check and saves the output", () => {
  const model = fakeBend("ALL PROOFS CHECK");
  expect(() => bend(model)).toThrow("no PROOF.bend");
  writeFileSync(join(model, "PROOF.bend"), "import Base\n");
  expect(bend(model).verdict).toBe("PASS");
  expect(readFileSync(join(model, "bend.out"), "utf8")).toContain("args: PROOF.bend --verdict telemetry=1");
});

test("forge bend: an open or false law is FAIL; no result line is ERROR", () => {
  const open = fakeBend("SOME PROOFS FAIL");
  writeFileSync(join(open, "PROOF.bend"), "import Base\n");
  expect(bend(open).verdict).toBe("FAIL");
  const broken = fakeBend("bend: cannot read the file");
  writeFileSync(join(broken, "PROOF.bend"), "import Base\n");
  expect(bend(broken).verdict).toBe("ERROR");
});
