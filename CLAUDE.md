# CLAUDE.md

Guidance for Claude Code when working in this repository.

## Overview

`aviator` is Aviator's command-line tool for submitting verifications against
the Aviator **REST API**. It is a Go (Cobra) CLI that deliberately mirrors the
structure and conventions of the `av` CLI
(`github.com/aviator-co/av`) — but talks REST, not GraphQL.

Module: `github.com/aviator-co/aviator-cli` · Go 1.26.

## Layout

```
cmd/aviator/        # CLI entry point + commands (one file per command)
  main.go           # root command, PersistentPreRunE (config load), run()
  login.go          # `aviator login`   -> browser OAuth flow
  logout.go         # `aviator logout`  -> drop the stored session
  verify.go         # `aviator verify`  -> POST /api/v1/verify
  verify_stack.go   # `aviator verify <add|ready|remove>` (hidden, stacked Verify)
  show.go           # `aviator show`    -> session detail + its verification runs
  sessions.go       # `aviator sessions`-> list/lookup sessions by branch or PR
  results.go        # `aviator results` -> per-criterion results
  edit.go           # `aviator edit`    -> PATCH intent / acceptance criteria
  dismiss.go        # `aviator dismiss` -> delete or waive task criteria, waive invariants
  cancel.go         # `aviator cancel`  -> POST /api/v1/verify/<n>/cancel
  scenarios.go      # `aviator scenarios` -> scenario runs + evidence of a verification run
  evidence.go       # `aviator evidence`  -> signed URL / download of one evidence file
  evidence_submit.go  # `aviator evidence submit` -> manifest + file uploads from the user's own run
  invariants.go     # `aviator invariants <list|categories|owner-teams|create|edit|delete|approve|reject|set-status|set-owner>`
  invariants_format.go  # text rendering for the invariants commands
  invariants_insights.go        # `aviator invariants <insights|show|reviews|waivers>` and insights' `--since` parsing
  invariants_insights_format.go # text rendering + `--json` structs for the analytics commands
  decisions.go      # `aviator decisions <list|show|apply>`
  decisions_draft.go  # `aviator decisions draft` -> local decisions per branch, stored by internal/drafts
  decisions_draft_stats.go  # `draft check` before a PR, `draft stats` counts
  decisions_search.go  # `aviator decisions search` -> account-wide search, text + `--json`
  decisions_format.go  # text rendering for the decisions commands
  comments.go       # `aviator comments <list|show>` + commentsError
  comments_apply.go # `aviator comments apply` -> POST batch, per-item results
  comments_format.go  # text rendering + `--json` structs for the comments commands
  skill.go          # `aviator skill`   -> point an agent without the plugin at a fetched skill
  specbits.go       # `aviator specbits <list|show|submit>` (alias: specbit)
  specbits_format.go   # text rendering + `--json` structs for the specbits commands
  specbits_guidance.go # `aviator specbits guidance` -> local, no network: guidance files for the branch's changes
  attention.go      # `aviator attention` -> GET/POST /api/v1/inbox/attention
  attention_list.go # `aviator attention list` -> GET /api/v1/inbox
  version.go        # `aviator version`
  upgrade.go        # `aviator upgrade` -> re-run the install script, or name the upgrade command
  helpers.go        # parseRepo(s), parseID, readSpecFile, readPayloadFile, collectCriteria, collectBody
internal/
  config/           # viper config load + version
  api/              # thin REST client (client.go) + per-resource methods
    credentials.go  # token source resolution (static token vs OAuth session)
  drafts/           # decisions kept locally per repo + branch, and posting them without duplicates
  git/              # git plumbing (repo root, changed files, ls-files)
  specbits/         # specbit guidance files: frontmatter parsing and path matching
  auth/             # OAuth login, keychain token store, refreshing TokenSource
  skills/           # fetch + cache the Aviator plugin's skills from agent-plugins
  update/           # new-release check and notices, install-method detection for upgrades
  utils/colors/     # terminal color helpers
scripts/            # install.sh + install.ps1, attached to every release; sign-windows.sh, run by GoReleaser
```

Commands are **flat**: `aviator verify` is the action itself — there is no second verb (no `submit`/`create` subcommand). The one
resource group is `aviator invariants`, whose subcommands are the CRUD verbs
over `/api/v1/invariants` plus read-only analytics views (`insights`, `show`,
`reviews`, `waivers`, and `list --usage`). `aviator evidence submit` sits under
`aviator evidence <id>` (the download) because both act on evidence.
`aviator verify add|ready|draft|remove` are subcommands too: the stacked Verify
steps act on an existing review rather than submitting one, and stay hidden
behind the Stacked Verify allowlist.
`aviator attention list` sits under `aviator attention <r/N>` because both
act on inbox attention: one PR's, or the whole inbox's.

## Commands

A `justfile` wraps the common Go commands:

```bash
just build         # go build -o aviator ./cmd/aviator
just test          # go test --vet=all ./...
just lint          # format check + golangci-lint run
just fmt           # gofumpt + goimports, rewriting in place
just run -- ...     # go run ./cmd/aviator ...
just tidy          # go mod tidy
```

Equivalent raw commands: `go build ./...`, `go test --vet=all ./...`,
`go run ./cmd/aviator --help`.

## Conventions (match the `av` CLI)

- **Cobra** commands: package-level `xFlags` struct, command var with
  `Use/Short/Args/RunE`, flags registered in `init()`. `RunE` returns errors;
  `main.run()` prints them (commands set `SilenceErrors`/`SilenceUsage`).
- **Errors**: wrap with `emperror.dev/errors` (`errors.Wrap`, `errors.Errorf`,
  `errors.Sentinel`). Don't `fmt.Errorf` user-facing errors that need context.
- **Config**: `internal/config` loads (in order) `$XDG_CONFIG_HOME/aviator`,
  `$HOME/.config/aviator`, `$HOME/.aviator`, then a repo-local
  `<git-common-dir>/aviator/config.*` override. Env vars `AVIATOR_API_TOKEN` and
  `AVIATOR_API_HOST` override the file. Default host `https://api.aviator.co`.
- **API client**: all HTTP lives in `internal/api`. Add a new endpoint as its
  own file with a request/response struct pair and a method on `*Client`; reuse
  `Client.postJSON`. Bearer auth + the `{error, message}` error envelope are
  handled centrally.
- **Credentials**: `internal/auth` owns the OAuth flow and the keychain; the
  API client only sees a `TokenSource`. Precedence is `AVIATOR_API_TOKEN`, then
  the config file's `apiToken`, then the keychain session from `aviator login`.
  Tokens are never written to files.
- **Output**: use `internal/utils/colors` helpers; keep success output to a
  short confirmation line plus a couple of indented details.
- **`--json`**: every command builds its own JSON from a CLI-owned struct and
  never prints the backend body, so a backend change can't silently reshape
  what callers parse. Sessions are identified by `id` (`r/N`) and `url`
  (`sessionRef`); "runbook" stays out of Verify-facing keys.
- Code must be `gofumpt`-clean and pass `golangci-lint` (config in
  `.golangci.yaml`). CI (`.github/workflows/go.yml`) runs build, test, smoke
  test, and lint on every PR.
- gofumpt, goimports and golangci-lint are `tool` dependencies in `go.mod`, so
  `just fmt`, `just lint`, the pre-commit hooks, and CI all run the same pinned
  binaries via `go tool`, and Renovate keeps them current. `.golangci.yaml`
  intentionally has no `formatters` block: golangci-lint bundles its own older
  copies of both, and two copies grading the same files is how CI deadlocks.

## CI and releases

- `.github/workflows/go.yml` — build, test, smoke test, golangci-lint on PRs.
- `.github/workflows/pre-commit.yml` — goimports and gofumpt (both via
  `go tool`), end-of-file-fixer, JSON-schema validation of the workflow files,
  and zizmor (GitHub Actions security audit, configured by `.github/zizmor.yml`).
  Run the same set locally with `pre-commit run --all-files`.
- `.github/workflows/release.yml` — GoReleaser on tag push (or manual dispatch
  from Aviator's deploy tooling). Builds linux/darwin/windows × amd64/arm64,
  attaches archives + deb/rpm to a GitHub release, and pushes the `aviator`
  formula to `aviator-co/homebrew-tap`.
- `.github/workflows/nightly-release.yml` — prerelease builds tagged
  `v<version>-nightly`, publishing the `aviator-nightly` formula only.
- Stable releases publish the deb/rpm packages (package `aviator-cli`) to
  fury.io via the `FURY_PUSH_TOKEN` secret, and open a winget-pkgs PR from the
  `aviator-co/winget-pkgs` fork via `WINGET_GITHUB_TOKEN`; nightlies skip both.
- macOS binaries are signed and notarized once the five `MACOS_*` secrets
  (Developer ID certificate and App Store Connect API key) are set; without
  them, as in nightlies, that step is off.
- Windows binaries are signed with Azure Artifact Signing (jsign, from
  `scripts/sign-windows.sh`) once the `AZURE_*` repo variables are set; like
  notarization, it's off without them and in nightlies.
- Both release workflows post start/success/failure to Slack through the local
  `.github/actions/notify-deploy` composite action, using the
  `SLACK_WEBHOOK_PROD_DEPLOY_UPDATES` repo variable. It mirrors mergeit's action
  of the same name but is deliberately a separate copy, since mergeit does not
  share its actions outside that repo.
- Actions must stay ref-pinned (`actions/checkout@v7`) or hash-pinned with a
  matching version comment, or zizmor fails the build.

## Backend contract

The CLI targets endpoints in the `mergeit` backend:

- `POST /api/v1/verify` — `{repository:{org,name}, intent, title?,
  acceptance_criteria, working_branch?, target_branch?, spec_file?,
  preview_config_name?, scenario_guidance?}`. Creates a verify-only runbook session, owned by the
  caller, seeded with the criteria. Returns the session with its `title`.
  `preview_config_name` (`--preview`) names
  one of the repo's preview configs; unknown names are a 400 `invalid-input`.
  `scenario_guidance` (`--scenario-guidance`) is held on the session and read
  by the prepass until the session's first scenarios are written. The backend
  treats blank as none and caps it at 4000 characters; the CLI also refuses a
  blank flag. It isn't returned or editable, and never reaches the evaluator.
  `draft: true` (`--external-evidence`) creates the session as a draft that
  runs nothing until evidence is submitted; the response echoes `draft`.
- `GET /api/v1/runbook/` —
  `?org=&repo=&working_branch=&pr_number=&all_users=&status=&page=&per_page=`.
  Lists sessions in a repo, newest first, for `aviator sessions`: the caller's,
  or everyone's in the account with `all_users=true`, which `--pr` always sends.
- `PATCH /api/v1/verify/<n>` — `{intent?, title?, acceptance_criteria?,
  expected_version?, preview_config_name?}`, at least one of intent, title,
  criteria, or preview config; `expected_version` is required with criteria (409
  `stale-runbook-version` when it's behind). Returns the session with its
  `url`, `title`, `version`, and `preview_config_name`. Starts no run.
  `title` (`--title`, also on `verify`, `verify add` and `verify remove`) is
  refused blank or over 120 characters.
- `POST /api/v1/verify/<n>/runs` — `{evaluator_only?, force?,
  preview_config_name?, regenerate_feedback?}`. Triggers a verification run,
  deduplicated against an equivalent run unless `force`, `regenerate_feedback`,
  or the preview config changes. A preview config set on submit, edit, or
  trigger sticks to the session for later runs. `regenerate_feedback`
  (`--regenerate-scenarios`) rewrites the scenarios first, every criterion
  back through the prepass, which `force` alone never re-runs; it is the
  dashboard's regenerate-with-feedback. While the session has no scenarios
  the prepass also reads the submit-time `scenario_guidance`, with the
  feedback winning on conflicts. It needs non-blank feedback and a preview,
  doesn't combine with `evaluator_only`, and the backend caps it per session
  for non-BYOK accounts (429 `scenario-regen-limit-reached`).
- Stacked Verify, behind a per-user allowlist, so its commands and
  `--draft` are `Hidden: true`. `POST /api/v1/verify` takes `draft: true`;
  a draft never runs (409 `session-draft`). `POST /api/v1/verify/<n>/prs`
  takes `{pr_numbers, criteria, base_version, intent?, title?}`, `criteria` being the
  full list for every member (409 `stale-runbook-version` when `base_version` is
  behind); on a ready session it starts no run, cancels running ones and holds
  every PR's check. `POST /<n>/ready` takes `{}`, makes the draft active, and
  starts no run (PR events start them). `POST /<n>/draft` takes `{}` and moves
  a ready session back to draft (409 `already-draft`). `POST /<n>/prs/remove`
  takes `{pr_numbers, criteria, base_version, intent?, title?}`, `criteria` being the
  full list for the PRs that stay; the session stays open (draft or ready).
  `POST /api/v1/verify/stack` takes `{repository:{org,name}, pr_numbers, intent,
  title?, criteria, from_runbook_number?}` and opens a ready session holding those
  PRs (`from_runbook_number` links the session they were removed from). All
  of them return the session with `state` and `members` (`[{pr_number,
  position, head_sha}]`) and refuse a broken stack with 400 `stack-invalid`
  (503 `stack-check-unavailable` when GitHub can't say). The detail endpoint
  carries `state`, `members`, `stack_problem`, `split_from` and `split_into`
  for stacked sessions only.
- `POST /api/v1/verify/<n>/dismissals` — `{criteria: [{stable_key} |
  {stable_key, action: "waive", justification} |
  {baseline_invariant_id, category, justification}]}`. Deletes or waives task
  criteria and waives invariants; the handles come from the detail endpoint.
  Starts no run.
- `POST /api/v1/verify/<n>/cancel` — `{}`. Cancels the session's newest
  in-flight run, as the web app's Cancel button does, and returns
  `runbook_number`, `url`, `run_id` and `run_status`. 404 `no-active-run`
  when nothing is running; 409 `run-not-cancellable` when the run finished
  first.
- `GET /api/v1/verify/<n>/runs` — `?page=&per_page=`. The session's
  verification runs, newest first, for the run list in `aviator show`.
- `GET /api/v1/verify/<n>/runs/<run_id>` — one run with its verdicts on the review's
  current criteria, for `aviator results --run`.
- `GET /api/v1/verify/<n>/runs/latest/scenarios` and
  `/runs/<run_id>/scenarios` — a run's scenario runs with their criteria
  handles and evidence ids. `aviator scenarios --run` picks the run. Without
  `--run` the CLI reads the detail first and asks for
  `waiting_submission.run_id` when there is one, else `latest`.
- `GET /api/v1/runbook/<n>/detail` — `?fields=` picks the field groups.
  `title` is the review's title.
  `waiting_submission` (`{run_id, commit_sha, submitted_at, complete}`, or
  null) is evidence submitted since the latest run that no run has started. It
  only comes back with the `acceptance_criteria` group, which `aviator results`
  and `aviator scenarios` request; without it `scenarios` falls back to
  `latest`. `latest_verification` stays the latest started run.
- `POST /api/v1/verify/<n>/evidence` — `{commit_sha, scenarios: [{summary,
  criteria?, steps: [{text, evidence?: [{type, label, content_type,
  size_bytes, sha256}]}]}]}`. Replaces the session's submitted scenarios and
  returns one upload slot per evidence file (`id`, `upload_url`,
  `upload_headers`, `content_type`, `already_uploaded`), in manifest order. The
  on-disk manifest has a `file` path per evidence entry instead; the CLI fills
  in content type, size and sha256, and rejects keys it doesn't know. Each file
  is a plain PUT to its `upload_url` with the declared content type and the
  slot's `upload_headers` (which older servers omit), no bearer token and no
  overall timeout, only a cap on the wait for storage's response.
  `started_run_id` is set when every file was already uploaded and a run
  started.
- `POST /api/v1/verify/<n>/evidence/complete` — `{evidence_ids}`. Confirms
  uploads and answers `uploaded_evidence_ids`, `missing_evidence_ids`,
  `rejected_evidence_ids`, `unknown_evidence_ids`,
  `completed_scenario_run_ids` and `started_run_id`. `--json` folds these into
  one `files` entry per declared file (`path`, `evidence_id`, `status`,
  `error?`).
- `GET /api/v1/verify/evidence/<id>` — 302 to a short-lived signed storage URL.
  The CLI doesn't follow it with the bearer token: `EvidenceURL` stops at the
  redirect and the download is a plain unauthenticated GET.

- `/api/v1/verify/<n>/decisions` — for `aviator decisions`. `GET` lists in id
  order without comments (`comment_count` instead),
  `?status=open|settled&page=&per_page=`, with `has_more`; `GET /<id>` is one
  decision with its comments. `POST` takes `{decisions: [...]}` and applies it
  all or nothing: no `id` creates, an `id`
  changes only the keys sent, `outcome` settles (needs `resolution`),
  `outcome: null` reopens (needs a comment), as does a new comment without
  `reopen: false`, and a comment with an `id` edits
  it. Anyone can settle, reopen, or comment; only the raiser can change type,
  title, summary, or anchor. `aviator decisions apply` sends its file as the
  body unchanged and the server's strict models validate it.

- `GET /api/v1/verify/decisions` — for `aviator decisions search`. The whole
  account's decisions, any token, paged like the per-session list with
  `has_more`, each with `comment_count` and its `runbook_number`, plus
  `history_days` (how far back the plan's decision history reaches, null when
  unlimited). Without `query` they come most recently changed first; with it
  (blank is a 400 `invalid-input`) best match in meaning first, leaving out
  poor matches. Filters, ANDed, lists comma-separated and ORed: `repo`
  (`org/name`), `raised_by` (emails), `raised_by_team` and `owner_team`
  (`org/slug`), `type`, `outcome`, `status=open|settled` (`open` ORs with
  `outcome`), `active_after`/`active_before` (ISO-8601, `--since`/`--before`),
  `path_prefix` (`--path`; matches a decision's anchor or any file its PR
  changed, so results can have no anchor). In `--json` each decision carries
  `session_id` (`r/N`) and `repo`.

- `/api/v1/verify/<n>/comments` — for `aviator comments`. Comment ids are strings,
  `av_<n>` (written in Aviator) or `gh_<n>` (copied from GitHub); a thread goes by its first
  comment's id and `GET /<id>` finds it from any of its comments. `GET` lists
  threads oldest first with every comment,
  `?status=open|resolved&source=aviator|github&page=&per_page=`, with
  `has_more` and `github_synced_at` (null until copied, and always null when
  the account doesn't copy GitHub comments). `POST` takes `{threads: [...]}`
  and applies each item on its own, answering `{results: [{ok, thread} |
  {ok: false, error, message}]}` in request order; it needs a user
  credential. `gh_` items take one reply, its author and `resolved`, and a
  `line` anchor opens a thread on a PR's diff, with one comment and its
  author; at most 10 GitHub items, replies and line comments together, per
  request, and they post to GitHub as the caller. A batch's line comments on
  the same PR with the same `commit_sha` and `base_sha` post as one GitHub
  review and apply or fail together. `unconfirmed` means it may have
  posted and must not be retried. `aviator comments apply` sends its file
  unchanged, waits up to 5 minutes for the answer since the server runs the
  whole batch first (a gateway can cut it off sooner: 30s on Aviator cloud),
  and exits non-zero when any item failed. A 5xx, timeout, or dropped
  connection may have applied items; a 4xx or a failed session renewal didn't.

- `/api/v1/verify/<n>/specbits` — for `aviator specbits`. `PUT` takes
  `{summary?, head_sha?, author: {role, model?, harness?, skills?},
  specbits: [{category, title, diagram?, body?, references?:
  [{type: "file", target}], pr_numbers?}]}` and replaces the session's
  whole set (1 to 30 specbits, each with a diagram, a body, or both);
  earlier sets stay with the runs that started with them. It needs a user
  credential, and a credential that may not write gets 403 `forbidden`.
  `GET` takes any token. Both need Verify on the account (403
  `verify-not-enabled` otherwise) and answer `{specbit_set}` with
  `author`, `created_at`, and an integer `id` on every specbit, null on
  `GET` before the first submit. `summary` is optional (null when absent,
  at most 500 characters). In `--json`, a null `summary`, `head_sha`,
  `diagram`, `body`, or `pr_numbers` is left out. `aviator specbits
  submit` sends its file as the body (minus a leading UTF-8 BOM) and the
  server's strict models validate it, so an `id` in it is rejected. The
  server takes the list under `specbits` or the older `artifacts`. A file
  that isn't a JSON object, or has both keys, is refused locally.

  Temporary, until self-managed backends all have `/specbits`: when it
  answers a bare 404/405 (no JSON `error` code, `api.IsMissingRoute`),
  `internal/api` retries at `/api/v1/verify/<n>/artifacts`, which takes the
  list as `artifacts` (a body's `specbits` key is renamed to it) and answers `{artifact_set: {..., artifacts}}`. All of
  it lives in `internal/api/verify_specbits_artifacts.go` plus the two
  `IsMissingRoute` checks in `verify_specbits.go`. A backend with neither
  route is reported as unsupported.

  Temporary, until users have moved over, and removed together:
  - The old command names `aviator artifacts` and `aviator artifact` still
    run `aviator specbits` (also after `help`, and in shell completion),
    with a note on stderr, but appear in no help or completion.
    `resolveArtifactsCommand` in `specbits.go` rewrites them before cobra
    parses the arguments.
  - `submit --help` and README's "Describe how a change is built" each say
    a file's list can still go under the older `artifacts` key, which the
    server accepts. `checkSpecbitsFile` refuses a file with both keys,
    since the `/artifacts` fallback would otherwise replace the file's
    `artifacts` list with its `specbits` one; that check goes with the
    fallback.

  `aviator specbits guidance` is the one specbits command with no endpoint:
  it reads guidance files from the local checkout and makes no network call.
  Files are `.aviator/specbits/*.md` (patterns from the repo root, no
  `paths` means every change) and `<name>.specbits.md` anywhere else
  (patterns from the file's directory, like a nested .gitignore, no `paths`
  means everything under it),
  with `category` and optional `paths` in YAML frontmatter. All that apply
  are printed. Changed files are `git diff <base>...HEAD` plus uncommitted
  and untracked ones (`--base` defaults to `origin/HEAD`; stacked branches
  pass their parent), returned as `changed_files` in `--json` and left out
  with `--all`; candidate files come from `git ls-files`, so ignored
  directories are never walked. Matching lives in `internal/specbits`:
  `paths` follow .gitignore rules, as `paths` in verify.yml do, through
  go-git's `plumbing/format/gitignore`.

- `GET /api/v1/inbox` — for `aviator attention list`. `?sections=&limit=`,
  `sections` comma-separated from `needs-review`, `returned`, `approved`,
  `approved-by-me`, `waiting`, `drafts`, `queued` (default the first three),
  `limit` 1 to 50 per section (default 10). Needs a user credential whose
  Aviator user has a linked GitHub account (400 `no-github-user`). Answers
  `{sections: [{name, count, pull_requests}]}`, every section in inbox order
  with its full count, one per pull request as on the Slack home tab;
  `pull_requests` is null for a section not asked for, else rows
  `{repository, number, title, url, author, session: {number, url} | null,
  has_attention, reason, waiting_since}`, longest waiting first. The human
  view asks only for `needs-review`; `--json` leaves the default and adds
  `has_more`.

- `/api/v1/inbox/attention` — for `aviator attention`. Both methods name
  pull requests by `pull_requests: [{repository, number}]` (`--repo` with
  one or more `--pr`) or by `session` (the runbook number), which stands for
  every open PR linked to it (400 `no-pull-request` when there is none).
  `GET` takes them as `?org=&repo=&pull_number=` (comma-separated) or
  `?session=`, with any token. `POST` takes `{..., give?, give_roles?,
  remove?, done?}`, needs a user credential, and checks every PR before
  changing any (404 for an unknown repo or PR, 400 `pull-request-closed` for
  a merged or closed one). `give` and `remove` are GitHub logins; each change
  applies on every PR where that person is the author or a reviewer, and one
  who is neither on any of them is 400 `not-a-participant`. `give_roles`
  holds `author` (`--author`) and/or `reviewers` (`--reviewers`, those who
  haven't approved, other than the caller and anyone removed; 400
  `no-reviewers` when no PR has any). `done` (`--remove me`) drops the
  caller's own attention and needs the caller's Aviator user to have a
  linked GitHub account (400 `no-github-user`). Removals apply after gives.
  There's no actor, as with the GraphQL mutation, so when no reviewer is left
  with attention it goes to the author whoever the caller is. Both answer
  `{pull_requests: [{repository, number, url, attention: [{github_login,
  role, has_attention, reason}]}]}`, author first in each.

`POST` and `PATCH /api/v1/verify`, dismissals, cancel, and the listing are gated on
`role="user"`: an account-scoped API token resolves to no role and gets a 403,
so they need a user token or an `aviator login` session.

- `/api/v1/invariants` — `GET` (list; `org`+`repo`, `status`, comma-separated
  `ids`, `source` and `owner_team` (`org/slug`), `unowned`, comma-separated
  `mode` (current mode), `page`, `per_page` query), `GET /categories`, `GET /owner-teams` (paged like the list, the
  account's teams with `invariant_count` and `is_default`, most-owning first,
  plus `unowned_count`), `POST` (create),
  `PATCH /<id>` (partial update; `repositories`, `conditions` and
  `owner_teams` (`[{org, slug}]`) replace wholesale when present, `[]` clears,
  which for owners means the default owner team applies; `enabled` is refused
  unless the invariant is active), `DELETE /<id>`, `POST /status`
  (`{invariant_ids, status}` bulk approve/reject/restore), and `POST /owners`
  (`{invariant_ids, owner_teams}` bulk owner change). Each invariant carries
  its current `version` (null when it has none) and its effective
  `owner_teams`; a backend that predates owner teams omits the
  key and ignores the owner filters and fields, so the CLI refuses owner
  operations when it is missing. Reads need any member; create needs any
  user token; other writes need a maintainer, an admin, or someone directly
  on the invariant's owner team.
- Invariant analytics, all `GET`, any token, counts all-time:
  `/api/v1/invariants/insights` (the only one with `since`, an ISO-8601
  datetime the CLI defaults to 30 days back; `limit`, `status` defaulting to
  `active`, `org`+`repo`; ranked `most_applied`, `failure_ratio`,
  `most_waived`, `waive_rate`, plus `never_applied`, which ignores `since`,
  and `reasons`; waive counts are `total_waives` + `waives_by_category`),
  `GET /<id>` (bare, just the invariant; comma-separated `include` of `usage`,
  `by_version`, `by_repo` adds each, every version/repo row nesting the same
  nine usage keys under `usage`, of which `shadow_evaluated` and `shadow_failed`
  are 0 unless the invariant is in shadow mode now; `show` always sends `usage,by_version`),
  `GET /<id>/reviews` (paged, takes `outcome`
  (`pass|fail|warn|error|waived|fixed|not_run`) and `shadow=true|false`, carries the `invariant`
  summary and each row's `verdict_run`, a full run summary of which the CLI
  reads `id`, `status` and `completed_at`, and `shadow`), `GET /waivers` (account-wide,
  also where `show` gets its latest waivers from; `invariant`, `user` (`me` needs a user
  token, else an email), `category`), and `include=usage` on the list with
  `sort` (`applied|failure_rate|waived|waive_rate|shadow_failed`) or `never_applied`, not
  both (400); `include=usage` defaults `status` to active, and `list --usage`
  also sends `status=active` itself when `--status` is absent. Waivers'
  `waived_by` is `{id, name, email}`, `email` null for a deleted user and
  `name` possibly null. Invariants and their summaries carry `mode`
  (`off|shadow|enforced`). A backend without these
  answers the new paths with a bare 404/405 (no JSON `error` code) and
  ignores `include=usage`; the commands report that as unsupported instead
  of printing empty counts, except on an empty `list --usage` page, which
  has no rows to tell by.

When changing a request/response shape, keep it in sync with the backend
schemas (`src/api/verify.py`, `src/api/runbook.py`, `src/api/invariants.py`,
`src/api/verify_comments.py` in the mergeit repo).

`aviator login` runs an RFC 8414 discovery and an
authorization-code-with-PKCE-S256 flow against the Aviator OAuth server. The
CLI is a first-party public client: its `client_id` is the constant `clientID`
in `internal/auth/session.go`, it holds no client secret, and it registers
nothing at runtime. The callback listens on an ephemeral loopback port and the
redirect URI is built from it, which the server matches per RFC 8252 — it must
be `http://`, the literal `127.0.0.1`, path exactly `/callback`, and carry no
query or fragment. The server adds `onboarding=1` to the callback when the account
has no repositories, and the callback page then sends the browser on to
`/onboarding/verify` on the authorize endpoint's origin.

Sessions live in the OS keychain, keyed per API host, and are never written to
disk. The access token is refreshed once it expires. Refresh tokens rotate and
the server revokes the whole family if one is reused, so refreshes are
serialized across concurrent invocations with a file lock
(`internal/auth/lock.go`).

## Git workflow

This repo is `av`-initialized. Use the `av` CLI for branches/PRs (the same
stacked-PR workflow as other Aviator repos). Don't commit the built binary
(`/aviator` is gitignored).
