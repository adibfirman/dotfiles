import { test } from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const path = fileURLToPath(new URL('../../../layouts/omarchy.json', import.meta.url))
const layout = JSON.parse(readFileSync(path, 'utf8'))

function find(node, id) {
  if (node.id === id) return node
  for (const child of node.children || []) {
    const hit = find(child, id)
    if (hit) return hit
  }
  return null
}

test('R3: the reviews block sits between forge-runs and omarchy-agents in the sidebar', () => {
  const sidebar = find(layout, 'sidebar')
  assert.ok(sidebar, 'sidebar column exists')
  const mods = sidebar.children.map((c) => c.content && c.content.mod)
  assert.equal(mods.filter((m) => m === 'pr-review').length, 1)
  const at = mods.indexOf('pr-review')
  assert.equal(at, mods.indexOf('forge-runs') + 1)
  assert.equal(at + 1, mods.indexOf('omarchy-agents'))
})
