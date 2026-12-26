# aviator-cli

`aviator` is Aviator's CLI for submitting verifications over the Aviator REST API.

## Install

With Homebrew:

```bash
brew trust aviator-co/tap  # Homebrew 6+ only loads trusted third-party taps
brew install aviator-co/tap/aviator
```

On Windows, or without Homebrew, see
[Without Homebrew](https://docs.aviator.co/verify/setting-up-your-machine#without-homebrew).

### Upgrade

`aviator` tells you when a newer release is out, along with the command that
upgrades it the way it was installed. Outside a terminal, where an AI agent is
usually running it, the notice shows at most once a day per release, and the
`aviator init` hooks pass it to the agent at the start of a session, at most
every 4 hours per release.

`aviator upgrade` re-runs the install script for an install-script install and
names the right command for any other.

## Get started

```bash
aviator init
```

It signs you in through your browser and
[sets up your coding agents](#set-up-your-agents) in every repository on this
machine.

## Authentication

`aviator init` signs you in if you need to. To sign in without setting up
agents:

```bash
aviator login
```

This runs an OAuth authorization-code flow with PKCE, briefly listening on a
loopback port for the browser to be redirected back to, and stores the session
in your OS keychain, refreshing it automatically. `aviator logout` removes the
stored session; Aviator has no token revocation endpoint, so a token that was
already issued stays valid until it expires.

For CI and other headless environments, set a static API token instead:

```bash
export AVIATOR_API_TOKEN=<your-api-token>
```

Credentials are used in this order: `AVIATOR_API_TOKEN`, then
`aviator.apiToken` from the config file, then the keychain session from
`aviator login`.

## Configuration

The CLI reads configuration from (first match wins):

- `$XDG_CONFIG_HOME/aviator/config.yaml`
- `$HOME/.config/aviator/config.yaml`
- `$HOME/.aviator/config.yaml`
- a repo-local `<git-common-dir>/aviator/config.yaml` (merged on top)

```yaml
aviator:
  apiHost: https://api.aviator.co   # override for on-prem
  apiToken: <your-api-token>        # optional; prefer `aviator login`
```

Environment variables override the config file:

- `AVIATOR_API_TOKEN`
- `AVIATOR_API_HOST`
- `AVIATOR_NO_UPDATE_NOTIFIER`: set to anything to stop the new-version notice

## Usage

You write the code, and `aviator verify` has Aviator verify the PR against your
acceptance criteria.

### Set up your agents

Add hooks that have your coding agents capture a change's intent and
acceptance criteria for Verify as you open a PR, and read a PR's Verify review
when you review it:

```bash
aviator init                 # just you, in every repo on this machine
aviator init --scope team    # in this repo, committed for your whole team
aviator init --scope local   # just you, in this repo only
```

`--scope local` writes `.claude/settings.local.json` and covers Claude Code
only. If both you and a repo have the hooks, your agent still gets each reminder
once. Re-run `init` any time to update; `aviator hooks uninstall` removes the
hooks.

The skills the hooks name come from the Aviator plugin in
[agent-plugins](https://github.com/aviator-co/agent-plugins). Until an agent
has it installed, the hooks point the agent at `aviator skill <name>`, which
downloads the current skills and prints where the named one is.

New to Verify? Ask your agent to run one of these, and it walks you through it:

```bash
aviator onboard author     # your first review, from picking a task to a reviewer
aviator onboard reviewer   # your first review of someone else's PR
```

### Submit for verification

```bash
aviator verify \
  --repo acme/web \
  --intent "Ensure the feature flag gates the new banner" \
  --criteria "Banner hidden when flag off" \
  --criteria "Banner shown when flag on" \
  --working-branch feature/banner \
  --target-branch main \
  --spec ./spec.md
```

`--criteria` is repeatable; alternatively pass `--criteria-file` (one criterion
per line, `#` comments ignored). `--working-branch`, `--target-branch`, and
`--spec` are optional, though without `--working-branch` the session can only
bind to a PR through a `Review: <url>` line in the PR body.

`--preview <name>` picks one of the repo's preview configs for the session's
runs instead of the repo default. It works on `aviator verify r/123` and
`aviator edit r/123` too, and sticks: later runs on the session, automatic ones
included, keep using it until it's changed again.

`--title "<short title>"` names the review in the app, like a PR title (120
characters at most). `aviator edit r/123 --title "..."` renames it later.

`--scenario-guidance "<note>"` tells Verify how to check the change (say, which
seeded user to log in as). It's read when the session's first scenarios are
written, normally on its first run, and can't be changed or read back after.

Each submission starts a review from one PR's branch, and a single submission
can't cover a stack. Each of a stack's PRs gets its own submission, with its
own `--working-branch`, intent, and criteria, or joins an existing review with
`aviator verify add` where Stacked Verify is on.
To update the intent or criteria on a session that already exists, use `aviator edit`
rather than submitting the branch again. `aviator sessions` says whether a
branch already has one.

Pass `--json` to print the submission as a single JSON object
(`id`, `url`, `working_branch`, `target_branch`, `criteria_count`) instead of the human summary.

### Find a session

```bash
aviator sessions --repo acme/web                            # active sessions, newest first
aviator sessions --repo acme/web --branch feature/banner    # sessions on one branch
aviator sessions --repo acme/web --pr 1201                  # sessions linked to one PR, whoever created them
aviator sessions --repo acme/web --all                      # everyone's sessions, not just yours
```

```
ID    BRANCH          PRS
r/42  feature/banner  #1201
```

Run it with `--all` before `aviator verify` to see whether a branch already has a
session, a teammate's included.
Submitting a branch is refused when you already have a session on it or its open
PR is linked to one; update that session with `aviator edit`. For what a session
contains, use `aviator show r/42`.

`--status` (default `active`, or any status with `--pr`) chooses what to list, `--limit` (default 20, max
100) sets the page size, and `--page` steps through the pages. `--json` prints
`{"sessions": [...], "has_more": bool}`, with `id`, `url`, `working_branch`,
`pull_requests`, and the `version` that `aviator edit --expected-version`
takes.

### Inspect a session

```bash
aviator show r/123            # session summary, with its verification runs
aviator results r/123         # latest verification results
aviator results r/123 --run 887     # the results of an earlier run
aviator scenarios r/123       # what the latest run exercised, with evidence ids
aviator scenarios r/123 --run 887   # the same for an earlier run
aviator evidence 4567 -o trace.json   # download one evidence file, e.g. a run trace
aviator edit r/123 --expected-version 4 --criteria "..."
aviator edit r/123 --intent "..."
aviator edit r/123 --title "..."                   # rename the review
aviator edit r/123 --preview docs                  # switch preview config, no run
aviator dismiss r/123 --key <key>                  # delete a task criterion
aviator dismiss r/123 --criteria-json \
  '[{"stable_key": "<key>", "action": "waive", "justification": "..."}]'
aviator dismiss r/123 --criteria-json \
  '[{"baseline_invariant_id": 42, "category": "accepted_risk", "justification": "..."}]'
aviator cancel r/123                               # stop the verification run in progress
```

### Record decisions

A decision is a question, possible bug, risk, or choice raised about a
session's PR, so reviewers can see why the code looks the way it does. Each one
has a comment thread and is either open or settled with an outcome.

```bash
aviator decisions list r/123                  # a session's decisions
aviator decisions list r/123 --status open    # only the open ones
aviator decisions show r/123 7                # one decision with its comments
aviator decisions apply r/123 --file batch.json   # record a batch, - reads stdin
aviator decisions search "retry backoff"      # every session's decisions, best match first
aviator decisions search --repo acme/web --status open --since 30d   # filters, newest first
```

`search` looks across all of your account's sessions. With a query it ranks
decisions by how closely their text or comment threads match it in meaning;
without one it lists them most recently changed first. Filters (`--repo`,
`--type`, `--outcome`, `--status`, `--raised-by`, `--raised-by-team`,
`--owner-team`, `--since`, `--before`, `--path`) narrow either, and only
decisions within your plan's decision history are searched.

`draft` keeps decisions on your machine while you work, one list per branch,
until you post the ones you pick:

```bash
aviator decisions draft add "Rate limit per account, not per repo" --type choice --by person
aviator decisions draft settle 1 --outcome decided --resolution "Matches GitHub's limits" --by person
aviator decisions draft list
aviator decisions draft submit r/123 1        # post draft 1, safe to repeat
aviator decisions draft stats                 # when they were recorded, and how many were posted
```

With the hooks installed, your agent is told to record decisions as it works,
reminded after a commit, and has a list to check (`draft check`) before a PR.

`apply` creates, changes, settles, reopens, and comments on decisions in one
request, so either all of it is recorded or none of it is.
`aviator decisions apply --help` has the batch format. It needs a user access
token (`aviator login` or a personal token). Anyone can settle, reopen, and
comment, but only the user who raised a decision can change its type, title,
summary, or anchor. There's no way to delete one. `--json` prints the result as
a single JSON object.

### Read and answer comments

```bash
aviator comments list r/123 --status open     # open threads, from Aviator and GitHub
aviator comments show r/123 av_45             # one thread
aviator comments apply r/123 --file batch.json    # open, reply to, edit and resolve threads
```

`aviator comments apply --help` has the batch format. Replying to or resolving
a GitHub thread, or commenting on a line of the diff, does it on the PR as you.

### Submit evidence from your own run

When Aviator can't reach a preview of the change, run it yourself and submit
what you saw. Aviator judges that evidence instead of collecting its own.

```bash
aviator verify --repo owner/repo --intent "..." --criteria "..." --external-evidence
aviator evidence submit r/123 evidence.json
aviator results r/123         # says when evidence is submitted and no run has started
```

`--external-evidence` creates the session as a draft that runs nothing until
evidence arrives. The manifest is JSON:

```json
{
  "commit_sha": "4f2c9e1a7b3d5c6e8f9a0b1c2d3e4f5a6b7c8d9e",
  "scenarios": [
    {
      "summary": "Toggle the flag and reload the home page",
      "steps": [
        {"text": "Open the home page with the flag off"},
        {
          "text": "Capture the page without the banner",
          "evidence": [
            {"type": "screenshot", "file": "shots/home.png", "label": "Home page, no banner"}
          ]
        }
      ]
    }
  ]
}
```

File paths are relative to the manifest, and `commit_sha` is the full SHA the
evidence was captured against (`--commit` overrides it). A run starts once
every file is uploaded and the evidence is for the PR's head commit.
Submitting again replaces the earlier submission and skips files that are
already uploaded. `--json` prints one `files` entry per declared file with its
`path`, `evidence_id` and `status`, and the command exits non-zero when any
file didn't make it.

Manifest reference:
https://docs.aviator.co/verify/how-to-guides/submitting-evidence-from-your-own-run

### Describe how a change is built

Specbits are the short tables, notes, and diagrams a session's review page
shows in its Overview: each one has a Mermaid diagram, a markdown body, or
both, plus the files it's about. A PR author's coding agent usually writes
them.

```bash
aviator specbits list r/123                          # the current set, one row per specbit
aviator specbits show r/123 31                       # one specbit by the id list prints, with its Mermaid source
aviator specbits submit r/123 --file specbits.json   # replace the set, - reads stdin
aviator specbits guidance                            # what this repo asks specbits to cover for this branch
```

A submit replaces the session's whole set, so send every specbit every time.
Earlier sets stay attached to the verification runs that started with them.
To change one specbit, edit the `specbit_set` from `list --json` and submit
it again without its `id` and `created_at` or the specbits' `id`s, which the
server rejects. Put in your own `author` and the current `head_sha`, or drop
`head_sha` so file links follow the run's commit. The file's list goes under
`specbits`; files that use the older `artifacts` key still work.
`aviator specbits submit --help` has the file format. It needs a user access
token (`aviator login` or a personal token). `--json` prints the result as a
single JSON object.

#### Specbit guidance

A repository can say what its team wants specbits to cover, in markdown files
with a small frontmatter block:

```markdown
---
category: "Data model"
paths: ["migrations/**", "src/**/models.py"]
---
The table or column before and after, and whether existing rows need a backfill.
```

`category` (required) is the tab the specbit goes under. `paths` (optional)
follow `.gitignore` rules, as `paths` in `verify.yml` do: a pattern without a
`/` matches at any depth (`*.py` matches `src/payments/models.py`), a leading
`/` anchors it, a trailing `/` matches a directory and everything under it,
`**` spans directories, and `!` excludes what an earlier pattern matched, the
last matching pattern winning. A list of only `!` patterns matches nothing.
Files live in two places:

- `.aviator/specbits/*.md` at the repository root. `paths` resolve from the
  root, and a file without them applies to every change. `general.md` is the
  conventional repo-wide file. A `README.md` there is left alone, so the
  folder can explain itself.
- `<name>.specbits.md` in any other directory, next to the code. `paths`
  resolve from that directory, as in a `.gitignore` there, so they only match
  files under it, and a file without them applies to every change under it.

Every file that applies counts; none overrides another, so a change to
`src/payments/x.py` gets both `src/src.specbits.md` and
`src/payments/payments.specbits.md`.

`aviator specbits guidance` prints the files that apply to what the current
branch changes: the diff from its merge base with the remote default branch
(`origin/HEAD`, or `--base <ref>`), plus uncommitted and untracked files. It
reads only the local checkout, skips files git ignores, and needs no login.
On a branch stacked on another branch, pass `--base <parent-branch>`, or the
parent's changes count too. `--all` lists every guidance file in the
repository instead. A file with broken frontmatter or no `category` is skipped
with a warning. `--json` prints `{base, changed_files, guidance: [{path,
category, paths, matched_files, body}], warnings}`, where `changed_files` is
every path compared, sorted, so an empty one means nothing changed rather than
nothing applied. With `--all` nothing is compared, so `base` and
`changed_files` are left out.

### Manage baseline invariants

Baseline invariants are standing rules every verification checks on top of a
session's own criteria. Each one is owned by a GitHub team: its own owner
teams, or the account's default owner team when it has none. Listing works with
any API token, account-scoped ones included. Everything else acts as the
caller, so it needs a user access token (`aviator login` or a personal token).
Any user can create; editing, deleting, approving, and changing owners also
need the user to be a maintainer, an admin, or directly on the invariant's
owner team.

```bash
aviator invariants list                          # newest first, 20 per page (--limit, --page)
aviator invariants list --repo acme/web          # what applies to one repo
aviator invariants list --status pending         # waiting on approval
aviator invariants list --source manual          # only hand-written rules
aviator invariants list --ids 42,43              # specific rules by id
aviator invariants list --owner-team acme/payments   # what one team owns
aviator invariants list --unowned                # no owner team and no default
aviator invariants categories                    # slugs that --category accepts
aviator invariants owner-teams                   # teams by invariants owned, 20 per page (--limit, --page)
aviator invariants insights --since 7d           # top applied, failing and waived rules (default last 30 days)
aviator invariants list --usage --sort waived    # usage columns (--sort applied|failure_rate|waived|waive_rate|shadow_failed)
aviator invariants list --mode shadow            # rules by current mode (off, shadow, enforced)
aviator invariants list --usage --never-applied  # enabled rules no review has applied
aviator invariants show 42 --by-repo             # usage per version and repo, plus its waivers
aviator invariants reviews 42 --outcome fail     # reviews the rule was applied on, with each outcome
aviator invariants reviews 42 --shadow           # only reviews with a shadow verdict (--shadow=false for the rest)
aviator invariants waivers --user me             # waivers across rules (--invariant, --category, --repo)

aviator invariants create \
  --title "Webhook handlers verify signatures" \
  --body "Every new webhook handler must verify the request signature before acting." \
  --category security \
  --repo acme/web --repo acme/api \
  --condition 'file_path_glob=src/webhooks/**' \
  --condition 'language!=markdown'

aviator invariants edit 42 --title "..." --body-file rule.md
aviator invariants edit 42 --account-scoped      # applies to every repo
aviator invariants edit 42 --no-conditions --disable
aviator invariants approve 42 43                 # pending -> active
aviator invariants reject 42                     # keeps the record, stops applying
aviator invariants set-status pending 42         # any status, e.g. restore a rejected one
aviator invariants edit 42 --owner-team acme/payments  # replace the owner teams
aviator invariants edit 42 --default-owner       # fall back to the default owner team
aviator invariants set-owner acme/infra 42 43    # hand several to one team
aviator invariants set-owner default 42 43       # back to the default owner team
aviator invariants delete 42
```

```
ID   STATUS   CATEGORY       SOURCE             SCOPE                  OWNER           TITLE
#42  active   security       manual             2 repos                @acme/payments  Webhook handlers verify signatures
#41  pending  test_coverage  ai_generated_docs  all repos +conditions  @acme/infra     Every package has a test file
                                                                                       reason: CONTRIBUTING.md asks for tests on every package.
```

The scope column is a summary; the full repo list and conditions are in the
create/edit output and in `--json`. AI-drafted rules show the reason they were
proposed, which is what `approve` and `reject` are deciding on. Omit `--repo` on create for an account-wide
invariant. On edit, `--repo` and `--condition` replace the current set, so
repeat them for the full new set. `--category` takes one of the account's
category slugs (see `aviator invariants categories`); an unknown slug is
rejected with the valid ones listed. `--enable`/`--disable` only apply to
active invariants; approve a pending one first. The owner column shows the
effective owner, so an invariant without its own owner teams shows the default
owner team; `--owner-team` filters match it the same way. `--json` on any
subcommand prints the result as a single JSON object.

## Contributing

See [CONTRIBUTING.md](./CONTRIBUTING.md) for development and release setup.

## License

[MIT](./LICENSE)
