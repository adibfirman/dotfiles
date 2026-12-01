/**
 * Review runner for the pr-review section.
 *
 * It runs the commands and reads the files. The decisions live in `review.js`.
 *
 * Trust screen: this runner sends no keys. An agent that blocks on the folder-trust screen
 * makes `reviewStep` return step `asks`, and the user answers in the review space.
 */
import { appHome, exec, run, spaces, agents, readTextFile, writeTextFile } from "herdr";
import {
  reviewDir, safeRemoveArgs, cloneSteps, spaceName, renderReviewBrief, parseReviewResult,
  reviewStep, isFinished, startPatch, failPatch, isPolled, FIRST_MESSAGE,
} from "./review.js";
import { cleanReview, closeReviewSpace } from "./review-clean.js";
import { dataRoot, editBoard, currentBoard } from "./io.js";
import { cardKey, updateCard } from "./board.js";

const CLONE_TIMEOUT_MS = 600000;
let homeDir = null;

/** The home folder of the user, read once. An empty string when it cannot be read. */
async function home() {
  if (homeDir !== null) return homeDir;
  try {
    const out = await exec("sh", ["-c", 'printf %s "$HOME"']);
    homeDir = out.code === 0 && typeof out.stdout === "string" ? out.stdout.trim() : "";
  } catch {
    homeDir = "";
  }
  return homeDir;
}

function prUrl(pr) {
  return `https://github.com/${pr.owner}/${pr.repo}/pull/${pr.number}`;
}

function setCard(key, patch) {
  return editBoard((board) => updateCard(board, key, patch, Date.now()));
}

/** Removes a review folder. A path outside the data root throws; a missing path is fine. */
export async function removeDir(path) {
  const [cmd, args] = safeRemoveArgs(dataRoot(), path);
  try {
    await exec(cmd, args);
  } catch {
    // `rm -rf` of a path that does not exist is not an error for the caller.
  }
}

function deps(homePath) {
  return { exec, run, spaces, removeDir, root: dataRoot(), home: homePath };
}

/** Closes the review space of a card, found by its name or by the id on the card. */
export async function closeSpace(card) {
  await closeReviewSpace(deps(await home()), card);
}

/** Removes the space, the worktrees, the folder, and the session folder of a review. */
async function endReview(card) {
  await cleanReview(deps(await home()), card);
}

/** Starts the review of a card: clean up, clone, write the brief, open the space. */
export async function startReview(card) {
  const key = cardKey(card.pr);
  try {
    const dir = reviewDir(dataRoot(), card.pr);
    await endReview(card);
    await setCard(key, startPatch());

    const template = await readTextFile(`${appHome()}/mods/pr-review/review-brief.md`);
    if (template === null || template === undefined) {
      await setCard(key, failPatch("review-brief.md not found"));
      await endReview(card);
      return;
    }

    await exec("mkdir", ["-p", dir]);
    for (const step of cloneSteps(card.pr, dir)) {
      const out = await exec(step.cmd, step.args, { cwd: step.cwd ?? dir, timeout: CLONE_TIMEOUT_MS });
      if (out.code !== 0) {
        await setCard(key, failPatch(out.stderr || `${step.cmd} failed`));
        await endReview(card);
        return;
      }
    }

    await writeTextFile(`${dir}/brief.md`, renderReviewBrief(template, card, prUrl(card.pr)), null);
    await run("space.new", { name: spaceName(card), folder: dir, argv: ["claude"], task: FIRST_MESSAGE, focus: false });

    const name = spaceName(card);
    const space = spaces().find((s) => s.name === name);
    if (space) await setCard(key, { workspace: space.id });
  } catch (e) {
    await setCard(key, failPatch(String(e?.message ?? e)));
    await endReview(card);
  }
}

/** Reads every active review once. Returns the keys of the cards that changed. */
export async function pollReviews() {
  const changed = [];
  const cards = currentBoard().cards.filter((c) => isPolled(c.step, Boolean(c.workspace)));
  for (const card of cards) {
    const dir = reviewDir(dataRoot(), card.pr);
    const key = cardKey(card.pr);
    try {
      const text = await readTextFile(`${dir}/result.json`);
      const agent = agents().find((a) => a.space === card.workspace);
      let patch = reviewStep(parseReviewResult(text), agent?.status, Boolean(agent));
      if (!patch || Object.entries(patch).every(([k, v]) => card[k] === v)) continue;
      const finished = isFinished(patch);
      if (finished) patch = { ...patch, reviewed_at: new Date().toISOString() };
      await setCard(key, patch);
      changed.push(key);
      if (finished) await endReview(card);
    } catch (e) {
      await setCard(key, failPatch(String(e?.message ?? e)));
      changed.push(key);
      await endReview(card);
    }
  }
  return changed;
}

/** Removes the space and the review folder of a card that leaves the board. */
export async function dropCard(card) {
  await endReview(card);
}
