export async function closeSafely(command, args, api) {
  if (!['tab.close', 'pane.close', 'terminal.kill'].includes(command)) return;
  const focus = api.focused();
  const panes = api.panes();
  const pane = command === 'pane.close'
    ? panes.find(p => p.pane === (args.pane ?? focus?.pane))
    : command === 'terminal.kill' ? panes.find(p => p.terminal === args.terminal) : null;
  const tab = command === 'tab.close' ? args.id ?? focus?.tab : pane?.tab;
  const space = api.spaces().find(s => s.tabs.some(t => t.id === tab));
  const target = command === 'tab.close' ? { id: tab }
    : command === 'pane.close' ? { pane: pane?.pane } : { terminal: args.terminal };
  if (command === 'terminal.kill' && !pane) {
    if (args.terminal) {
      try { await api.command(command, target); }
      catch (error) { api.notify({ title: 'Could not stop agent', body: String(error), level: 'error' }); }
    }
    return;
  }
  if (!space || (command === 'pane.close' && !pane)) return;
  const tabPanes = panes.filter(p => p.tab === tab);
  const last = space.tabs.length === 1 && (command === 'tab.close' || tabPanes.length === 1);
  if (last) {
    api.confirmCloseSpace(space);
    return;
  }
  try {
    const current = api.spaces().find(s => s.id === space.id);
    if (!current?.tabs.some(t => t.id === tab)) return;
    if (pane && !api.panes().some(p => p.pane === pane.pane && p.tab === tab)) return;
    await api.command(command, target);
  } catch (error) {
    api.notify({ title: 'Could not close safely', body: String(error), level: 'error' });
  }
}
