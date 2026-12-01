/**
 * Fetch runner for the pr-review section.
 *
 * It starts the Slack fetch agent, reads its `result.json`, and writes the board.
 * The decisions live in `fetch.js`.
 */
import { exec, run, spaces, agents, readTextFile, writeTextFile, appHome } from "herdr";
import {
  FETCH_STOPPED, FETCH_GRACE_MS, FETCH_SPACE,
  fetchSince, renderFetchBrief, parseFetchResult, addMentions, finishFetch, failFetch,
} from "./fetch.js";
import { runGh } from "./github.js";
import { closeArgs, insideRoot } from "./review.js";
import { removeDir } from "./review-run.js";
import { dataRoot, editBoard, currentBoard, currentSettings, status, setStatus } from "./io.js";
import { cardKey } from "./board.js";

/** The time the fetch agent was first seen stopped, or 0. */
let stoppedSince = 0;

function fetchFolder() {
  return `${dataRoot()}/fetch`;
}

async function closeFetchSpace(id) {
  const space = spaces().find((s) => s.id === id || s.name === FETCH_SPACE);
  if (space) await run("space.close", closeArgs("fetch", space.id));
}

/** Closes the fetch space, deletes the folder, and clears the running flag. */
async function cleanUp(workspace) {
  stoppedSince = 0;
  try {
    await closeFetchSpace(workspace);
    await removeDir(fetchFolder());
  } finally {
    setStatus({ fetching: false });
  }
}

async function failWith(workspace, message) {
  setStatus({ fetchError: message });
  await editBoard((board) => failFetch(board));
  await cleanUp(workspace);
}

/** Starts the fetch agent. A second call while a fetch runs does nothing. */
export async function startFetch() {
  if (status().fetching || currentBoard().fetch_workspace) return;
  setStatus({ fetching: true, fetchError: "" });
  try {
    const folder = fetchFolder();
    if (!insideRoot(dataRoot(), folder)) throw new Error(`fetch folder is outside ${dataRoot()}`);
    await exec("rm", ["-rf", folder]);
    await exec("mkdir", ["-p", folder]);

    const template = await readTextFile(`${appHome()}/mods/pr-review/fetch-brief.md`);
    if (template === null || template === undefined) throw new Error("fetch-brief.md not found");
    const settings = currentSettings();
    const since = fetchSince(settings, currentBoard(), new Date());
    await writeTextFile(`${folder}/brief.md`, renderFetchBrief(template, settings, since), null);

    await run("space.new", {
      name: FETCH_SPACE, folder, argv: ["claude"], task: "Read ./brief.md and follow it.", focus: false,
    });
    const space = spaces().find((s) => s.name === FETCH_SPACE);
    if (!space) throw new Error("fetch space did not open");
    const started = new Date().toISOString();
    await editBoard((board) => ({ ...board, fetch_workspace: space.id, fetch_started: started }));
  } catch (e) {
    setStatus({ fetching: false, fetchError: String(e?.message ?? e) });
  }
}

/** The mentions that have no card give the PRs to look up. */
async function lookupPrs(mentions) {
  const board = currentBoard();
  const known = new Set(board.cards.map((c) => cardKey(c.pr)));
  const prs = [];
  const seen = new Set();
  for (const m of mentions) {
    const key = cardKey(m.pr);
    if (known.has(key) || seen.has(key)) continue;
    seen.add(key);
    prs.push(m.pr);
  }
  const lookup = new Map();
  if (prs.length === 0) return { ok: true, lookup };
  const res = await runGh({ exec, prs });
  if (!res.ok) return { ok: false, error: res.error, lookup };
  for (const [key, info] of res.infos) {
    lookup.set(key, {
      state: info.state,
      title: info.title,
      author: info.author,
      reviewed: Boolean(info.my_review),
    });
  }
  return { ok: true, lookup };
}

/**
 * Reads the fetch result once. Returns `{ added }` when a fetch finished, else `null`.
 * An agent that stops with no result file gets a grace time before the fetch fails.
 */
export async function pollFetch() {
  const workspace = currentBoard().fetch_workspace;
  if (!workspace) return null;
  try {
    const text = await readTextFile(`${fetchFolder()}/result.json`);
    if (text !== null && text !== undefined) {
      const parsed = parseFetchResult(text);
      if (!parsed.ok) {
        await failWith(workspace, parsed.error);
        return null;
      }
      const found = await lookupPrs(parsed.mentions);
      if (!found.ok) {
        await failWith(workspace, found.error);
        return null;
      }
      const now = Date.now();
      let added = 0;
      await editBoard((board) => {
        const result = addMentions(board, parsed.mentions, found.lookup, now);
        added = result.added;
        return finishFetch(result.board, now);
      });
      await cleanUp(workspace);
      return { added };
    }

    const agent = agents().find((a) => a.space === workspace);
    if (agent && agent.status === "working") {
      stoppedSince = 0;
      return null;
    }
    if (!stoppedSince) {
      stoppedSince = Date.now();
      return null;
    }
    if (Date.now() - stoppedSince >= FETCH_GRACE_MS) await failWith(workspace, FETCH_STOPPED);
    return null;
  } catch (e) {
    await failWith(workspace, String(e?.message ?? e));
    return null;
  }
}
