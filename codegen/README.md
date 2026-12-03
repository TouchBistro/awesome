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
bot PR is not merged. Locally it is a dry run that prints the PR body; CI runs it with
`DRY_RUN=0`.

- Compared against `codegen/.sdk-release` on `origin/master`: until the PR is merged, every run
  regenerates at the newest release and force-pushes the same branch.
- An approved PR is left alone. A PR open longer than `STALE_DAYS` (14) fails the job (exit 3)
  so Slack alerts. Watch the bot PR's checks: a red check there is how an incompatible SDK
  release shows up.
- Adding or removing a service, or a core minor-version change, writes `.circleci/tag.dat` with
  the next minor version; otherwise the release is a patch. Removed services get the `breaking` label.

CircleCI setup (one time):

1. Secrets come from the `org-global` context: `GH_TOKEN` (needs contents, pull requests and
   issues write on this repo) and `SLACK_ACCESS_TOKEN` (the CircleCI Slack bot). Failures post to
   #checkr-devops (`channel:` on the `slack/notify` step); invite the bot to that channel.
   A run that opens or updates the bot PR also posts "New awesome bump PR: <tag>" there;
   no-op runs post nothing.
2. Project Settings → Triggers: schedule `nightly-sdk-bump` on `master`, pipeline parameter
   `run-sdk-bump: true`. Any manual pipeline run with that parameter does the same.
3. Create the `breaking` label in the GitHub repo.
