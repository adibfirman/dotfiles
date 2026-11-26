// Pure math of the 'Go to…' picker frame. No imports, so node can load it in tests.

export const LIST_MAX = 320;

// Arrow keys move the selection and wrap. Any other key, or an empty list, gives null.
export function moveAt(key, at, count) {
  if (count <= 0) return null;
  if (key === "down") return (at + 1) % count;
  if (key === "up") return (at + count - 1) % count;
  return null;
}

// One continuous strip: each row at a fixed y. The scroll moves only as far as it takes
// to keep the selected row in view.
export function layoutStrip(heights, selIndex, scroll, listHeight) {
  const tops = [];
  let y = 0;
  heights.forEach((h) => {
    tops.push(y);
    y += h;
  });
  const total = y;
  const height = Math.min(LIST_MAX, listHeight ?? LIST_MAX);
  const fixed = total > height;
  const maxScroll = Math.max(0, total - height);
  let next = Math.max(0, Math.min(scroll, maxScroll));
  if (selIndex >= 0) {
    if (tops[selIndex] < next) next = tops[selIndex];
    if (tops[selIndex] + heights[selIndex] > next + height) next = tops[selIndex] + heights[selIndex] - height;
  }
  return { tops, total, height, fixed, maxScroll, scroll: next };
}

// The selection follows the wheel, so the next frame does not scroll back to it.
export function followWheel(at, scroll, height, items) {
  while (at < items.length - 1 && items[at].top < scroll) at++;
  while (at > 0 && items[at].top + items[at].h > scroll + height) at--;
  return at;
}

export function rowVisible(fixed, top, h, scroll, height) {
  return !fixed || (top + h > scroll && top < scroll + height);
}
