// Both settings hosts must invalidate in-flight work, even if the user
// switches back before the underlying dialog renders again.
const SIMPLE = "agent-usage.simpleMode";
const REVISION = "agent-usage.modeRevision";
export const simpleMode = shared => shared(SIMPLE) === true;
export const modeRevision = shared => Number(shared(REVISION)) || 0;

export function toggleMode(shared, setShared) {
  setShared(REVISION, modeRevision(shared) + 1);
  setShared(SIMPLE, !simpleMode(shared));
}
