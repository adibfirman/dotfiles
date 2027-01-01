// Pure helpers of the grid tab. No herdr import: main.js calls them, and test/model.test.mjs tests them.
import { chatWords } from "./chat.js";

// Where the chat of the grid is: "none" (no live grid), "here" (a pane of this tab), "elsewhere" (a pane of another
// tab, for example a normal terminal that became grid with /grid), or "parked" (it runs with no pane).
export function chatPlace(terminal, panes, tab) {
  if (!terminal) return "none";
  const mine = panes.filter((p) => p.terminal === terminal);
  if (!mine.length) return "parked";
  return mine.some((p) => p.tab === tab) ? "here" : "elsewhere";
}

// The folder for the first start of a grid whose space has no run: the folder of the focused terminal of the space,
// else of its first terminal, else the folder of the space.
export function startCwd(space, panes) {
  const tabs = new Set((space?.tabs ?? []).map((tab) => tab.id));
  const mine = panes.filter((p) => tabs.has(p.tab) && p.cwd);
  return (mine.find((p) => p.focused) ?? mine[0])?.cwd ?? space?.folder ?? "";
}

// The arguments of `forge grid` for the "Start a chat" button. The words of the parameter box go after "--": forge keeps
// them, and an empty box makes it forget the kept ones. A saved session keeps its own agent, so it gets no --agent.
export function startArgs(space, { cwd = "", agent = "", session = "", text = "" } = {}) {
  return [
    "grid", "--space", space,
    ...(cwd ? ["--cwd", cwd] : []),
    ...(agent && !session ? ["--agent", agent] : []),
    "--", ...chatWords(text),
  ];
}
