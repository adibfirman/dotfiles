import {
  closeArgs,
  reviewDir,
  reviewWorktrees,
  sessionRemoveArgs,
  spaceName,
  worktreeListArgs,
  worktreeRemoveArgs,
} from "./review.js";

/** Closes the review space of a card, without a dialog. Does nothing when no space is open. */
export async function closeReviewSpace(deps, card) {
  const name = spaceName(card);
  const space = deps.spaces().find((s) => s.name === name || (card.workspace && s.id === card.workspace));
  if (space) await deps.run("space.close", closeArgs("review", space.id));
}

const isSafePath = (path) =>
  typeof path === "string" && path.startsWith("/") && !path.split("/").includes("..");

async function removeWorktrees(deps, card, dir) {
  const [c, a] = worktreeListArgs(`${dir}/repo`);
  const out = await deps.exec(c, a);
  const listed = reviewWorktrees(out.stdout, `${dir}/repo`, card.pr);
  for (const { id, path } of listed) {
    try {
      await deps.exec(...worktreeRemoveArgs(id));
      const found = await deps.exec("test", ["-d", path]);
      if (found.code === 0 && isSafePath(path) && listed.some((w) => w.path === path)) {
        await deps.exec("rm", ["-rf", path]);
      }
    } catch {
      // One worktree failure must not stop the next one.
    }
  }
}

/** Removes everything a review made. Each step runs even when an earlier step fails. */
export async function cleanReview(deps, card) {
  const dir = reviewDir(deps.root, card.pr);
  try {
    await closeReviewSpace(deps, card);
  } catch {
    // The space may already be closed.
  }
  try {
    await removeWorktrees(deps, card, dir);
  } catch {
    // The folder removal below still runs.
  }
  try {
    await deps.removeDir(dir);
  } catch {
    // The session step below still runs.
  }
  try {
    const [c, a] = sessionRemoveArgs(deps.home, dir);
    await deps.exec(c, a);
  } catch {
    // Nothing more to clean.
  }
}
