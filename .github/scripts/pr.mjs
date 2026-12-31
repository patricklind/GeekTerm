// Judges pull requests: how risky one is, whether its title can be used, and
// whether GitHub may merge it by itself. Started by pull-request.yml, merge.yml
// and build.yml. The first two always run the copy on main, never the one in
// the pull request. See docs/CI-CD.md.
import { execFileSync } from 'node:child_process'
import { appendFileSync } from 'node:fs'
import { pathToFileURL } from 'node:url'

export const TYPES = ['feat', 'fix', 'perf', 'refactor', 'docs', 'test', 'ci', 'build', 'chore', 'security', 'revert']

export function parseTitle(title) {
  const m = /^([a-z]+)(?:\(([a-z0-9 ,./-]+)\))?(!)?: (\S.*)$/.exec(title)
  return m && TYPES.includes(m[1]) ? { type: m[1], scope: m[2], breaking: !!m[3], text: m[4] } : null
}

const BRANCHES = /^(feature|feat|fix|hotfix|security|refactor|perf|test|docs|chore|ci|release|dependabot|claude)\/./
export const goodBranch = name => BRANCHES.test(name)

// Rules that people and programs follow here, and what a mistake in would reach
// everybody who has GeekTerm, or the secrets of those who use it.
const HIGH = [
  /^\.github\/(?!ISSUE_TEMPLATE\/)/, /^packaging\//, /^scripts\//, /^relay\//, /^Makefile$/, /^\.[^/]*$/, /^\.(?!github\/)[^/]+\//,
  /^(AGENTS|CLAUDE|VERSION|SECURITY)\.md$/, /^CHANGELOG\.md$/, /^docs\/(RELEASING|SECURITY-ARCHITECTURE|CI-CD|BRANCHING-STRATEGY)\.md$/, /^docs\/CNAME$/,
  /^internal\/(cloud|connection|credentials|keys|process|security|sshconfig|update|vault)\//,
  /^internal\/app\/(agent|cloud|credential|hostkey|key|lock|login|proxies|services|sync|update|vault)[^/]*\.go$/,
]
const TEXT = [/^(README|TODO|CONTRIBUTING)\.md$/, /^docs\/[^/]+\.md$/, /^docs\/pictures\/[^/]+\.(png|jpg|svg)$/, /^\.github\/ISSUE_TEMPLATE\//]
// The containers that the lab tests talk to. They hold no secret, and nothing in
// them becomes a part of GeekTerm. All other libraries take part in making the
// program or run where it is made, so a person looks at those.
const LAB = /^test\/lab\/([^/]*Dockerfile|compose\.yaml)$/
export const onlyLab = files => files.length > 0 && files.every(f => LAB.test(f.filename) && f.status === 'modified')

export const riskOfFile = f => HIGH.some(r => r.test(f)) ? 'high' : TEXT.some(r => r.test(f)) ? 'low' : 'medium'

// What is not known counts as medium, and no files at all as high.
export function riskOf(files) {
  const names = files.flatMap(f => f.previous_filename ? [f.filename, f.previous_filename] : [f.filename])
  const found = names.map(riskOfFile)
  return !found.length || found.includes('high') ? 'high' : found.includes('medium') ? 'medium' : 'low'
}

export const onlyText = files => riskOf(files) === 'low'

const AREAS = { interface: /^frontend\//, core: /^(internal|cmd)\//, packaging: /^packaging\//, ci: /^(\.github|test|scripts)\/|^Makefile$/, docs: /\.md$|^docs\//, dependencies: /^go\.(mod|sum)$|package(-lock)?\.json$/ }
export const areasOf = files => Object.keys(AREAS).filter(a => files.some(f => AREAS[a].test(f.filename)))

// Why GitHub may not merge it by itself. Nothing means that it may.
export function obstacles({ pr, risk, runs, checks, openThreads, owner }) {
  const no = []
  if (pr.state !== 'open' || pr.draft) no.push('it is a draft or closed')
  if (pr.base.ref !== 'main') no.push('it is not for main')
  if (pr.head.repo?.full_name !== pr.base.repo.full_name) no.push('it comes from a fork')
  if (![owner, 'dependabot[bot]'].includes(pr.user.login)) no.push(`${pr.user.login} is not the owner or Dependabot`)
  if (risk !== 'low') no.push(`the risk is ${risk}`)
  if (!parseTitle(pr.title)) no.push('the title has no type')
  if (pr.mergeable !== true) no.push('it has a conflict, or GitHub does not know yet')
  if (openThreads) no.push(`${openThreads} conversations are open`)
  if (pr.changesRequested) no.push('changes are requested')
  // Named, as one that has not begun yet would not be missed otherwise.
  for (const file of ['build.yml', 'codacy.yml', 'devskim.yml']) {
    const last = runs.filter(r => r.path === `.github/workflows/${file}` && r.event === 'pull_request' && r.head_sha === pr.head.sha).sort((a, b) => b.id - a.id)[0]
    if (last?.conclusion !== 'success') no.push(`${file} has not passed`)
  }
  if (!checks.some(c => c.name === 'passed' && c.app?.slug === 'github-actions' && c.conclusion === 'success')) no.push('the check "passed" is missing')
  // Of checks with the same name the last one counts: a title can be corrected.
  const newest = new Map()
  for (const c of [...checks].sort((a, b) => a.id - b.id)) newest.set(`${c.app?.slug} ${c.name}`, c)
  for (const c of newest.values()) if (!['success', 'neutral', 'skipped'].includes(c.conclusion)) no.push(`${c.name} is ${c.conclusion ?? c.status}`)
  return no
}

const repo = process.env.GITHUB_REPOSITORY
const gh = (...args) => execFileSync('gh', args, { encoding: 'utf8', maxBuffer: 1 << 28, stdio: ['ignore', 'pipe', 'inherit'] })
const api = (path, ...more) => JSON.parse(gh('api', `repos/${repo}/${path}`, ...more) || 'null')
const pages = path => JSON.parse(gh('api', '--paginate', '--slurp', `repos/${repo}/${path}`)).flat()
const write = s => { console.log(s); if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, s + '\n') }
const filesOf = n => pages(`pulls/${n}/files?per_page=100`)

function judge(pr) {
  const files = filesOf(pr.number)
  // GitHub lists no more than 3000.
  let risk = files.length < pr.changed_files ? 'high' : riskOf(files)
  if (risk === 'medium' && pr.user.login === 'dependabot[bot]' && onlyLab(files)) risk = 'low'
  return { files, risk }
}

function describe(n) {
  const pr = api(`pulls/${n}`), { files, risk } = judge(pr), title = parseTitle(pr.title)
  const labels = [`risk: ${risk}`, ...(title ? [`type: ${title.type}`] : []), ...(title?.breaking ? ['breaking'] : []), ...areasOf(files).map(a => `area: ${a}`)]
  const ours = /^(risk|type|area): |^breaking$/
  const keep = pr.labels.map(l => l.name).filter(l => !ours.test(l))
  // One from outside may only read here.
  if (pr.head.repo?.full_name === repo) gh('api', '-X', 'PUT', `repos/${repo}/issues/${n}/labels`, ...[...keep, ...labels].flatMap(l => ['-f', `labels[]=${l}`]), '--silent')
  const names = files.map(f => f.filename)
  const program = names.some(f => /^(cmd|internal|frontend\/src)\//.test(f) && !/_test\.go$|\.test\.tsx?$/.test(f))
  const tests = names.some(f => /_test\.go$|\.test\.(tsx?|mjs)$/.test(f))
  write(`### Pull request ${n}: risk ${risk}

| | |
|---|---|
| Files | ${files.length}, +${pr.additions} −${pr.deletions} |
| Areas | ${areasOf(files).join(', ') || 'other'} |
| Merging | ${risk === 'low' ? 'by itself when all checks are good and it is not a draft' : 'by a person'} |
| The program changes | ${program ? 'yes' : 'no'} |
| Tests change | ${tests ? 'yes' : 'no'} |
| Needs most attention | ${names.filter(f => riskOfFile(f) === 'high').slice(0, 10).map(f => `\`${f.replace(/[`|\n\r]/g, '')}\``).join(', ') || '–'} |
`)
  if (program && !names.includes('CHANGELOG.md')) write('- The program changes, but `CHANGELOG.md` does not. A change that people notice needs a line under `## Unreleased`.')
  if (!goodBranch(pr.head.ref)) write('- The name of the branch does not begin with a usual word, such as `fix/`. See docs/BRANCHING-STRATEGY.md.')
  if (pr.mergeable === false) write('- It has a conflict with main.')
  if (!title) {
    write(`- **The title needs a type**, as it becomes the text of the commit: \`fix: …\`, \`feat(terminal): …\`. The types are ${TYPES.join(', ')}.`)
    process.exitCode = 1
  }
}

function openThreads(n) {
  const [owner, name] = repo.split('/')
  const q = 'query($owner:String!,$name:String!,$n:Int!){repository(owner:$owner,name:$name){pullRequest(number:$n){latestOpinionatedReviews(first:100){nodes{state}} reviewThreads(first:100){totalCount nodes{isResolved}}}}}'
  const p = JSON.parse(gh('api', 'graphql', '-f', `query=${q}`, '-f', `owner=${owner}`, '-f', `name=${name}`, '-F', `n=${n}`)).data.repository.pullRequest
  // More than were fetched count as open.
  return { open: p.reviewThreads.totalCount - p.reviewThreads.nodes.filter(t => t.isResolved).length, changes: p.latestOpinionatedReviews.nodes.some(r => r.state === 'CHANGES_REQUESTED') }
}

// Gives whether it was merged.
function mergeOne(number) {
  let pr = api(`pulls/${number}`)
  // GitHub works out whether there is a conflict only when it is asked.
  for (let i = 0; i < 5 && pr.mergeable === null; i++) { execFileSync('sleep', ['3']); pr = api(`pulls/${number}`) }
  const { risk } = judge(pr), t = openThreads(number)
  pr.changesRequested = t.changes
  const runs = api(`actions/runs?head_sha=${pr.head.sha}&per_page=100`).workflow_runs
  const checks = pages(`commits/${pr.head.sha}/check-runs?filter=latest&per_page=100`).flatMap(p => p.check_runs)
  const no = obstacles({ pr, risk, runs, checks, openThreads: t.open, owner: repo.split('/')[0] })
  if (no.length) { write(`- ${number} waits: ${no.join('; ')}.`); return false }
  // It is refused if anything was pushed since.
  gh('api', '-X', 'PUT', `repos/${repo}/pulls/${number}/merge`, '-f', `sha=${pr.head.sha}`, '-f', 'merge_method=squash', '-f', `commit_title=${pr.title} (#${number})`, '--silent')
  write(`- ${number} was merged.`)
  // GitHub deletes the branch only after a person has merged. One that has got
  // something new since is left alone.
  const branch = pr.head.ref.split('/').map(encodeURIComponent).join('/')
  try {
    if (api(`git/ref/heads/${branch}`).object.sha === pr.head.sha) gh('api', '-X', 'DELETE', `repos/${repo}/git/refs/heads/${branch}`, '--silent')
  } catch { write(`- The branch of ${number} could not be deleted.`) }
  return true
}

function merge() {
  let merged = 0
  for (const { number } of pages('pulls?state=open&base=main&per_page=100')) {
    try { if (mergeOne(number)) merged++ } catch (e) {
      write(`- ${number} could not be judged or merged: ${e.message.split('\n')[0]}`)
      process.exitCode = 1
    }
  }
  // What a workflow merges starts no other workflow. The website must be told;
  // the program is the same as before.
  if (merged) gh('workflow', 'run', 'jekyll-gh-pages.yml', '-R', repo, '--ref', 'main')
}

// Tests are left out only for main: the base can be changed later, and then
// other files are a part of it.
function scope(n) {
  const pr = n && api(`pulls/${n}`), files = n ? filesOf(n) : []
  const code = !pr || pr.base.ref !== 'main' || files.length < pr.changed_files || !onlyText(files)
  write(code ? 'Everything is tested.' : 'Only text changed, so the program is not built or tested.')
  if (process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, `code=${code}\n`)
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  const [what, n] = process.argv.slice(2)
  if (n && !/^[0-9]+$/.test(n)) throw new Error('not a number')
  ;({ describe, merge, scope })[what](n)
}
