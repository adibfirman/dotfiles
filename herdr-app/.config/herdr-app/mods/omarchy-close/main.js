// Safe tab/pane close controller: confirms closing the last tab and parks Forge Chat terminals.
import { View, div } from "gpui-kit";
import { spaces, panes, terminals, focused, run, openOverlay, notify, nextCommand, shared, setShared } from "herdr";
import { closeSafely } from "./safe-close.js";

export default class OmarchyClose extends View {
  init(_props, cx) {
    cx.spawn(async (cx) => {
      const api = {
        spaces, panes, terminals, focused, notify,
        command: (command, args) => run(command, args),
        confirmCloseSpace: (space) => openOverlay({
          mod: "omarchy-dialog",
          kind: "dialog",
          frame: "none",
          width: 420,
          height: space.name ? 150 : 130,
          props: {
            mode: "confirm",
            title: "Close space?",
            detail: space.name,
            command: { name: "space.close", args: { id: space.id, confirmed: true } },
          },
        }),
      };
      for (;;) {
        const command = await nextCommand();
        if (command === "pane" || command === "tab") {
          await closeSafely(`${command}.close`, {}, api);
        } else if (command === "process") {
          while (shared("omarchy-close.requests")?.length) {
            const [request, ...rest] = shared("omarchy-close.requests");
            setShared("omarchy-close.requests", rest);
            await closeSafely(request.command, request.args, api);
          }
        }
        cx.notify();
      }
    });
  }
  render() { return div().size_full(); }
}
