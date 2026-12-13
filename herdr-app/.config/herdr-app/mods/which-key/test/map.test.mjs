import test from 'node:test'
import assert from 'node:assert/strict'
import { readFileSync, existsSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const here = new URL('.', import.meta.url)
const map = JSON.parse(readFileSync(new URL('../map.json', here), 'utf8'))

const entries = map.groups.flatMap((group) => group.keys)

const byKey = (key) => entries.find((entry) => (entry.keys ?? []).includes(key))

test('R96: f opens the forge-picker mod', () => {
  const entry = byKey('f')
  assert.ok(entry, 'no entry for f')
  assert.equal(entry.command, 'mod.open')
  assert.equal(entry.args.name, 'forge-picker')
})

test('R96: the label of f is "forge (picker)"', () => {
  assert.equal(byKey('f').label, 'forge (picker)')
})

test('R96: the forge-picker folder has mod.json and main.js', () => {
  const name = byKey('f').args.name
  for (const file of ['mod.json', 'main.js']) {
    const path = fileURLToPath(new URL(`../../${name}/${file}`, here))
    assert.ok(existsSync(path), `${path} is missing`)
  }
})

test('] sends toggle-right to forge-runs', () => {
  const entry = byKey(']')
  assert.ok(entry, 'no entry for ]')
  assert.equal(entry.command, 'forge-runs.toggle-right')
})

test('R97: no keystroke appears twice across the groups', () => {
  const seen = new Map()
  for (const group of map.groups) {
    for (const entry of group.keys) {
      for (const key of entry.keys ?? []) {
        assert.ok(!seen.has(key), `${key} is in "${seen.get(key)}" and "${entry.label}"`)
        seen.set(key, entry.label)
      }
    }
  }
})

test('R97: the other App keys keep their commands', () => {
  assert.deepEqual(
    [byKey('g').command, byKey('g').args],
    ['mod.open', { name: 'picker' }],
  )
  assert.equal(byKey('b').command, 'layout.toggle')
  assert.deepEqual(byKey('b').args, { id: 'sidebar' })
  assert.equal(byKey('s').command, 'app.settings')
  assert.equal(byKey('w').mode, 'nav')
})
