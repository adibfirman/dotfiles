/**
 * Check runner for the pr-review section.
 *
 * It runs `gh` and writes the board. The decisions live in `checks.js`.
 */
import { exec } from "herdr";
import { runGh } from "./github.js";
import { applyChecks, finishCheck } from "./checks.js";
import { editBoard, currentBoard, status, setStatus } from "./io.js";
import { dropCard } from "./review-run.js";

/** Checks every card on GitHub, then drops the cards whose PR is no longer open. */
export async function runCheck() {
  if (status().checking) return;
  setStatus({ checking: true, checkError: "" });
  try {
    const cards = currentBoard().cards;
    if (cards.length === 0) {
      await editBoard((board) => finishCheck(board, Date.now()));
      return;
    }
    const r = await runGh({ exec, prs: cards.map((c) => c.pr) });
    if (!r.ok) {
      setStatus({ checkError: r.error });
      return;
    }
    let dropped = [];
    await editBoard((board) => {
      const now = Date.now();
      const out = applyChecks(board, r.infos, now);
      dropped = out.dropped;
      return finishCheck(out.board, now);
    });
    for (const card of dropped) await dropCard(card);
  } finally {
    setStatus({ checking: false });
  }
}
