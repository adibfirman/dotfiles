/**
 * The engine of the pr-review section.
 *
 * It starts once, from the sidebar view. It reads the files, polls the reviews and the fetch,
 * starts the automatic fetch, check and reviews, and runs the commands that the other views send.
 * The decisions live in `timers.js` and `alerts.js`.
 */
import { checking, notify, playSound, run, setShared } from "herdr";
import { cardKey, removeCard, markNewsSeen, markCardSeen } from "./board.js";
import { alertsFor } from "./alerts.js";
import { fetchDue, checkDue, autoReviewPicks, POLL_MS } from "./timers.js";
import { loadSettings, loadBoard, editBoard, currentBoard, currentSettings, status, takeCommands } from "./io.js";
import { startFetch, pollFetch } from "./fetch-run.js";
import { runCheck } from "./check-run.js";
import { startReview, pollReviews, dropCard } from "./review-run.js";

const COMMAND_MS = 1000;

let started = false;
let prevCards = null;
let lastFetchTry = 0;
let lastCheckTry = 0;

/** Compares the cards with the last seen ones and fires the toasts and sounds. Returns true on a change. */
function afterBoardChange(newCount = 0) {
  const nextCards = currentBoard().cards;
  if (prevCards === null) {
    prevCards = nextCards;
    return false;
  }
  const changed = JSON.stringify(prevCards) !== JSON.stringify(nextCards);
  const { toasts, sounds } = alertsFor({ prevCards, nextCards, settings: currentSettings(), newCount });
  prevCards = nextCards;
  for (const toast of toasts) notify({ title: "Reviews", body: toast.body, level: "info" });
  for (const sound of sounds) playSound(sound);
  return changed || toasts.length > 0;
}

function cardOf(key) {
  return currentBoard().cards.find((c) => cardKey(c.pr) === key);
}

async function runCommand({ name, args }) {
  const key = args?.key;
  if (name === "fetch") return startFetch();
  if (name === "check") return runCheck();
  if (name === "review") {
    const card = cardOf(key);
    if (card) await startReview(card);
    return;
  }
  if (name === "remove") {
    const card = cardOf(key);
    await editBoard((board) => removeCard(board, key));
    if (card) await dropCard(card);
    return;
  }
  if (name === "seen") {
    await editBoard((board) => markNewsSeen(board, key, Date.now()));
    return;
  }
  if (name === "select") {
    await editBoard((board) => markCardSeen(board, key));
    return;
  }
  if (name === "goto") {
    const card = cardOf(key);
    if (card?.workspace) await run("space.select", { id: card.workspace });
  }
}

async function pollTick() {
  await loadBoard();
  await pollReviews();
  const fetched = await pollFetch();
  const now = Date.now();
  const settings = currentSettings();
  const board = currentBoard();
  const st = status();
  if (fetchDue({ settings, board, lastTry: lastFetchTry, running: Boolean(st.fetching || board.fetch_workspace), now })) {
    lastFetchTry = now;
    await startFetch();
  }
  if (checkDue({ settings, board, lastTry: lastCheckTry, running: Boolean(st.checking), now })) {
    lastCheckTry = now;
    await runCheck();
  }
  for (const card of autoReviewPicks({ settings, cards: currentBoard().cards })) await startReview(card);
  return afterBoardChange(fetched?.added ?? 0);
}

async function commandTick() {
  const cmds = takeCommands();
  if (cmds.length === 0) return false;
  for (const cmd of cmds) {
    try {
      await runCommand(cmd);
    } catch {
      // One failed command must not stop the others.
    }
  }
  return afterBoardChange(0);
}

function every(cx, ms, tick) {
  let busy = false;
  cx.timer.every(ms, async (tcx) => {
    if (busy) return;
    busy = true;
    try {
      if (await tick()) (tcx ?? cx).notify();
    } catch {
      // One failed tick must not stop the timer.
    } finally {
      busy = false;
    }
  });
}

/** Starts the engine. Call it once from the sidebar view `init`. */
export async function startEngine(cx) {
  if (started || checking()) return;
  started = true;
  setShared("pr-review.settings", await loadSettings());
  await loadBoard();
  afterBoardChange(0);
  every(cx, POLL_MS, pollTick);
  every(cx, COMMAND_MS, commandTick);
}
