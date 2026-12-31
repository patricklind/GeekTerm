// Compares the settings of the repository on GitHub with what is written here.
//
//	node .github/scripts/settings.mjs                    only shows the differences
//	node .github/scripts/settings.mjs --apply            makes them as written here
//	node .github/scripts/settings.mjs --approve-releases the owner must say yes to each release
//
// It uses the login of gh, and changes nothing that is not named here. It can
// be run any number of times. See docs/CI-CD.md.
import { execFileSync } from 'node:child_process'
import { pathToFileURL } from 'node:url'
import { TYPES } from './pr.mjs'

const ACTIONS = 15368 // the app GitHub Actions: nobody else can report "passed"

export const REPOSITORY = {
  allow_squash_merge: true, allow_merge_commit: false, allow_rebase_merge: false,
  squash_merge_commit_title: 'PR_TITLE', squash_merge_commit_message: 'COMMIT_MESSAGES',
  allow_auto_merge: true, allow_update_branch: true, delete_branch_on_merge: true,
}

// Nobody is let past these, the owner too. In an emergency the owner turns one
// off under Settings > Rules, which everybody can see.
export const RULESETS = [
  {
    name: 'main', target: 'branch', enforcement: 'active', bypass_actors: [],
    conditions: { ref_name: { include: ['~DEFAULT_BRANCH'], exclude: [] } },
    rules: [
      { type: 'deletion' }, { type: 'non_fast_forward' },
      { type: 'pull_request', parameters: {
        required_approving_review_count: 0, // one person cannot approve their own
        dismiss_stale_reviews_on_push: true, require_code_owner_review: false, require_last_push_approval: false,
        required_review_thread_resolution: true, allowed_merge_methods: ['squash'],
      } },
      // Not strict: every merge would make all other pull requests start again.
      { type: 'required_status_checks', parameters: {
        strict_required_status_checks_policy: false, do_not_enforce_on_create: false,
        required_status_checks: [{ context: 'passed', integration_id: ACTIONS }],
      } },
    ],
  },
  {
    name: 'versions', target: 'tag', enforcement: 'active', bypass_actors: [],
    conditions: { ref_name: { include: ['refs/tags/v*'], exclude: [] } },
    rules: [{ type: 'deletion' }, { type: 'non_fast_forward' }, { type: 'update' }],
  },
]

export const LABELS = {
  'risk: low': '2da44e', 'risk: medium': 'bf8700', 'risk: high': 'cf222e', breaking: 'cf222e',
  ...Object.fromEntries(TYPES.map(t => [`type: ${t}`, '57606a'])),
  ...Object.fromEntries(['interface', 'core', 'packaging', 'ci', 'docs', 'dependencies'].map(a => [`area: ${a}`, '0969da'])),
}

// Everything in wanted is in current. GitHub adds fields of its own.
export function has(current, wanted) {
  if (Array.isArray(wanted)) return Array.isArray(current) && current.length === wanted.length && wanted.every(w => current.some(c => has(c, w)))
  if (wanted && typeof wanted === 'object') return !!current && typeof current === 'object' && Object.keys(wanted).every(k => has(current[k], wanted[k]))
  return current === wanted
}

// get(path) gives what GitHub says, or null if there is no such thing.
export function plan(get, { approve = false } = {}) {
  const todo = []
  const add = (what, method, path, body) => todo.push({ what, method, path, body })
  const now = get('')
  const wrong = Object.keys(REPOSITORY).filter(k => now[k] !== REPOSITORY[k])
  if (wrong.length) add(wrong.map(k => `${k}: ${now[k]} -> ${REPOSITORY[k]}`).join('\n  '), 'PATCH', '', Object.fromEntries(wrong.map(k => [k, REPOSITORY[k]])))

  const sets = get('rulesets?per_page=100') ?? []
  for (const r of RULESETS) {
    const id = sets.find(s => s.name === r.name && s.target === r.target)?.id
    if (!id) add(`new rules for ${r.name}: ${r.rules.map(x => x.type).join(', ')}`, 'POST', 'rulesets', r)
    else if (!has(get(`rulesets/${id}`), r)) add(`the rules for ${r.name} differ`, 'PUT', `rulesets/${id}`, r)
  }

  if (!get('immutable-releases')?.enabled) add('the files of a published release can be changed -> they cannot', 'PUT', 'immutable-releases')
  const site = get('pages')
  if (site && site.build_type !== 'workflow') add(`the website is made by: ${site.build_type} -> workflow`, 'PUT', 'pages', { build_type: 'workflow' })

  const labels = new Set((get('labels?per_page=100') ?? []).map(l => l.name))
  for (const [name, color] of Object.entries(LABELS)) if (!labels.has(name)) add(`new label "${name}"`, 'POST', 'labels', { name, color })

  if (approve) {
    const env = get('environments/release')
    const rule = env.protection_rules.find(r => r.type === 'required_reviewers')
    if (!rule) {
      add(`each release waits for ${now.owner.login}`, 'PUT', 'environments/release', {
        reviewers: [{ type: 'User', id: now.owner.id }], prevent_self_review: false,
        wait_timer: env.protection_rules.find(r => r.type === 'wait_timer')?.wait_timer ?? 0, deployment_branch_policy: env.deployment_branch_policy,
      })
    }
  }
  return todo
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const args = process.argv.slice(2), known = ['--apply', '--approve-releases']
  if (args.some(a => !known.includes(a))) { console.error(`use: ${known.join(' ')}`); process.exit(2) }
  const run = (more, input) => execFileSync('gh', ['api', ...more], { encoding: 'utf8', input, stdio: ['pipe', 'pipe', 'pipe'] })
  const url = path => `repos/{owner}/{repo}${path && '/' + path}`
  const get = path => {
    try { return JSON.parse(run([url(path)])) } catch (e) {
      if (String(e.stderr).includes('HTTP 404')) return null
      throw new Error(`${path}: ${e.stderr || e.message}`)
    }
  }
  const options = { approve: args.includes('--approve-releases') }
  const todo = plan(get, options)
  for (const t of todo) console.log(`- ${t.what}`)
  if (!todo.length) console.log('Everything is as it should be.')
  else if (!args.includes('--apply')) console.log(`\n${todo.length} differences. Nothing was changed; --apply does it.`)
  else {
    for (const t of todo) {
      try { run(['-X', t.method, url(t.path), ...(t.body ? ['--input', '-'] : [])], t.body && JSON.stringify(t.body)) } catch (e) {
        console.error(`Not done: ${t.what}\n  ${e.stderr}`)
        process.exitCode = 1
      }
    }
    const left = plan(get, options)
    console.log(left.length ? `\nStill different:\n${left.map(t => `- ${t.what}`).join('\n')}` : '\nDone, and read again from GitHub.')
    if (left.length) process.exitCode = 1
  }
}
