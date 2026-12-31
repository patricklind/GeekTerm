# How GitHub tests, merges and publishes

This is the guide to the automation: what runs, what it may do, how to run it here, and what to do when it fails. The rules for numbers are in [VERSION.md](../VERSION.md), the steps of a release in [RELEASING.md](RELEASING.md), and titles and branches in [BRANCHING-STRATEGY.md](BRANCHING-STRATEGY.md).

```mermaid
flowchart TD
  pr[Pull request] --> build[Build: tests, packages, scans]
  pr --> look[Title, labels and risk]
  build --> passed{passed}
  passed -->|low risk| bot[Merged by GitHub]
  passed -->|medium or high| you[Merged by a person]
  bot --> main
  you --> main
  main -->|after a good build| next[release/next with the next version]
  next --> relpr[A person opens and merges its pull request]
  relpr --> full[Full build of main]
  full --> tag[Tag] --> rel[Release: sign, attest, publish] --> verify[Download and check]
```

## The workflows

| File | When | What | May write |
|---|---|---|---|
| `build.yml` | Pull requests, `main`, Mondays | All tests, packages, installation and scans. `passed` is the one result that counts. On `main` it also tags a new version | The tag, and one issue about failure |
| `release.yml` | Started by `build.yml` | Publishes the files of that build | The release |
| `pull-request.yml` | Pull requests | Labels, risk, and whether the title can be used. One from outside gets no labels; the page of the run shows the risk | Labels |
| `merge.yml` | After the checks, every six hours | Merges what has a low risk | `main`, through a pull request |
| `prepare-release.yml` | Started by `build.yml` after a good build of `main` | Writes the next version on `release/next` | That branch, and one issue |
| `jekyll-gh-pages.yml` | `main`; pull requests that change text | The website; for a pull request only whether it can be made | The website |
| `codacy.yml`, `devskim.yml` | Pull requests, `main`, weekly | Static analysis | Findings under Security |

GitHub itself runs CodeQL, secret scanning and Dependabot. They are turned on in the settings and have no file here.

A pull request that changes only text skips the tests and packages of the program; `check`, the scans and `passed` always run. What a person merges is built in full on `main`, as a release is made from that build. What GitHub merges by itself was tested in its pull request, changes nothing in the program, and gets no build of its own.

## Risk, and what is merged without a person

`.github/scripts/pr.mjs` decides from the files that change, each time, and never from a label. What it does not know is medium.

| Risk | What | Who merges |
|---|---|---|
| Low | Guides and pictures under `docs/`, `README.md`, `TODO.md`, `CONTRIBUTING.md`, issue templates. New versions of the containers for `make lab`, from Dependabot | GitHub |
| Medium | The rest of the program and its tests, all libraries of the program and of what builds or tests it | A person |
| High | SSH, login, keys, vaults, synchronization, updates, packaging, workflows, `CHANGELOG.md`, and the rules for people and programs that work here | A person, after a careful look |

GitHub merges only when all of this holds: the pull request is not a draft, comes from the owner or Dependabot and from this repository, has a title with a type, has no conflict and no open conversation, and every check on its newest commit is good. `Build`, `Codacy` and `DevSkim` must have run for that commit. Make a pull request a draft to hold it back.

For medium risk, "Enable auto-merge" on the pull request lets GitHub wait for the checks after a person has decided.

## What is corrected automatically

- Formatting of Go: `make fix`. When `check` fails for it, the page of the run has the change ready to use.
- Libraries: Dependabot, weekly and in groups. Corrections of vulnerabilities come at once.

No workflow pushes corrections to a branch. A commit made by a workflow gets no checks until a person allows them, and it gets in the way of whoever works on the branch.

## Run it here

| Command | What | Needs |
|---|---|---|
| `make check` | The job `check` | Go, Node.js, jq, pipx, shellcheck |
| `make ci` | The jobs `check` and `linux`, on the last commit | Docker |
| `make lab`, then `make lab-down` | The job `lab`, against real servers | Docker, Go |
| `make test` | Go and interface on this computer | Go, Node.js |

`make ci` gives the container a copy of the project. It gets no folder, login or Docker socket of this computer. `docker volume rm geekterm-ci-cache` and `docker image rm geekterm-ci` remove what it leaves. Packages for macOS and Windows, and starting the program there, can only be tested on those systems. GeekTerm itself never needs Docker.

## The settings of the repository

They are written in `.github/scripts/settings.mjs`. The first command shows what differs and changes nothing:

```bash
node .github/scripts/settings.mjs
```

```bash
node .github/scripts/settings.mjs --apply
```

It covers: only squash merges, with the title of the pull request; branches deleted after merging; a rule for `main` (pull request, `passed`, no open conversations, no force push); a rule that a version tag is never moved or deleted; releases whose files cannot be changed; the website made by the workflow; the labels. The rule for `main` needs no approval, as one person cannot approve their own pull request.

They were applied on 31 December 2026. A rule can be paused under Settings > Rules when something has to be put right by hand; the first command then shows it until it is active again.

`--approve-releases` also makes each release wait for a yes from the owner. Without it, whoever can merge to `main` can publish.

Not covered, and why:

- **Only actions with a full commit SHA:** ours all have one, but the Codacy action uses another one without. The rule would stop it.
- **HTTPS for the website:** GitHub has no certificate for the domain. See Settings > Pages.
- **Merge queue:** one person merges a few pull requests a day, and each would be built once more.

## Safety

- The token can only read, unless a job says otherwise.
- `merge.yml` can write to `main`. It runs only the scripts on `main` and never fetches a pull request.
- Nothing uses `pull_request_target`, which would give rights to a pull request from outside. GitHub blocks it in public repositories, and that policy stays.
- The signing key is in the environment `release`, which only `v*` tags can use, and is given to one finished program.
- Actions are named by commit. Dependabot raises them after a week.
- What `GITHUB_TOKEN` pushes or merges to `main` starts no workflow, and what it pushes to an open pull request waits for a person. Therefore `build.yml` starts the release itself, and `merge.yml` starts the website.

## When something fails

| What you see | Do this |
|---|---|
| `check` | Its last line names the parts. `make check` shows the same here |
| `Title, labels and risk` | Edit the title; it runs again by itself |
| `passed` says a job was skipped | A job before it failed. Look at that one |
| "Approve workflows to run" | A program changed the branch. Look at the change, then allow it |
| A pull request with low risk is not merged | The last run of `Merge` says why, for each one |
| The issue "The build of main fails" | Read the run it links to. It closes by itself after a good build |
| `git fetch` says `bad object refs/heads/… 2` on a Mac | The folder is kept in iCloud, which made a second copy of a file inside `.git`. Look at the files whose names end in ` 2` there, and keep the project outside iCloud |
| Something about a release | [RELEASING.md](RELEASING.md#when-something-goes-wrong) |

A failure of the network or a runner is worth one new try with "Re-run failed jobs". If it fails again, it is not an accident.
