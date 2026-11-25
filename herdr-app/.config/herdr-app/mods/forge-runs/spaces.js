/**
 * The Spaces tab's terminal trees, one tree per run folder.
 *
 * A tree is null, a leaf { terminal: "<address>" }, or a container
 * { type: "row" | "column", children: [node, ...] } with at least 2 children.
 * Every function here is pure: it returns new values and never changes its input.
 */

/** The label key that marks a terminal as belonging to a run. */
export const LABEL_KEY = "forge.spaces";

/** The label value for a run folder. Two runs never share it. */
export function labelOf(run) {
  return "forge.spaces=" + run;
}

/** The key that stores one tree: the run and its folder. */
export function treeKey(run, folder) {
  return run + "\n" + folder;
}

/** The arguments for `hc run` that start one terminal in a run folder. */
export function runArgs(run, folder) {
  return ["run", "--bg", "--json", "--no-notify", "--outlive-parent", "--keep", "--label", labelOf(run), "--cwd", folder];
}

/**
 * The address from the stdout of `hc run`.
 * Throws "hc run gave no address" when the output is not JSON or has no address.
 */
export function addressOf(stdout) {
  let v;
  try {
    v = JSON.parse(stdout);
  } catch {
    throw new Error("hc run gave no address");
  }
  if (v && typeof v.address === "string" && v.address) return v.address;
  throw new Error("hc run gave no address");
}

function isLeaf(node) {
  return typeof node?.terminal === "string";
}

/** The addresses of all leaves in a tree, in order. Empty for null. */
export function addrsOf(tree) {
  if (!tree) return [];
  if (isLeaf(tree)) return [tree.terminal];
  return tree.children.flatMap(addrsOf);
}

/**
 * A new tree with one terminal added.
 * how "new" appends to the root. how "right" or "down" splits the selected leaf
 * into a row or a column. A selected address that is not in the tree falls back to "new".
 */
export function addTerminal(tree, selected, how, addr) {
  const leaf = { terminal: addr };
  if (!tree) return leaf;
  if (how === "new" || !addrsOf(tree).includes(selected)) {
    if (tree.type === "row") return { type: "row", children: [...tree.children, leaf] };
    return { type: "row", children: [tree, leaf] };
  }
  const type = how === "right" ? "row" : "column";
  return splitAt(tree, selected, type, leaf);
}

function splitAt(node, selected, type, leaf) {
  if (isLeaf(node)) {
    return node.terminal === selected ? { type, children: [node, leaf] } : node;
  }
  const children = [];
  for (const child of node.children) {
    if (isLeaf(child) && child.terminal === selected && node.type === type) {
      children.push(child, leaf);
    } else {
      children.push(splitAt(child, selected, type, leaf));
    }
  }
  return { type: node.type, children };
}

/**
 * Keeps only the leaves that pass `keepFn`. A container with one child becomes that child.
 * A container with no child is removed. An empty result is null.
 */
function keep(node, keepFn) {
  if (!node || typeof node !== "object") return null;
  if (isLeaf(node)) return keepFn(node.terminal) ? node : null;
  if (!Array.isArray(node.children)) return null;
  const children = node.children.map((c) => keep(c, keepFn)).filter(Boolean);
  if (children.length === 0) return null;
  if (children.length === 1) return children[0];
  return { type: node.type, children };
}

/** A new tree without the leaf for `addr`. The other leaves stay. */
export function removeAddr(tree, addr) {
  return keep(tree, (a) => a !== addr);
}

/** A new tree that keeps only the leaves whose address is in `live`. */
export function pruneDead(tree, live) {
  const set = new Set(live);
  return keep(tree, (a) => set.has(a));
}

/**
 * The saved trees from the stored string, each pruned by `live`.
 * Trees with no live leaf are dropped. Bad JSON gives {}.
 */
export function parseTrees(raw, live) {
  let obj;
  try {
    obj = JSON.parse(raw);
  } catch {
    return {};
  }
  if (!obj || typeof obj !== "object" || Array.isArray(obj)) return {};
  const set = new Set(live);
  const out = {};
  for (const [key, tree] of Object.entries(obj)) {
    const pruned = keep(tree, (a) => set.has(a));
    if (pruned) out[key] = pruned;
  }
  return out;
}

/**
 * The layout block for a tree. `leaf(addr)` gives the block for one terminal.
 * A container gets a gap of 6 and a weight of 1. null gives null.
 */
export function toLayout(tree, leaf) {
  if (!tree) return null;
  if (isLeaf(tree)) return leaf(tree.terminal);
  return { type: tree.type, gap: 6, size: { weight: 1 }, children: tree.children.map((c) => toLayout(c, leaf)) };
}

/**
 * The folders of a run from `forge runs`.
 * A run with repos gives each repo's worktree. A workspace root has no git, so it gives [].
 * Any other run gives its worktree, when it has one.
 */
export function foldersOf(f) {
  if (Array.isArray(f?.repos) && f.repos.length) return f.repos.map((r) => r?.worktree).filter(Boolean);
  if (f?.mode === "workspace") return [];
  return f?.worktree ? [f.worktree] : [];
}

/** The folder to show: `picked` when the run has it, else the first folder, else null. */
export function folderOf(f, picked) {
  const list = foldersOf(f);
  if (list.includes(picked)) return picked;
  return list[0] ?? null;
}

/** The addresses of the live terminals that carry this run's label. */
export function ownedBy(terminals, run) {
  return (terminals ?? []).filter((t) => t.state === "live" && t.labels?.[LABEL_KEY] === run).map((t) => t.address);
}

/**
 * The addresses of live terminals whose run is not in `runs`.
 * A terminal without a run label is never listed.
 */
export function orphans(terminals, runs) {
  const known = new Set(runs);
  return (terminals ?? [])
    .filter((t) => t.state === "live" && typeof t.labels?.[LABEL_KEY] === "string" && !known.has(t.labels[LABEL_KEY]))
    .map((t) => t.address);
}

/**
 * The branch text of a run row. A workspace run shows its repos: the one branch they all share, or
 * `workspace · <n> branches` when they differ, and the run branch only when no repo has one (else `workspace`).
 * Any other run shows its run branch, or `none` when it has none.
 */
export function branchText(run, none) {
  if (run.mode !== "workspace") return run.branch || none;
  const branches = new Set((run.repos ?? []).map((r) => r.branch).filter(Boolean));
  if (branches.size === 0) return run.branch || "workspace";
  if (branches.size === 1) return [...branches][0];
  return `workspace · ${branches.size} branches`;
}

/**
 * The tooltip lines for a workspace run whose repos are on 2 or more branches: `<repo>: <branch>` per repo, at most 12
 * lines and then `+<k> more`. Empty for any other run, and for a workspace whose repos share one branch.
 */
export function branchLines(run) {
  if (run.mode !== "workspace") return [];
  const repos = run.repos ?? [];
  const branches = new Set(repos.map((r) => r.branch).filter(Boolean));
  if (branches.size < 2) return [];
  const lines = repos.slice(0, 12).map((r) => `${r.name}: ${r.branch || "no branch"}`);
  if (repos.length > 12) lines.push(`+${repos.length - 12} more`);
  return lines;
}
