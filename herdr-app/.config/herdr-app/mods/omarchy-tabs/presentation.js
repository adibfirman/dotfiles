import { layout, panes, shared, setShared } from "herdr";
import { herdr } from "./backstage.js";
import { localId, qualifyAddress } from "./identity.js";

export const PRESENTATION_KEY = "chat.presentation";

export function findNode(node, id) {
  if (node?.id === id) return node;
  for (const child of node?.children ?? []) {
    const found = findNode(child, id);
    if (found) return found;
  }
  return null;
}

export function currentPresentation() {
  return shared(PRESENTATION_KEY) ?? null;
}

export function presentationPane(meta, all) {
  if (!meta?.owner_tab || !meta?.owner_pane || !meta?.terminal) return null;
  const matches = all.filter((p) => p.terminal && localId(p.tab) === localId(meta.owner_tab)
    && localId(p.pane) === localId(meta.owner_pane)
    && p.terminal === qualifyAddress(meta.terminal, p.tab));
  return matches.length === 1 ? matches[0] : null;
}

export async function openChat(target, extra = {}) {
  // Reject stale or mismatched targets before changing any local UI.
  if (!panes().some((p) => p.pane === target.pane && p.tab === target.tab && p.terminal === target.terminal))
    throw new Error("This terminal pane is no longer available");
  const current = layout();
  if (!presentationLayoutReady(current)) throw new Error("Select the updated Chat layout first");
  const meta = {
    ...extra,
    presentation: true,
    terminal: localId(target.terminal),
    owner_tab: localId(target.tab),
    owner_pane: localId(target.pane),
  };
  setShared(PRESENTATION_KEY, meta);
  await herdr("layout.select", { stack: "conversation-view", child: "conversation-page" });
  await herdr("chat.focus", {});
  return { pane: target.pane };
}

export async function showTerminal(target) {
  await herdr("layout.select", { stack: "conversation-view", child: "main" });
  if (target && panes().some((p) => p.pane === target.pane && p.tab === target.tab && p.terminal === target.terminal))
    await herdr("pane.focus", { pane: target.pane });
}

export function pageMeta(page) {
  if (!page) return null;
  if (page.id === "conversation-page") return currentPresentation();
  return page?.children?.find((child) => child.content?.mod === "chat")?.content?.props ?? null;
}

export function activePage(tree) {
  const stack = findNode(tree, "conversation-view");
  return stack?.children?.find((child) => child.id === stack.active);
}

export function presentationVisible(tree = layout(), owner = null) {
  const meta = pageMeta(activePage(tree));
  return presentationLayoutReady(tree) && Boolean(meta?.presentation)
    && (!owner || (localId(meta.owner_tab) === localId(owner.owner_tab)
      && localId(meta.owner_pane) === localId(owner.owner_pane)
      && localId(meta.terminal) === localId(owner.terminal)));
}

export function presentationLayoutReady(tree) {
  return Boolean(findNode(tree, "conversation-view") && findNode(tree, "conversation-page") && findNode(tree, "conversation-chat") && findNode(tree, "conversation-header"));
}
