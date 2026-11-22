import { existsSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join, resolve } from "node:path";
import { spawnSync } from "node:child_process";
import { Refused } from "./append";

/** The bend binary: $FORGE_BEND, the installer's place (~/.bend/bin/bend, often not on PATH), then bend on PATH. */
export function bendBin(): string {
  const candidates = [process.env.FORGE_BEND, join(homedir(), ".bend", "bin", "bend")].filter((c): c is string => Boolean(c));
  return candidates.find((c) => existsSync(c)) ?? "bend";
}

/**
 * Check the proofs of one model folder with Bend: `bend PROOF.bend --verdict` (the second check runs in Bend's
 * proven kernel). The full output goes to <dir>/bend.out. PASS: bend printed ALL PROOFS CHECK and no failure.
 * FAIL: a law is open or false (SOME PROOFS FAIL). ERROR: bend did not run, or printed neither line.
 */
export function bend(dirArg: string): { code: number; verdict: "PASS" | "FAIL" | "ERROR"; tail: string } {
  const dir = resolve(dirArg);
  if (!existsSync(join(dir, "PROOF.bend"))) throw new Refused(`${dir} has no PROOF.bend`);
  const r = spawnSync(bendBin(), ["PROOF.bend", "--verdict"], {
    cwd: dir, encoding: "utf8", env: { ...process.env, BEND_NO_TELEMETRY: "1" }, timeout: 10 * 60_000,
  });
  const out = `${r.stdout ?? ""}${r.stderr ?? ""}`;
  writeFileSync(join(dir, "bend.out"), out);
  const failed = out.includes("SOME PROOFS FAIL");
  const verdict = failed ? "FAIL" : out.includes("ALL PROOFS CHECK") ? "PASS" : "ERROR";
  return { code: r.status ?? 1, verdict, tail: out.split("\n").slice(-25).join("\n") };
}

/**
 * Bend accepts a LAWS.bend when its only error is the count of open laws. Each law with no proof is open, and bend then
 * exits with 1 and prints one line, `Error: <n> TODO found.`. Any other `Error:` line (a syntax or type error) rejects the file.
 */
export function lawsAccepted(dirArg: string): boolean {
  const dir = resolve(dirArg);
  if (!existsSync(join(dir, "LAWS.bend"))) return false;
  const r = spawnSync(bendBin(), ["LAWS.bend"], { cwd: dir, encoding: "utf8", env: { ...process.env, BEND_NO_TELEMETRY: "1" }, timeout: 10 * 60_000 });
  if (r.status === 0) return true;
  const errors = `${r.stdout ?? ""}${r.stderr ?? ""}`.split("\n").map((l) => l.trim()).filter((l) => l.startsWith("Error:"));
  return errors.length === 1 && /^Error: \d+ TODO found\.$/.test(errors[0]);
}
