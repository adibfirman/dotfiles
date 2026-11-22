#!/usr/bin/env bun
import { existsSync, readFileSync } from "node:fs";
import { spawn, spawnSync } from "node:child_process";
import { join as pathJoin } from "node:path";
import { appendEvent, findRun, Refused, type Run } from "./append";
import { HUMAN_KINDS, KINDS, type Data, type Kind } from "./events";
import { checkGrillOption, init, setRunOptions } from "./init";
import { chatHere, openChat } from "./chat";
import { ignoredLines } from "./sources";
import { addLesson, doctor, folderChecks, lessons, runChecks } from "./checks";
import { allowedFor, closeTerminal, drainQueue, nodeSpawnId, spawnNode } from "./spawn";
import { assertClean, cleanSpawn, coordinators, decide, followup, followups, reconcile, removeRun, startCoordinator, startRoute } from "./agents";
import { registerExisting, rename, runs } from "./registry";
import { addRefs, fetchAll, listRefs, refreshRef, storeRefs } from "./refs";
import { knownServers } from "./mcp";
import { deny, ensureProjectSources, envCap, force, MODELS, projectCap, projectGrill, setCap, setCheck, setFixRounds, setGrillRounds, setModels, setRetryCap, setRunDefault, setSetup, setSetupTries, settings, undeny, unforce } from "./config";
import { addRepos, branchRepos, reposWithHead, updateMeta } from "./repos";
import { mainCheckout } from "./append";
import { frontMatterList } from "./init";
import { dirname, resolve } from "node:path";
import { history, status } from "./status";
import { bend, lawsAccepted } from "./bend";
import { driveLoop, driveRound, eventCount, parseRound, type RoundResult } from "./drive";

const USAGE = `forge: guard and spawner for forge coordinators

  forge init <context.md> [--here] [--grill auto|me] [--space <name>]
                                              start a run: ticket worktree (or this checkout with --here), cycle 001 at grill
                                              (grill defaults to the repo's last pick: forge config grill)
                                              (--space: the herdr-app space the run belongs to, saved in run.json)
  forge append <kind> [--node <id>] [--data '<json>']
                                              add one checked event to the current cycle
  forge spawn <role> <node> <task>            start a node in an hc terminal (queues at the cap)
  forge spawn <role> <node> --task-file <f>   the same, with the task read from a file
  forge coord                                 start the driver of the current cycle (a program: it runs every phase)
  forge drive [--round]                       run the current cycle as a program (the Bend core decides each step)
                                              (each round runs in its own process; --round: one round, its last line is the RoundResult as JSON)
  forge followup <text> [--source <s>] [--ref <url|path>]... [--grill auto|me]
                                              a QA bug, request, or PR review, with references
  forge refs add <url|path|JIRA-KEY>...       fetch references into the run (GitHub, Confluence, Jira, https, files, images)
  forge refs list | forge refs refresh <n>
  forge repo add <name[@base]>... | forge repo branch | forge repo list
                                              workspace runs: repos in worktrees at <root>/worktrees/<ticket>/<repo>
  forge retry|skip <node> --run <dir>         the user's decision on a node blocked after retry-cap (default 4) failures
  forge allowed <node> "<command|tool>"      whether that node's agent may run the command or tool now (true unless a deny rule covers it)
  forge chat [--open [--message <text>]] [--run <dir>]
                                              your own claude in the run's worktree, with the run as context
                                              (--open: in its own hc terminal, printed as JSON; --message: its next prompt)
  forge rename <title> [--run <dir>]          the title the run shows in lists
  forge checks [--repo <name>] [--run <dir>]  the repo's test, typecheck, lint, and build commands
  forge doctor [--main <dir>] [--repo <name>]... [--run <dir>]
                                              can agents work here: programs on their PATH, gh login, docker (exit 1 when not)
  forge lesson <text> [--run <dir>] | forge lessons [--main <dir>]
                                              add a line to / read <main>/.forge/lessons.md (every agent reads it first)
  forge history [--run <dir>]                 every cycle: why it opened, where it came from, its nodes' final state
  forge remove --run <dir> [--keep-worktrees]  end its agents and chat, remove the worktrees forge made, take it off the
                                              list, and delete its .forge/tickets folder (branches stay; it cannot be
                                              brought back; --keep-worktrees: a failed start keeps the worktree it ran in)
  forge settings [--main <dir>]               models, cap, denied commands per phase, deny floor (default or project)
  forge config model <role>=<${MODELS.join("|")}|default>... | forge config cap <1-8> [--main <dir>]
  forge config grill auto|me | forge config grill-rounds <1-10> | forge config setup "<install command>" [--main <dir>]
                                              grill: the default for new runs; grill-rounds: the most rounds in auto mode;
                                              setup: the command that installs each worktree's packages
  forge config test|typecheck "<command>" [--dir <folder>] [--main <dir>] | forge config test|typecheck --clear [--main <dir>]
                                              test, typecheck: the check command of each worktree; --dir: its folder under
                                              the worktree root (default the root). Forge runs it, not the agent.
  forge config fix-rounds <0-5> | forge config retry-cap <1-8> | forge config setup-tries <0-5> [--main <dir>]
                                              fix-rounds: fix rounds after a failed check; retry-cap: failures of one agent
                                              before it is blocked (new cycles only); setup-tries: triage tries after a failed install
  forge config sources-file [--main <dir>]    the project SOURCES.md path (created when missing)
  forge config deny|undeny <phase> <command|tool> [--main <dir>]
                                              add or remove one denied command for this repo or workspace
                                              (agents run in bypass mode: everything not denied runs)
  forge config force|unforce <phase> <tools|bash|mcp> <value> [--main <dir>]   lift a deny floor rule (this repo only)
  forge mcp list [--refresh]                  MCP servers Claude Code knows here, claude.ai connectors marked
  forge reconcile                             at coordinator boot: fail lost nodes, close old coordinators
  forge runs                                  every registered run on this machine, as JSON
  forge register                              add a run made before the registry existed
  forge status                                the current cycle as JSON
  forge bend <law dir>                        check the proof in one law folder with Bend (bend PROOF.bend --verdict)
  forge bend --laws <law dir>                 check that Bend accepts the LAWS.bend of one law folder (exit 1 when not)

  Options: --run <dir> (else $FORGE_RUN, the branch ticket, or the only run)
  Kinds:   ${KINDS.join(", ")}
  Exit:    0 ok, 1 refused, 2 usage, 3 queued`;

// Events after which a queued node may be able to start.
const FREES_SLOT: Kind[] = ["node_done", "node_fail", "node_evolve", "phase_done", "resume", "node_retry", "node_skip"];

// The forge config sub-commands that change a setting. An agent's shell may run only the reads (sources-file).
const CONFIG_CHANGES = ["model", "cap", "grill", "grill-rounds", "fix-rounds", "retry-cap", "setup-tries", "setup", "test", "typecheck", "deny", "undeny", "force", "unforce", "sources-file"];

/** A config value as typed: only plain decimal digits count. Anything else (empty, 0x3, 2.5, 1e1) is NaN, so the setter refuses it. */
const plainInt = (v: string) => (/^\d+$/.test(v) ? Number(v) : NaN);

function takeFlag(args: string[], name: string): string | undefined {
  const i = args.indexOf(name);
  if (i < 0) return undefined;
  const v = args[i + 1];
  if (v === undefined) throw new UsageError(`${name} needs a value`);
  args.splice(i, 2);
  return v;
}

class UsageError extends Error {}

function print(v: unknown) {
  console.log(JSON.stringify(v, null, 2));
}

/**
 * One round in a new process of this CLI (the same bun and main.ts, the same environment). A fix on disk then takes
 * effect at the next round. The round's log lines show in this terminal; its last line is the RoundResult.
 */
function runDriveRound(run: Run): RoundResult {
  const res = spawnSync(process.execPath, [pathJoin(import.meta.dir, "main.ts"), "drive", "--round", "--run", run.dir], {
    env: process.env, stdio: ["ignore", "pipe", "inherit"], encoding: "utf8", maxBuffer: 64 * 1024 * 1024,
  });
  const out = (res.stdout ?? "").trimEnd();
  const result = parseRound(res.status, out, eventCount(run));
  const lines = out === "" ? [] : out.split("\n");
  // A refused round shows all its output, so the reason is seen. Otherwise the last line (the result) is not shown.
  const shown = result.refused === null ? lines.slice(0, -1) : lines;
  for (const l of shown) console.log(l);
  return result;
}

export async function main(argv: string[]): Promise<number> {
  const args = [...argv];
  try {
    const runFlag = takeFlag(args, "--run");
    const [cmd, ...rest] = args;
    switch (cmd) {
      case "init": {
        if (process.env.FORGE_NODE) throw new Refused("forge init is the user's decision; an agent cannot run it");
        const grillFlag = takeFlag(rest, "--grill");
        const spaceFlag = takeFlag(rest, "--space");
        const here = rest.includes("--here");
        const files = rest.filter((a) => a !== "--here");
        if (files.length !== 1) throw new UsageError("forge init <context.md> [--here] [--grill auto|me] [--space <name>]");
        // refs: in the front matter are fetched first, relative to the context file. A failed ref
        // stops the start before anything is written.
        const fetched = await fetchAll(frontMatterList(readFileSync(files[0], "utf8"), "refs"), dirname(resolve(files[0])));
        let capRoot = process.cwd();
        try {
          capRoot = mainCheckout(process.cwd());
        } catch {
          /* a workspace root: its own .forge/ */
        }
        const cap = envCap() ?? projectCap(capRoot) ?? 4;
        checkGrillOption(grillFlag ?? projectGrill(capRoot)); // before the worktree: a bad option makes nothing
        const run = init(files[0], process.cwd(), cap, here);
        // After init the run exists: a failure from here removes it again, with the worktree this start made.
        try {
          setRunOptions(run, grillFlag ?? projectGrill(capRoot));
          if (spaceFlag) updateMeta(run, { space: spaceFlag });
          storeRefs(run, fetched);
          // repos: in the context join a workspace run now (fetch base, worktree at origin/<base>).
          const repos = frontMatterList(readFileSync(files[0], "utf8"), "repos");
          if (repos.length) addRepos(run, repos);
        } catch (e) {
          removeRun(run, false); // removes only the worktrees that this start made (run.json marks them)
          throw e;
        }
        print(status(run));
        return 0;
      }
      case "append": {
        const node = takeFlag(rest, "--node");
        const dataText = takeFlag(rest, "--data");
        if (rest.length !== 1 || !(KINDS as readonly string[]).includes(rest[0])) throw new UsageError(`forge append <kind>, kind is one of: ${KINDS.join(", ")}`);
        let data: Data | undefined;
        if (dataText !== undefined) {
          try {
            data = JSON.parse(dataText);
          } catch {
            throw new UsageError("--data is not valid JSON");
          }
          if (typeof data !== "object" || data === null || Array.isArray(data)) throw new UsageError("--data must be a JSON object");
        }
        const kind = rest[0] as Kind;
        // The gate and the retry-cap decisions are the user's: an agent's shell has FORGE_NODE set.
        if (HUMAN_KINDS.includes(kind) && process.env.FORGE_NODE) throw new Refused(`${kind} is the user's decision; an agent cannot append it`);
        const run = findRun(runFlag);
        const { event, cycleDir, state } = appendEvent(run, { kind, node, data });
        // A new cycle opened: the debug files (.spawn) of the cycles before it go, unless a cycle still needs them.
        if (kind === "cycle_open") {
          try {
            cleanSpawn(run);
          } catch {
            /* best effort: the new cycle is open either way */
          }
        }
        // A finished agent's terminal is closed (screen saved), so idle agents do not pile up.
        if ((kind === "node_done" || kind === "node_fail") && node) closeTerminal(cycleDir, nodeSpawnId(node, state.nodes.get(node)!.gen));
        const started = FREES_SLOT.includes(kind) ? drainQueue(run) : [];
        // The run just ended: nothing will start a next coordinator to close this one, so close it
        // after a short delay (it prints its summary first). FORGE_CLOSE_DELAY_S changes the delay.
        const self = process.env.FORGE_NODE;
        if (kind === "phase_done" && state.phase === "done" && self && coordinators(run).some((c) => c.id === self)) {
          const delay = String(Number(process.env.FORGE_CLOSE_DELAY_S ?? 60));
          // The close is the program's own step, so it runs without the agent's FORGE_NODE: `forge close` refuses an agent's shell.
          const closeEnv = { ...process.env };
          delete closeEnv.FORGE_NODE;
          spawn("sh", ["-c", 'sleep "$1"; "$2" "$3" close "$4" --run "$5"', "forge-close", delay, process.execPath, pathJoin(import.meta.dir, "main.ts"), self, run.dir], {
            detached: true, stdio: "ignore", env: closeEnv,
          }).unref();
        }
        print({ ok: true, event, started });
        return 0;
      }
      case "spawn": {
        const taskFile = takeFlag(rest, "--task-file");
        if (taskFile !== undefined && rest.length === 2) {
          if (!existsSync(taskFile)) throw new UsageError(`task file not found: ${taskFile}`);
          rest.push(readFileSync(taskFile, "utf8").trim());
        }
        if (rest.length !== 3) throw new UsageError("forge spawn <role> <node> <task> | --task-file <path>");
        const r = spawnNode(findRun(runFlag), rest[0], rest[1], rest[2]);
        print(r);
        return r.status === "queued" ? 3 : 0;
      }
      case "drive": {
        const oneRound = rest.includes("--round");
        if (rest.some((a) => a !== "--round")) throw new UsageError("forge drive [--round]");
        // The driver runs the cycle as a program. Each round is one process of this CLI.
        const run = findRun(runFlag);
        const log = (line: string) => console.log(line);
        // The driver's deps: startRoute starts the route agent for a follow-up, followups lists the run's follow-ups.
        const deps = { log, startRoute: (r: Run, f: { id: string }) => { startRoute(r, f.id); }, followups };
        if (oneRound) {
          // One round: its last line is the RoundResult as JSON, which the loop of `forge drive` reads.
          console.log(JSON.stringify(driveRound(run, deps)));
          return 0;
        }
        const r = driveLoop(run, () => runDriveRound(run), deps);
        print(r);
        return 0;
      }
      case "coord": {
        if (rest.length) throw new UsageError("forge coord");
        print(startCoordinator(findRun(runFlag)));
        return 0;
      }
      case "followup": {
        const source = takeFlag(rest, "--source");
        const grill = takeFlag(rest, "--grill");
        const refs: string[] = [];
        for (let r = takeFlag(rest, "--ref"); r !== undefined; r = takeFlag(rest, "--ref")) refs.push(r);
        if (rest.length !== 1) throw new UsageError("forge followup <text> [--source <s>] [--ref <url|path>]... [--grill auto|me]");
        const run = findRun(runFlag);
        assertClean(run); // before the refs: a refused follow-up adds nothing
        const added = await addRefs(run, refs); // all or nothing: a failed ref sends no follow-up
        const text = added.length ? `${rest[0]}\n\nNew references: ${added.map((e) => `refs/${e.file}`).join(", ")}` : rest[0];
        print(followup(run, text, source, grill));
        return 0;
      }
      case "refs": {
        const [sub, ...items] = rest;
        const run = findRun(runFlag);
        if (sub === "add" && items.length) {
          print(await addRefs(run, items));
          return 0;
        }
        if (sub === "list" && !items.length) {
          print(listRefs(run));
          return 0;
        }
        if (sub === "refresh" && items.length === 1 && /^\d+$/.test(items[0])) {
          print(await refreshRef(run, Number(items[0])));
          return 0;
        }
        throw new UsageError("forge refs add <url|path|KEY>... | forge refs list | forge refs refresh <n>");
      }
      case "retry":
      case "skip": {
        if (process.env.FORGE_NODE) throw new Refused(`forge ${cmd} is the user's decision; an agent cannot run it`);
        if (rest.length !== 1) throw new UsageError(`forge ${cmd} <node> --run <dir>`);
        print(decide(findRun(runFlag), rest[0], cmd));
        return 0;
      }
      case "remove": {
        // Remove ends terminals, removes worktrees, and deletes the run folder: the deny floor keeps all three from agents.
        if (process.env.FORGE_NODE) throw new Refused("forge remove is the user's decision; an agent cannot run it");
        const keepWorktrees = rest.includes("--keep-worktrees");
        if (rest.some((a) => a !== "--keep-worktrees")) throw new UsageError("forge remove --run <dir> [--keep-worktrees]");
        print(removeRun(findRun(runFlag), keepWorktrees));
        return 0;
      }
      case "close": {
        // Internal: close a coordinator of the current cycle (its screen is saved first).
        if (process.env.FORGE_NODE) throw new Refused("forge close is the program's step; an agent cannot run it");
        if (rest.length !== 1) throw new UsageError("forge close <coordinator id>");
        const run = findRun(runFlag);
        const c = coordinators(run).find((x) => x.id === rest[0]);
        if (!c) throw new Refused(`no coordinator ${rest[0]} in this cycle`);
        print({ closed: closeTerminal(c.cycleDir, c.id) });
        return 0;
      }
      case "reconcile": {
        if (rest.length) throw new UsageError("forge reconcile takes no arguments");
        print(reconcile(findRun(runFlag)));
        return 0;
      }
      case "runs": {
        if (rest.length) throw new UsageError("forge runs takes no arguments");
        print(runs());
        return 0;
      }
      case "register": {
        if (process.env.FORGE_NODE) throw new Refused("forge register is the user's decision; an agent cannot run it");
        if (rest.length) throw new UsageError("forge register takes no arguments");
        registerExisting(findRun(runFlag));
        print({ ok: true });
        return 0;
      }
      case "repo": {
        const [sub, ...names] = rest;
        const run = findRun(runFlag);
        if (sub === "add" && names.length) print(addRepos(run, names));
        else if (sub === "branch" && !names.length) print(branchRepos(run));
        else if (sub === "list" && !names.length) print(reposWithHead(run));
        else throw new UsageError("forge repo add <name[@base]>... | forge repo branch | forge repo list");
        return 0;
      }
      case "mcp": {
        const refresh = rest.includes("--refresh");
        const args = rest.filter((a) => a !== "--refresh");
        if (args.length !== 1 || args[0] !== "list") throw new UsageError("forge mcp list [--refresh]");
        print(knownServers(refresh));
        return 0;
      }
      case "settings": {
        const main = takeFlag(rest, "--main") ?? mainCheckout(process.cwd());
        if (rest.length) throw new UsageError("forge settings [--main <dir>]");
        print(settings(main));
        return 0;
      }
      case "config": {
        const main = takeFlag(rest, "--main") ?? mainCheckout(process.cwd());
        const dir = takeFlag(rest, "--dir");
        const [what, ...vals] = rest;
        // A setting is the user's decision: an agent's shell (FORGE_NODE set) may read the config, not change it.
        if (process.env.FORGE_NODE && CONFIG_CHANGES.includes(what ?? "")) throw new Refused("forge config is the user's decision; an agent cannot change a setting");
        const checkKind = what === "test" || what === "typecheck" ? what : null;
        if (checkKind !== null && vals.length === 1 && vals[0] === "--clear" && dir === undefined) setCheck(main, checkKind, null);
        else if (checkKind !== null && vals.length >= 1) setCheck(main, checkKind, vals.join(" "), dir);
        else if (what === "model" && vals.length) setModels(main, vals);
        else if (what === "cap" && vals.length === 1) setCap(main, plainInt(vals[0]));
        else if (what === "grill" && vals.length === 1) setRunDefault(main, "grill", vals[0]);
        else if (what === "grill-rounds" && vals.length === 1) setGrillRounds(main, plainInt(vals[0]));
        else if (what === "fix-rounds" && vals.length === 1) setFixRounds(main, plainInt(vals[0]));
        else if (what === "retry-cap" && vals.length === 1) setRetryCap(main, plainInt(vals[0]));
        else if (what === "setup-tries" && vals.length === 1) setSetupTries(main, plainInt(vals[0]));
        else if (what === "setup" && vals.length >= 1) setSetup(main, vals.join(" "));
        else if ((what === "deny" || what === "undeny") && vals.length >= 2) (what === "deny" ? deny : undeny)(main, vals[0], vals.slice(1).join(" "));
        else if ((what === "force" || what === "unforce") && vals.length >= 3) (what === "force" ? force : unforce)(main, vals[0], vals[1], vals.slice(2).join(" "));
        else if (what === "sources-file" && !vals.length) {
          print({ file: ensureProjectSources(main) });
          return 0;
        } else throw new UsageError("forge config model <role>=<model>... | forge config cap <n> | forge config grill auto|me | forge config grill-rounds <1-10> | forge config fix-rounds <0-5> | forge config retry-cap <1-8> | forge config setup-tries <0-5> | forge config setup <command> | forge config test|typecheck <command> [--dir <folder>] | forge config test|typecheck --clear | forge config deny|undeny <phase> <command> | forge config force|unforce <phase> <key> <value> | forge config sources-file");
        print(settings(main));
        return 0;
      }
      case "chat": {
        if (process.env.FORGE_NODE) throw new Refused("forge chat is the user's chat; an agent cannot run it");
        const message = takeFlag(rest, "--message");
        const open = rest.includes("--open");
        if (rest.some((a) => a !== "--open") || (message !== undefined && !open)) throw new UsageError("forge chat [--open [--message <text>]] [--run <dir>]");
        if (message?.startsWith("-")) throw new Refused("a chat message cannot start with -: it would be read as a flag");
        const run = findRun(runFlag);
        if (open) {
          print(openChat(run, message));
          return 0;
        }
        return chatHere(run);
      }
      case "checks": {
        const repo = takeFlag(rest, "--repo");
        if (rest.length) throw new UsageError("forge checks [--repo <name>] [--run <dir>]");
        const withRun = Boolean(runFlag || process.env.FORGE_RUN);
        print(withRun ? runChecks(findRun(runFlag), repo) : folderChecks(process.cwd(), repo ? [repo] : []));
        // Old allow lines in the repo's SOURCES.md go to stderr, so the JSON on stdout keeps its shape.
        try {
          const f = pathJoin(withRun ? findRun(runFlag).main : mainCheckout(process.cwd()), ".forge", "SOURCES.md");
          if (existsSync(f)) for (const l of ignoredLines(readFileSync(f, "utf8"))) console.error(`forge: ignored since bypass mode (${f}): ${l}`);
        } catch {
          // no main checkout here: nothing to warn about
        }
        return 0;
      }
      case "doctor": {
        const main = takeFlag(rest, "--main");
        const repos: string[] = [];
        for (let r = takeFlag(rest, "--repo"); r !== undefined; r = takeFlag(rest, "--repo")) repos.push(r);
        if (rest.length) throw new UsageError("forge doctor [--main <dir>] [--repo <name>]... [--run <dir>]");
        const checks = runFlag || process.env.FORGE_RUN ? runChecks(findRun(runFlag)).filter((c) => !repos.length || repos.includes(c.repo)) : folderChecks(main ?? process.cwd(), repos);
        const report = doctor(checks);
        print(report);
        return report.ok ? 0 : 1;
      }
      case "lesson": {
        if (rest.length !== 1) throw new UsageError("forge lesson <text> [--run <dir>]");
        print(addLesson(findRun(runFlag).main, rest[0]));
        return 0;
      }
      case "lessons": {
        const main = takeFlag(rest, "--main");
        if (rest.length) throw new UsageError("forge lessons [--main <dir>]");
        let root = main ?? (runFlag || process.env.FORGE_RUN ? findRun(runFlag).main : null);
        if (!root) {
          try {
            root = mainCheckout(process.cwd());
          } catch {
            root = process.cwd(); // a workspace root keeps its own .forge/
          }
        }
        print(lessons(root));
        return 0;
      }
      case "rename": {
        if (process.env.FORGE_NODE) throw new Refused("forge rename is the user's decision; an agent cannot run it");
        if (rest.length !== 1 || !rest[0].trim()) throw new UsageError("forge rename <title> --run <dir>");
        print(rename(findRun(runFlag).dir, rest[0]));
        return 0;
      }
      case "allowed": {
        if (rest.length < 2) throw new UsageError('forge allowed <node> "<command>"');
        print(allowedFor(findRun(runFlag), rest[0], rest.slice(1).join(" ")));
        return 0;
      }
      case "history": {
        if (rest.length) throw new UsageError("forge history takes no arguments");
        print(history(findRun(runFlag)));
        return 0;
      }
      case "status": {
        if (rest.length) throw new UsageError("forge status takes no arguments");
        print(status(findRun(runFlag)));
        return 0;
      }
      case "bend": {
        const laws = takeFlag(rest, "--laws");
        if (laws !== undefined) {
          if (rest.length) throw new UsageError("forge bend --laws <law dir>");
          const accepted = lawsAccepted(laws);
          print({ dir: resolve(laws), accepted });
          return accepted ? 0 : 1;
        }
        if (rest.length !== 1) throw new UsageError("forge bend <model dir>");
        const r = bend(rest[0]);
        console.log(r.tail);
        console.log(`verdict: ${r.verdict}`);
        return r.verdict === "ERROR" ? 1 : 0;
      }
      case undefined:
      case "help":
      case "--help":
      case "-h":
        console.log(USAGE);
        return cmd === undefined ? 2 : 0;
      default:
        throw new UsageError(`unknown command: ${cmd}`);
    }
  } catch (e) {
    if (e instanceof UsageError) {
      console.error(`usage: ${e.message}\n\n${USAGE}`);
      return 2;
    }
    if (e instanceof Refused) {
      console.error(`refused: ${e.message}`);
      return 1;
    }
    throw e;
  }
}

if (import.meta.main) process.exit(await main(process.argv.slice(2)));
