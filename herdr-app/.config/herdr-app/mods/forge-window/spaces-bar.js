/** The shared key the Spaces bar writes and forge-runs reads. */
export const COMMAND_KEY = "forge.spaces.cmd";

const ACTIONS = new Set(["new", "right", "down", "close"]);

/**
 * The Spaces terminal a command goes to: focus when it is in addrs, else last when it is in addrs,
 * else the final address (the newest), else null for an empty list.
 */
export function pickSelected({ addrs, focus, last }) {
  if (addrs.includes(focus)) return focus;
  if (addrs.includes(last)) return last;
  return addrs.length ? addrs[addrs.length - 1] : null;
}

/**
 * The last-focused value to remember: focus when it is in addrs, else last when it is still in addrs, else null.
 */
export function nextLast({ addrs, focus, last }) {
  if (addrs.includes(focus)) return focus;
  if (addrs.includes(last)) return last;
  return null;
}

/** The command the bar writes under COMMAND_KEY. Throws for an action it does not know. */
export function commandOf({ run, folder, action, selected, at }) {
  if (!ACTIONS.has(action)) throw new Error("unknown action");
  return { run, folder, action, selected, at };
}
