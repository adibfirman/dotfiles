// forge-close: cmd-escape closes one forge overlay per press, the top one first (keys.json: "cmd-escape": "mod.open:forge-close").
// A key can only run a command, so the key opens this tiny overlay, which acts once and closes itself:
//   - a forge dialog is open over the run window (shared "forge.peek": a terminal peek, or the output of a finished
//     node): close it, so the run window with its chat shows again;
//   - else a run window is open: close it like its ×, and remember it in shared "forge.lastWindow";
//   - none is open: ask the sidebar (forge-runs) to open the last one again, through shared "forge.open".
import { View, div } from "gpui-kit";
import { props, shared, setShared, closeOverlay } from "herdr";

// Closes an overlay that may be closed already.
function closeQuietly(id) {
  try {
    closeOverlay(id);
  } catch {
    // already closed
  }
}

export default class ForgeClose extends View {
  init() {
    const peek = shared("forge.peek");
    const win = shared("forge.window");
    if (peek?.id) {
      closeQuietly(peek.id);
      setShared("forge.peek", null);
    } else if (win?.id) {
      closeQuietly(win.id);
      setShared("forge.lastWindow", { run: win.run, tab: win.tab ?? "graph" });
      setShared("forge.window", null);
      setShared("forge.closed", (shared("forge.closed") ?? 0) + 1);
    } else {
      const last = shared("forge.lastWindow");
      if (last?.run) setShared("forge.open", { dir: last.run, tab: last.tab ?? "graph", at: Date.now() });
    }
    const me = props()?.overlay;
    if (me) closeOverlay(me);
  }

  render() {
    return div();
  }
}
