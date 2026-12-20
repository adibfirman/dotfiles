// Reads machines. `detect` tells a machine's OS once; `read` then asks it with that OS's
// commands only. Scripts and parsers are in parse.js.
//
// This computer goes through `sh()` (sh.js), which finds Git's sh.exe when Herdr runs on Windows;
// but on Windows (outside WSL mode) this computer is read as Windows, with typeperf. Another
// machine (`on`) is asked with `exec` directly, as sh.js does for it.
import { exec, settings, window } from "herdr";
import { sh } from "./sh.js";
import {
  UNAME, SH, WIN_ONCE, WIN_EXTRA, EXTRA_PARTS, winCounters, TYPEPERF_TAIL, NVIDIA_ARGS,
  osFromUname, parseSh, parseWinOnce, parseTypeperf, parseNvidia, windowsStats,
} from "./parse.js";

const TIMEOUT = 15000;

const run = (cmd, args, on) => exec(cmd, args, { on, timeout: TIMEOUT });
// `args` become the script's $1...: "full" on a machine's first read (parse.js, SH).
const shell = (script, on, args = []) => (on ? run("sh", ["-c", script, "sh", ...args], on) : sh(["-c", script, "sh", ...args], { timeout: TIMEOUT }));
const ok = (r) => r && r.code === 0;

/**
 * The machine's OS and what reading it needs once: { os: "mac" | "linux" | "windows", once? }.
 * Throws when it can't tell (the machine is away, or answers neither sh nor cmd): the caller
 * asks again later, and keeps the answer once it has one.
 *
 * It can take up to three commands, one after the other (sh, cmd, PowerShell). `wanted()` is
 * asked before each one after the first: when the answer is no longer wanted (the switch went
 * off, Herdr left the front, the machine left), no further command starts and it returns null.
 */
export async function detect(on, wanted = () => true) {
  let os = null;
  if (!on && window()?.platform === "windows" && !settings()?.wsl) os = "windows";
  if (!os) {
    try {
      const r = await shell(UNAME, on);
      if (ok(r)) os = osFromUname(r.stdout);
    } catch { /* no sh there */ }
  }
  if (!os && on) {
    if (!wanted()) return null;
    // No sh on that machine (sh comes with Git for Windows only): Windows if cmd answers.
    const r = await run("cmd", ["/c", "ver"], on);
    if (ok(r) && /Windows/i.test(r.stdout)) os = "windows";
  }
  if (!os) throw new Error("couldn't tell this machine's OS");
  if (os !== "windows") return { os };
  if (!wanted()) return null;
  const r = await run("powershell", ["-NoProfile", "-NonInteractive", "-Command", WIN_ONCE], on);
  // Not kept when it failed: the caller asks again later rather than keep a null RAM size.
  if (!ok(r)) throw new Error(`powershell: ${(r?.stderr || r?.stdout || "no answer").trim().slice(0, 150)}`);
  const once = parseWinOnce(r.stdout);
  return { os, once: { ...once, drive: once.drive ?? "C:" } };
}

// After a WIN_EXTRA that failed, timed out or brought only some of its parts, how long before it
// is asked again: the card goes without what is still missing until then.
export const EXTRA_RETRY_MS = 10 * 60_000;

/**
 * A Windows machine's extras for the card (parse.js, WIN_EXTRA), put into `info.once` for the
 * reads after it. True once every part of them has come. Never throws, and no read waits for it:
 * the row doesn't need them, so the collector asks in a task of its own (main.js, `askExtras`).
 *
 * Each part answers for itself (EXTRA_PARTS): what came is kept, and a part whose query failed
 * this time (PowerShell still exits 0: each is in a try) neither counts nor writes over what an
 * earlier try brought. It is asked for again with the next try.
 */
export async function extras(on, info) {
  try {
    const r = await run("powershell", ["-NoProfile", "-NonInteractive", "-Command", WIN_EXTRA], on);
    if (!ok(r)) return false;
    const answer = parseWinOnce(r.stdout);
    info.got ??= new Set();
    for (const [part, fields] of Object.entries(EXTRA_PARTS)) {
      if (!answer.got.includes(part)) continue;
      for (const field of fields) info.once[field] = answer[field];
      info.got.add(part);
    }
    info.extra = info.got.size === Object.keys(EXTRA_PARTS).length;
    return info.extra;
  } catch {
    return false; // timed out, or the machine went away: asked again later
  }
}

/** One read of a machine whose `detect` answer is `info`. Throws when the machine doesn't answer. */
export async function read(on, info) {
  if (info.os === "windows") {
    const [perf, gpu] = await Promise.all([
      run("typeperf", [...winCounters(info.once), ...TYPEPERF_TAIL], on),
      // No NVIDIA GPU (or no driver): no GPU column, no GPU power.
      run("nvidia-smi", NVIDIA_ARGS, on).catch(() => null),
    ]);
    // typeperf ends with an error when a single counter has no valid data just then ("System Up
    // Time" on a Windows VM, which it writes as -1), with every other figure of its sample there.
    // So its exit code alone doesn't fail the read: no figure at all does.
    const sample = parseTypeperf(perf.stdout, info.once.drive, info.once.counters, info.once.seen);
    if (!ok(perf) && Object.values(sample).every((v) => v == null)) throw new Error(`typeperf exited ${perf.code}`);
    return windowsStats(sample, parseNvidia(ok(gpu) ? gpu.stdout : ""), info.once);
  }
  // The first good read also asks what doesn't change (the CPU's name, SSD or HDD), kept in
  // `info.fixed` for the reads after it; so does the read after a new volume shows up.
  const full = !info.fixed || info.fixed.ask;
  const r = await shell(SH, on, full ? ["full"] : []);
  if (!r.stdout.includes("os=")) throw new Error(`stats script exited ${r.code}`);
  const s = parseSh(r.stdout);
  const disks = s.more.disks ?? [];
  if (full) {
    // A Mac's disk kinds come from diskutil on a full read only: kept by mount, as asked. A
    // later full read (a new volume) that couldn't tell something keeps what an earlier one did.
    const was = info.fixed;
    s.more.cpuName ??= was?.cpuName ?? null;
    s.more.diskKind ??= was?.diskKind ?? null;
    for (const d of disks) d.kind ??= was?.kinds.get(d.mount) ?? null;
    info.fixed = { cpuName: s.more.cpuName, diskKind: s.more.diskKind, kinds: new Map(disks.map((d) => [d.mount, d.kind])), ask: false };
  } else {
    s.more.cpuName = info.fixed.cpuName;
    s.more.diskKind = info.fixed.diskKind;
    const kinds = info.fixed.kinds;
    // A volume that is gone takes its kind with it, so another one mounted there later is asked
    // about, not given the old one's. A mount not asked about yet makes the next read a full one.
    const now = new Set(disks.map((d) => d.mount));
    for (const m of kinds.keys()) if (!now.has(m)) kinds.delete(m);
    for (const d of disks) {
      if (kinds.has(d.mount)) d.kind ??= kinds.get(d.mount);
      else info.fixed.ask = true;
    }
  }
  return s;
}
