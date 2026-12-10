## codegen

`codegen.go` generates the `client.go` file for every service package,
`github.com/TouchBistro/awesome/clients/_<service_name>`, plus `internal/compat/compat.go`,
which imports all of them. Each `client.go` has the `Client()`, `Must()`, `Delete()` and
`Refresh()` functions that build, cache and return the matching
[aws-sdk-go-v2](https://github.com/aws/aws-sdk-go-v2) client.

<br>

## Design

1. **Pick a release.** `SDK_REF` names an aws-sdk-go-v2 release tag (`release-YYYY-MM-DD`).
   When it is empty, the newest `release-*` tag is used (`git ls-remote`).
2. **List services.** A blob-less, no-checkout `git clone --depth=1` of that tag, then
   `git ls-tree HEAD:service`. Each directory under `service/` is one service module.
   `internal` is skipped. No GitHub API calls and no token needed.
   `include_services` / `exclude_services` in `codegen.go` narrow the list.
3. **Render.** Every file goes through `go/format` into a staging directory under the repo root.
   Any error stops the run before existing output is touched.
4. **Swap in.** `clients/` and `internal/compat/` are replaced, and the tag is written to
   `codegen/.sdk-release`.

The output is deterministic: no timestamps, sorted service list. Regenerating at the same tag
changes nothing, so a diff only shows real changes (new or removed services, template edits).

| Env var | Default | Meaning |
|---|---|---|
| `SDK_REF` | newest `release-*` tag | aws-sdk-go-v2 tag to generate from |
| `SDK_REPO` | `https://github.com/aws/aws-sdk-go-v2.git` | git URL or path of the SDK repo |
| `OUT_DIR` | `..` | repository root to write into |

<br>

## How to run

```bash
cd codegen
go generate -tags codegen codegen.go                 # newest release
SDK_REF=release-2026-12-02 go generate -tags codegen codegen.go   # pinned
```

Then bring `go.mod` in line with the generated clients and compile all of them:

```bash
cd ..
go get github.com/aws/aws-sdk-go-v2@latest github.com/aws/aws-sdk-go-v2/config@latest \
  github.com/aws/aws-sdk-go-v2/credentials@latest \
  $(ls clients | sed 's|^_|github.com/aws/aws-sdk-go-v2/service/|; s|$|@latest|')
go mod tidy
go build -tags compat ./internal/compat
make lint test-ci
```

`go mod tidy` keeps every service module because `internal/compat` imports every client
(tidy considers all build tags).

Tests for the generator run offline against a local fake SDK repo:

```bash
make test-codegen
```

<br>

## Automated bump (CI)

`scripts/sdk-bump.sh` (`make sdk-bump`) does the whole cycle: detect a new upstream release,
regenerate, bump `go.mod` and open or update **one** PR on `bot/aws-sdk-bump`. It does not build
or test anything itself: the PR's normal CI (lint, `build-clients`, tests) is the gate, and a red
bot PR is not merged. Locally it is a dry run that prints the PR body; the GitHub Actions
workflow `.github/workflows/sdk-bump.yml` runs it weekly on Sunday night with `DRY_RUN=0`:
Mon 03:00 UTC, i.e. Sun 22:00 Toronto (23:00 in summer; cron is UTC).

- Compared against `codegen/.sdk-release` on `origin/master`: until the PR is merged, every run
  regenerates at the newest release and force-pushes the same branch.
- An approved PR is left alone. A PR open longer than `STALE_DAYS` (14) fails the job (exit 3)
  so Slack alerts. Watch the bot PR's checks: a red check there is how an incompatible SDK
  release shows up.
- Adding or removing a service, or a core minor-version change, writes `.circleci/tag.dat` with
  the next minor version; otherwise the release is a patch. Removed services get the `breaking` label.
- A brand-new service module is often not on proxy.golang.org yet: the proxy fetches it on the
  first request (usually ours) and has it a minute or two later. `go get` is tried 5 times,
  `GO_GET_RETRY_SECS` (120) apart (~8 min). Moving the schedule would not help.

The workflow pushes and opens the PR with the run's own `GITHUB_TOKEN` (commits show as
`github-actions[bot]`); no GitHub token is stored. A push made with `GITHUB_TOKEN` does not start
other GitHub Actions workflows, but CircleCI still builds the bot branch as usual.

GitHub setup (one time, repo admin):

1. Settings → Actions → General:
   - Actions permissions: allow actions (at least `actions/checkout` and `actions/setup-go`).
   - Workflow permissions: tick **Allow GitHub Actions to create and approve pull requests**.
2. Settings → Secrets and variables → Actions → new repository secret `SLACK_BOT_TOKEN`: the
   **checkr** Slack bot token (`xoxb-…`), the same token kitchensink posts with
   (`SLACK_AUTHORIZATION` in AWS Secrets Manager, see `infrastructure-lambda-fns`). When that
   token is rotated, update this secret too. `scripts/slack-post.sh` posts to #checkr-devops
   (`C028EPX7UN7`) with `chat.postMessage`. Messages, one line each, nothing on no-op runs:
   - "New awesome bump PR: <tag>" when a run opens or updates the PR
   - ":red_circle: awesome sdk-bump failed: <run link>" when a run fails (incl. stale PR, exit 3)
3. The `breaking` label exists in the repo.
4. Run it by hand: Actions → sdk-bump → Run workflow (only once the workflow is on `master`).
5. CircleCI: delete the old `nightly-sdk-bump` scheduled trigger (it passes `run-sdk-bump`, which
   the config no longer declares, so every triggered pipeline would fail).

GitHub disables scheduled workflows after 60 days without repository activity; re-enable it
from the Actions tab if that happens.
