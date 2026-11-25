/**
 * Herdr I/O helpers for the pr-review section.
 *
 * The files live under the app home. The settings and the board are also kept in `shared`,
 * so the sidebar, the window, and the engine all read one value without a reload.
 */
import { appHome, readTextFile, writeTextFile, shared, setShared } from "herdr";
import { normalizeSettings, settingsText, SETTINGS_FILE } from "./settings.js";
import { parseBoard, mutateBoard, BOARD_FILE, emptyBoard } from "./board.js";

export function dataRoot() {
  return `${appHome()}/data/pr-review`;
}

export function boardPath() {
  return `${dataRoot()}/${BOARD_FILE}`;
}

export function settingsPath() {
  return `${dataRoot()}/${SETTINGS_FILE}`;
}

function parseSettings(text) {
  if (text === null || text === undefined || text === "") return normalizeSettings(null);
  try {
    return normalizeSettings(JSON.parse(text));
  } catch {
    return normalizeSettings(null);
  }
}

/** The settings of the file. A missing file gives the defaults. */
export async function loadSettings() {
  return parseSettings(await readTextFile(settingsPath()));
}

/**
 * Reads the settings, applies `edit`, and writes them with the text it read as `expected`.
 * A write that fails because the file changed makes the loop read again.
 */
export async function saveSettings(edit) {
  let lastError;
  for (let i = 0; i < 3; i++) {
    const text = await readTextFile(settingsPath());
    const next = normalizeSettings(edit(parseSettings(text)));
    try {
      await writeTextFile(settingsPath(), settingsText(next), text ?? null);
    } catch (err) {
      lastError = err;
      continue;
    }
    setShared("pr-review.settings", next);
    return next;
  }
  throw lastError ?? new Error("settings changed too often");
}

export function currentSettings() {
  return shared("pr-review.settings") ?? normalizeSettings(null);
}

/** Edits the board file, then shares the result so the sidebar and the window show it. */
export async function editBoard(edit) {
  const result = await mutateBoard({
    read: () => readTextFile(boardPath()),
    write: (text, expected) => writeTextFile(boardPath(), text, expected ?? null),
    edit,
  });
  setShared("pr-review.board", result.board);
  return result;
}

export async function loadBoard() {
  const board = parseBoard(await readTextFile(boardPath()));
  setShared("pr-review.board", board);
  return board;
}

export function currentBoard() {
  return shared("pr-review.board") ?? emptyBoard();
}

export function status() {
  return shared("pr-review.status") ?? {};
}

export function setStatus(patch) {
  setShared("pr-review.status", { ...status(), ...patch });
}

export function sendCommand(name, args = {}) {
  setShared("pr-review.cmds", [...(shared("pr-review.cmds") ?? []), { name, args }]);
}

export function takeCommands() {
  const cmds = shared("pr-review.cmds") ?? [];
  setShared("pr-review.cmds", []);
  return cmds;
}
