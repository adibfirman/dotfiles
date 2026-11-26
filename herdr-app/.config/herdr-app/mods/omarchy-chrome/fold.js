// Pure fold helpers for the sidebar sections. The saved state is { [id]: true } for folded sections only.

export const FOLD_KEY = "sidebar.folded";
export const SECTIONS = { spaces: 2, runs: 1, reviews: 1, agents: 2 };
export const FOLDED_PX = 40;

export const isFolded = (state, id, narrow) => !narrow && state?.[id] === true;

export function toggled(state, id) {
  const next = { ...state };
  if (next[id] === true) delete next[id];
  else next[id] = true;
  return next;
}

export const chevronName = (folded) => (folded ? "chevron-right" : "chevron-down");

// One op per section whose size differs from the wanted size. Equal sizes give no op, so a resize loop cannot start.
export function heightOps(sizes, state, narrow) {
  const ops = [];
  for (const id of Object.keys(SECTIONS)) {
    const size = sizes?.[id];
    if (isFolded(state, id, narrow)) {
      if (size?.px !== FOLDED_PX) ops.push({ id, px: FOLDED_PX });
    } else if (size?.weight !== SECTIONS[id]) ops.push({ id, weight: SECTIONS[id] });
  }
  return ops;
}
