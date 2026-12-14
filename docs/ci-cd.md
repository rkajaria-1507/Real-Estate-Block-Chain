# CI/CD and the main branch

> **Status (14 Dec 2026):** this pipeline was merged without ever having run.
> GitHub Actions refuses every job on this account ("account is locked due
> to a billing issue"), so PR 4 was merged with CI skipped, at the owner's
> request. Until the lock is cleared, nothing below is enforced. Once it is:
> 1. Re-run the `CI`, `Security` and `PR` workflows on `main` and fix
>    anything red.
> 2. Import `.github/rulesets/protect-main.json` (Settings > Rules >
>    Rulesets > New ruleset > Import a ruleset) so that `ci-ok`,
>    `security-ok` and `pr-title` become required again.
> 3. Delete this note.

## Branching model

- `main` is the only long-lived branch and the only one deployed to production.
  It is always deployable.
- All work happens on short-lived branches (`feat/…`, `fix/…`, `ci/…`,
  `docs/…`) and reaches `main` only through a pull request.
- PRs are squash-merged, so the PR title becomes the single commit on `main`.
  Titles follow Conventional Commits (`feat(portal): add review queue`), which
  the `pr-title` check enforces.
- Merged branches are deleted.

## What protects main

The ruleset is kept in this repo at `.github/rulesets/protect-main.json`, and
the live copy is in GitHub under Settings > Rules > Rulesets. On the default
branch it:

| Rule | Why |
| --- | --- |
| Changes only through a pull request | Every change gets a diff page, a preview deploy and green checks before it ships. |
| Required checks: `ci-ok`, `security-ok`, `pr-title` | The checks must come from GitHub Actions (integration id 15368), so another app or a manual commit status can't fake them. |
| Branch must be up to date before merging | The checks ran against what will actually land on main. |
| Squash merge only, linear history | One revertible commit per change. |
| All review conversations resolved | Open review comments block the merge. |
| No force push, no deletion | History on main can't be rewritten or lost. |
| Admins may bypass **only through a PR** | Lets you merge an emergency fix past a broken check. Nobody can push to main directly, admins included. |

**Approvals are set to 0 on purpose.** GitHub doesn't let a PR author approve
their own PR, so with one engineer a required approval would block every merge
or force a bypass every time. When a second engineer joins, raise
`required_approving_review_count` to 1 and turn on `require_code_owner_review`.
`CODEOWNERS` is already set up.

### Why there are only three required checks

`ci-ok` and `security-ok` are aggregator jobs. Each one depends on every other
job in its workflow and fails if any of them failed or was cancelled. A job
that is skipped because its part of the stack doesn't exist yet (for example
`web` before `web/package.json` exists) counts as a pass. So you can add,
rename or split jobs without touching the ruleset. The ruleset only needs to
change if an aggregator is renamed.

## Pipelines

| Workflow | Runs on | Jobs |
| --- | --- | --- |
| `CI` (`ci.yml`) | PR, push to main | `workflows` (actionlint), `go` (tidy, gofmt, vet, golangci-lint if configured, build, race tests on Postgres 17 with coverage), `migrations`, `chaincode`, `web` (pnpm install, lint, typecheck, test, OpenAPI client drift, build), `container` (docker build) → `ci-ok` |
| `Security` (`security.yml`) | PR, push to main, every Monday | `codeql` (Go, TS/JS, Actions; security-extended), `dependency-review` (blocks high/critical CVEs and AGPL/SSPL licences), `govulncheck`, `osv-scanner` (all lockfiles), `gitleaks` (PR commits; full history on main), `zizmor` (workflow security) → `security-ok` |
| `PR` (`pr.yml`) | PR | `pr-title` |
| `Deploy smoke test` (`deploy-smoke.yml`) | Every Vercel deployment | Calls `/healthz` (API) or `/` (web) on the deployed URL |
| Dependabot (`dependabot.yml`) | Weekly, Monday 09:00 IST, 7-day cooldown | Grouped Go, npm, Actions and Docker updates |

### Migration policy (enforced by `scripts/ci/check-migrations.sh`)

1. A migration that is already on `main` is never edited, renamed or deleted.
   To fix it, add a new migration. Production has already applied the old file.
2. Files are named `NNNNN_snake_case.sql` and no version number repeats.
3. A new migration's number must be higher than every migration on `main`.
   If main has moved on, renumber yours.
4. Every migration is applied to an empty Postgres 17 database, applied again
   to check that it's idempotent, and then the ledger hash chain is verified.

### Supply-chain rules for workflows

- Every third-party action is pinned to a full commit SHA, with the version in
  a comment. Dependabot bumps both.
- Tools that ship as Go modules (govulncheck, gitleaks, osv-scanner,
  actionlint) run through `go run module@version` instead of third-party
  actions, which means fewer people can push code into our pipeline.
- `permissions: contents: read` is the default. A job asks for more only when
  it needs it (CodeQL needs `security-events: write`).
- `persist-credentials: false` on every checkout, so later steps can't reuse
  the token.
- No `pull_request_target` workflows. Fork PRs run with a read-only token and
  no secrets.

## Deployments (Vercel, for now)

Vercel's GitHub integration does the deploying:

- **Every PR branch** gets a preview deployment. Its URL is posted on the PR.
- **Every push to `main`** (which means every merged PR) deploys to production.
  The production branch should be `main` in each Vercel project (Settings >
  Environments > Production > Branch Tracking). It is also enforced in code:
  each `vercel.json` sets `"ignoreCommand": "bash scripts/ci/vercel-ignore.sh"`
  (`bash ../scripts/ci/vercel-ignore.sh` from `web/`), which refuses a
  production build from any branch other than `main`.
- The Go API (`realestateblockchain`, repo root) and the Next.js frontend
  (`web/`) are separate Vercel projects linked to this same repo.

Production deploys only what reached `main`, and only green, up-to-date PRs
can reach `main`, so the ruleset is the production gate. CI never holds Vercel
credentials.

### Moving off Vercel later

The pipeline is host-agnostic on purpose. CI only builds and tests, and the
`container` job already proves the Dockerfile builds. To move to
Cloudflare or AWS:

1. Add a `deploy.yml` triggered by `push: main` (production) and
   `pull_request` (preview). It should build the image once, push it to the
   registry, and deploy using OIDC (`id-token: write`), not a long-lived cloud
   key.
2. Put the production job behind a GitHub Environment named `production`
   with required reviewers if you want a manual approval step.
3. Disconnect the Vercel Git integration.

The ruleset doesn't change.

## Secrets

- No credentials in the repository. Runtime secrets live in Vercel project
  environment variables (scoped to Preview and Production separately) and in
  Supabase.
- `VERCEL_AUTOMATION_BYPASS_SECRET` (optional repository secret) lets the
  smoke test reach protected deployments.
- `.gitleaksignore` lists reviewed false positives only, one exact finding
  per line.
