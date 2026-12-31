import assert from 'node:assert/strict'
import { test } from 'node:test'
import { has, LABELS, plan, REPOSITORY, RULESETS } from './settings.mjs'

const good = () => ({
  '': { ...REPOSITORY, owner: { login: 'o', id: 1 } },
  'rulesets?per_page=100': RULESETS.map((r, id) => ({ id: id + 1, name: r.name, target: r.target })),
  'rulesets/1': { ...structuredClone(RULESETS[0]), id: 1, source: 'o/r' }, 'rulesets/2': { ...structuredClone(RULESETS[1]), id: 2 },
  'immutable-releases': { enabled: true }, pages: { build_type: 'workflow' },
  'labels?per_page=100': [...Object.keys(LABELS), 'bug'].map(name => ({ name })),
  'environments/release': { protection_rules: [{ type: 'branch_policy' }], deployment_branch_policy: { protected_branches: false, custom_branch_policies: true } },
})
const ask = (change = () => {}, options) => { const g = good(); change(g); return plan(p => g[p] ?? null, options).map(({ method, path, body }) => ({ method, path, body })) }

test('nothing to do the second time', () => assert.deepEqual(ask(), []))

test('only what differs is changed', () => {
  assert.deepEqual(ask(g => { g[''].allow_merge_commit = true }), [{ method: 'PATCH', path: '', body: { allow_merge_commit: false } }])
  assert.deepEqual(ask(g => { g['rulesets?per_page=100'].pop() }).map(x => x.method + x.path), ['POSTrulesets'])
  assert.deepEqual(ask(g => { g['rulesets/1'].rules.pop() }).map(x => x.method + x.path), ['PUTrulesets/1'])
  assert.deepEqual(ask(g => { g['rulesets/1'].bypass_actors = [{ actor_id: 5 }] }).map(x => x.path), ['rulesets/1'])
  assert.deepEqual(ask(g => { g['rulesets/2'].enforcement = 'disabled' }).map(x => x.path), ['rulesets/2'])
  assert.deepEqual(ask(g => { g['immutable-releases'].enabled = false }).map(x => x.path), ['immutable-releases'])
  assert.deepEqual(ask(g => { delete g.pages }), [], 'no website')
})

test('a yes for releases only when asked for, and it keeps the rule about tags', () => {
  const [x] = ask(undefined, { approve: true })
  assert.equal(x.path, 'environments/release')
  assert.deepEqual(x.body.reviewers, [{ type: 'User', id: 1 }])
  assert.deepEqual(x.body.deployment_branch_policy, { protected_branches: false, custom_branch_policies: true })
})

test('comparing', () => {
  assert(has({ a: 1, b: 2 }, { a: 1 }) && !has({ b: 2 }, { a: 1 }))
  assert(has([{ t: 2 }, { t: 1 }], [{ t: 1 }, { t: 2 }]) && !has([1, 2], [1]))
})
