import assert from 'node:assert/strict'
import { test } from 'node:test'
import { areasOf, goodBranch, obstacles, onlyLab, onlyText, parseTitle, riskOf, riskOfFile } from './pr.mjs'

const files = (...names) => names.map(filename => ({ filename }))

test('titles', () => {
  assert.deepEqual(parseTitle('feat(terminal)!: split tabs'), { type: 'feat', scope: 'terminal', breaking: true, text: 'split tabs' })
  assert.equal(parseTitle('fix: x').breaking, false)
  for (const bad of ['Fix five findings', 'fix:x', 'fix : x', 'wip: x', 'fix: ', 'fix(): x']) assert.equal(parseTitle(bad), null, bad)
})

test('branches', () => {
  for (const b of ['fix/x', 'claude/x', 'dependabot/npm/x']) assert(goodBranch(b), b)
  for (const b of ['x', 'fix', 'fix/', 'main']) assert(!goodBranch(b), b)
})

test('risk by file', () => {
  for (const f of ['.github/workflows/build.yml', '.github/scripts/pr.mjs', '.gitleaksignore', '.codex/x', 'packaging/release/tag.sh', 'Makefile', 'AGENTS.md', 'CHANGELOG.md',
    'docs/RELEASING.md', 'docs/CNAME', 'internal/connection/ssh.go', 'internal/vault/vault_test.go', 'internal/app/services.go', 'internal/app/hostkeys.go', 'relay/index.js']) assert.equal(riskOfFile(f), 'high', f)
  for (const f of ['frontend/src/App.tsx', 'go.mod', 'internal/files/transfer.go', 'internal/files/transfer_test.go', 'something/new.txt', 'docs/x.html', 'docs/a/b.md', 'frontend/README.md']) assert.equal(riskOfFile(f), 'medium', f)
  for (const f of ['README.md', 'docs/FEATURES.md', 'docs/pictures/a.png', '.github/ISSUE_TEMPLATE/bug_report.md']) assert.equal(riskOfFile(f), 'low', f)
})

test('risk of all of it', () => {
  assert.equal(riskOf([]), 'high')
  assert.equal(riskOf(files('README.md')), 'low')
  assert.equal(riskOf(files('README.md', 'frontend/src/App.tsx')), 'medium')
  assert.equal(riskOf(files('README.md', 'Makefile')), 'high')
  assert.equal(riskOf([{ filename: 'docs/x.md', previous_filename: 'internal/vault/vault.go' }]), 'high', 'moved away')
  assert(onlyText(files('docs/FEATURES.md')) && !onlyText(files('docs/FEATURES.md', 'go.mod')))
  assert.deepEqual(areasOf(files('frontend/package.json', 'docs/x.md')), ['interface', 'docs', 'dependencies'])
})

test('containers of the lab', () => {
  const lab = (...names) => onlyLab(names.map(filename => ({ filename, status: 'modified' })))
  assert(lab('test/lab/Dockerfile', 'test/lab/compose.yaml'))
  for (const f of ['test/ci/Dockerfile', 'test/lab/start.sh', 'frontend/package-lock.json', 'go.sum']) assert(!lab('test/lab/Dockerfile', f), f)
  assert(!onlyLab([]) && !onlyLab([{ filename: 'test/lab/Dockerfile', status: 'added' }]))
})

test('merging', () => {
  const sha = 'a'.repeat(40), home = { full_name: 'o/r' }
  const good = () => ({
    pr: { state: 'open', draft: false, title: 'docs: x', mergeable: true, user: { login: 'o' }, base: { ref: 'main', repo: home }, head: { sha, repo: home } },
    risk: 'low', openThreads: 0, owner: 'o',
    runs: ['build.yml', 'codacy.yml', 'devskim.yml'].map((f, id) => ({ id, path: `.github/workflows/${f}`, event: 'pull_request', head_sha: sha, conclusion: 'success' })),
    checks: [{ id: 1, name: 'passed', app: { slug: 'github-actions' }, conclusion: 'success' }, { id: 2, name: 'macos', conclusion: 'skipped' }, { id: 4, name: 'Title', conclusion: 'success' }, { id: 3, name: 'Title', conclusion: 'failure' }],
  })
  assert.deepEqual(obstacles(good()), [])
  for (const [name, change] of Object.entries({
    draft: x => { x.pr.draft = true }, closed: x => { x.pr.state = 'closed' }, 'another base': x => { x.pr.base.ref = 'x' },
    fork: x => { x.pr.head.repo = { full_name: 'e/r' } }, 'a deleted fork': x => { x.pr.head.repo = null }, stranger: x => { x.pr.user.login = 'e' },
    medium: x => { x.risk = 'medium' }, title: x => { x.pr.title = 'x' }, conflict: x => { x.pr.mergeable = false }, 'not known yet': x => { x.pr.mergeable = null },
    conversation: x => { x.openThreads = 1 }, changes: x => { x.pr.changesRequested = true },
    'build not begun': x => { x.runs.shift() }, 'only started by hand': x => { x.runs[0].event = 'workflow_dispatch' }, 'another commit': x => { x.runs[0].head_sha = 'b' },
    'a newer one runs': x => { x.runs.push({ ...x.runs[0], id: 9, conclusion: null }) }, 'no result': x => { x.checks.shift() },
    'a check that is not ours': x => { x.checks[0].app.slug = 'other' }, running: x => { x.checks.push({ id: 5, name: 'CodeQL', status: 'in_progress', conclusion: null }) }, failed: x => { x.checks.push({ id: 5, name: 'CodeQL', conclusion: 'failure' }) },
    'failed again': x => { x.checks.push({ id: 5, name: 'Title', conclusion: 'failure' }) },
  })) {
    const x = good()
    change(x)
    assert.equal(obstacles(x).length > 0, true, name)
  }
})
