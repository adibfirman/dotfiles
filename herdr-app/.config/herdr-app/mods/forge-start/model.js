// forge-start: pure helpers for pasting a clipboard image into a forge run. These three helpers are copies of forge-refs:
// PASTE_SCRIPT from forge-refs/main.js:16-28, pasteName from forge-refs/model.js:184-193 (with pad2), and pasteLine from
// forge-refs/model.js:226-229. forge-start does not import from ../forge-refs/.

// Writes the clipboard PNG to the file path in argv. The file is closed and removed again when the write fails.
export const PASTE_SCRIPT = `on run argv
set f to open for access (POSIX file (item 1 of argv)) with write permission
try
set eof f to 0
write (the clipboard as «class PNGf») to f
close access f
on error errMsg number errNum
try
close access f
end try
error errMsg number errNum
end try
end run`;

function pad2(n) {
  return String(n).padStart(2, "0");
}

/** The file name for a pasted image: pasted-YYYYMMDD-HHMMSS.png, from the local time of `date`. */
export function pasteName(date) {
  const day = `${date.getFullYear()}${pad2(date.getMonth() + 1)}${pad2(date.getDate())}`;
  const time = `${pad2(date.getHours())}${pad2(date.getMinutes())}${pad2(date.getSeconds())}`;
  return `pasted-${day}-${time}.png`;
}

/** The path when the copy command exited with code 0, else null. The panel adds a form line only for a path. */
export function pasteLine(code, path) {
  return code === 0 ? path : null;
}
