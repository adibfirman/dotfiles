// system-monitor: local CPU and memory use as percentages in the top bar, sampled every 5 s on
// macOS and Linux. Each metric is sampled and shown on its own; a failed sample dims the value.
import { View, div, svg } from "gpui-kit";
import { h_flex } from "gpui-base";
import { checking, closeOverlay, exec, hc, home, notify, openOverlay, props, setShared, shared, theme, window } from "herdr";
import { FAILED, colorSource, createGate, initialMetric, linuxCpu, parseMacMem, parseMeminfo, parseTopCpu, reduceAll, segment } from "./sample.js";
import { LABEL, barTitle, btopRunArgs, isOrphan } from "./btop.js";

// The shared record of the open btop window: { id, terminal, metric }.
const KEY = "system-monitor.btop";

// A rejection or a timeout becomes null, which the parsers treat as a failed sample.
const run = (cmd, args) => exec(cmd, args, { timeout: 4000 }).catch(() => null);

export default class SystemMonitor extends View {
  init(_props, cx) {
    // The bar copy of a btop window: no poll, no cleanup.
    if (props()?.overlay) return;
    this.metrics = { cpu: initialMetric(), mem: initialMetric() };
    // The previous Linux /proc/stat reading; linuxCpu needs null, not undefined, for "none yet".
    this.prev = null;
    this.gate = createGate();
    this.openGate = createGate();
    this.poll(cx);
    cx.timer.every(5e3, (cx) => this.poll(cx));
    if (!checking()) this.cleanup(cx);
  }

  // Kills the btop terminals that an earlier header copy left behind. A terminal created after this copy started is not an orphan.
  cleanup(cx) {
    this.startMs = Date.now();
    const before = shared(KEY);
    if (!this.openGate.tryEnter()) return;
    cx.spawn(async (cx) => {
      try {
        let items = [];
        try {
          const r = await hc(["ls", "--json", "--label", LABEL]);
          const list = JSON.parse(r.stdout);
          if (Array.isArray(list)) items = list;
        } catch {}
        for (const item of items) {
          const address = item?.address;
          if (!address) continue;
          let terminal = null;
          try {
            const g = await hc(["get", address, "--json"]);
            terminal = JSON.parse(g.stdout);
          } catch {}
          try {
            if (isOrphan(terminal, this.startMs)) await hc(["kill", address]);
          } catch {}
        }
        if (shared(KEY)?.terminal === before?.terminal) setShared(KEY, null);
      } finally {
        this.openGate.leave();
      }
    });
  }

  // Replaces the btop window with one for `metric`.
  open(metric, cx) {
    if (!this.openGate.tryEnter()) return;
    cx.spawn(async (cx) => {
      try {
        if (await run("btop", ["--version"]) === null) {
          notify({ title: "btop not found", body: "Install it with: brew install btop", level: "warning" });
          return;
        }
        const old = shared(KEY);
        if (old) {
          try { closeOverlay(old.id); } catch {}
          try { await hc(["kill", old.terminal]); } catch {}
        }
        let r = null;
        let address = null;
        try {
          r = await hc(btopRunArgs(metric, home()));
          address = JSON.parse(r.stdout).address;
        } catch {}
        if (!r || r.code !== 0 || !address) {
          notify({ title: "btop did not start", body: String(r?.stderr ?? "").split("\n")[0], level: "error" });
          setShared(KEY, null);
          return;
        }
        const id = openOverlay({
          kind: "window", width: 0.8, height: 0.8,
          layout: { type: "column", children: [
            { type: "block", size: { px: 32 }, content: { mod: "system-monitor", props: { part: "bar", metric, terminal: address } } },
            { type: "block", content: { terminal: address } },
          ] },
        });
        setShared(KEY, { id, terminal: address, metric });
      } finally {
        this.openGate.leave();
      }
    });
  }

  poll(cx) {
    // A tick that arrives while a sample is still running is skipped.
    if (!this.gate.tryEnter()) return;
    cx.spawn(async (cx) => {
      try {
        const platform = window()?.platform;
        const apply = (which, sample) => {
          this.metrics = reduceAll(this.metrics, which, sample);
          cx.notify();
        };
        if (platform === "macos") {
          await Promise.all([
            (async () => apply("cpu", parseTopCpu(await run("top", ["-l", "2", "-n", "0", "-s", "1"]))))(),
            (async () => apply("mem", parseMacMem(await run("sh", ["-c", "vm_stat; sysctl -n hw.memsize"]))))(),
          ]);
        } else if (platform === "linux") {
          await Promise.all([
            (async () => {
              const r = linuxCpu(await run("cat", ["/proc/stat"]), this.prev);
              this.prev = r.prev;
              apply("cpu", r.sample);
            })(),
            (async () => apply("mem", parseMeminfo(await run("cat", ["/proc/meminfo"]))))(),
          ]);
        } else {
          apply("cpu", FAILED);
          apply("mem", FAILED);
        }
      } finally {
        this.gate.leave();
        cx.notify();
      }
    });
  }

  bar(t) {
    const p = props();
    return h_flex().id("sm-bar").size_full().px(14).gap(10).items_center().bg(t.chrome).border_b(1).border_color(t.border).text_size(12.5)
      .child(div().font_semibold().child(barTitle(p.metric)))
      .child(div().flex_1().min_w(0).truncate().text_color(t.dim).child("q quits"))
      .child(div().id("sm-close").w(26).h(26).flex_none().flex().items_center().justify_center().rounded(6).text_color(t.muted).cursor_pointer()
        .hover((s) => s.bg(t.hover).text_color(t.foreground)).tooltip("Close")
        .on_mouse_down("left", (e, cx) => cx.stop_propagation())
        .on_click((_e, cx) => {
          if (shared(KEY)?.terminal === p.terminal) setShared(KEY, null);
          closeOverlay(p.overlay);
          cx.spawn(async () => { try { await hc(["kill", p.terminal]); } catch {} });
        })
        .child(svg("mods/omarchy-chrome/x.svg").size(14).flex_none()));
  }

  render() {
    const t = theme();
    if (props()?.part === "bar") return this.bar(t);
    const { cpu, mem } = this.metrics;
    const seg = (m, label, metric) => div().id(metric).flex_none().whitespace_nowrap().text_color(colorSource(m, t.dim)).cursor_pointer()
      .on_mouse_down("left", (_e, cx) => cx.stop_propagation())
      .on_click((_e, cx) => this.open(metric, cx))
      .child(segment(label, m));
    return h_flex().id("root").size_full().items_center().justify_center().bg(t.chrome).overflow_hidden()
      .px(10).gap(10).text_size(11)
      .child(seg(cpu, "CPU", "cpu"))
      .child(div().flex_none().text_color(t.border).child("│"))
      .child(seg(mem, "MEM", "mem"));
  }
}
