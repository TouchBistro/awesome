#!/usr/bin/env bash
# sdk-bump.sh: regenerate the clients at the newest aws-sdk-go-v2 release, bump go.mod
# and open (or update) one PR on $BOT_BRANCH.
#
# Same script locally (`make sdk-bump`, dry run by default) and in CI.
#
#   detect   newest release-* tag upstream == codegen/.sdk-release on $BASE_REF  -> exit 0
#   generate codegen at that tag
#   bump     go get core/config/credentials + every service @latest; go mod tidy
#   diff     unchanged vs origin/$BOT_BRANCH with an open PR -> exit 0; PR approved -> exit 0
#   publish  commit to $BOT_BRANCH, push --force-with-lease, gh pr create|edit
#
# It does not build or test: the PR's own CI (lint, build-clients, tests) is the gate,
# and a red bot PR is simply not merged.
#
# Env:
#   DRY_RUN=1          (default) stop before commit/push/PR, print the PR body
#   SDK_REF            pin a release tag instead of the newest
#   BASE_REF           branch the bump is measured against (default origin/master)
#   BOT_BRANCH         default bot/aws-sdk-bump
#   GH_TOKEN           required when DRY_RUN=0 (gh CLI)
#   SKIP_FETCH=1       do not fetch origin (local testing)
#   STALE_DAYS         fail the run when the bot PR is older than this (default 14)
#   GO_GET_RETRY_SECS  wait between go get retries (default 120; 5 tries)
#   SDK_BUMP_RESULT    file to append `tag=...` / `pr_url=...` to when a PR was opened or updated
#                      (not on a no-op); CI passes $GITHUB_OUTPUT and posts to Slack from it
#
# Exit codes: 0 ok / nothing to do, 1 error, 3 bot PR is stale (needs a human).
set -euo pipefail

DRY_RUN=${DRY_RUN:-1}
BASE_REF=${BASE_REF:-origin/master}
BOT_BRANCH=${BOT_BRANCH:-bot/aws-sdk-bump}
STALE_DAYS=${STALE_DAYS:-14}
GO_GET_RETRY_SECS=${GO_GET_RETRY_SECS:-120}
SDK_REPO=${SDK_REPO:-https://github.com/aws/aws-sdk-go-v2.git}
RELEASE_FILE=codegen/.sdk-release
SDK=github.com/aws/aws-sdk-go-v2

cd "$(git rev-parse --show-toplevel)"
log() { echo "sdk-bump: $*" >&2; }

if [ "$DRY_RUN" != 1 ]; then
	: "${GH_TOKEN:?GH_TOKEN is required when DRY_RUN=0}"
	for bin in gh jq; do command -v "$bin" >/dev/null || { log "$bin not found"; exit 1; }; done
	if [ -n "$(git status --porcelain)" ]; then
		log "working tree not clean; refusing to publish"
		exit 1
	fi
	case "$BOT_BRANCH" in
	master | main | "${BASE_REF#origin/}")
		log "BOT_BRANCH=$BOT_BRANCH: the bot never pushes to the base branch"
		exit 1
		;;
	esac
fi

[ "${SKIP_FETCH:-0}" = 1 ] || git fetch --quiet origin
git rev-parse --quiet --verify "$BASE_REF^{commit}" >/dev/null || { log "BASE_REF $BASE_REF is not a commit"; exit 1; }
if [ "$DRY_RUN" != 1 ] && [ "$(git rev-parse HEAD)" != "$(git rev-parse "$BASE_REF^{commit}")" ]; then
	log "HEAD is not $BASE_REF; run the bump from an up-to-date checkout of the base branch"
	exit 1
fi
base_release=$(git show "$BASE_REF:$RELEASE_FILE" 2>/dev/null || true)

# ---- detect -----------------------------------------------------------------
if [ -n "${SDK_REF:-}" ]; then
	tag=$SDK_REF
else
	tag=$(git ls-remote --tags --refs "$SDK_REPO" 'release-*' | awk '{sub("refs/tags/","",$2); print $2}' | sort | tail -n1)
fi
[ -n "$tag" ] || { log "could not resolve an aws-sdk-go-v2 release tag"; exit 1; }
log "upstream: $tag, $BASE_REF: ${base_release:-<none>}"

# pr_json prints the bot PR as JSON, or nothing when there is none.
# Any other gh failure aborts: treating an API error as "no PR" could overwrite an approved PR.
pr_json() {
	local out
	if out=$(gh pr view "$BOT_BRANCH" --json number,state,reviewDecision,latestReviews,createdAt,url 2>&1); then
		echo "$out"
	elif grep -qi "no pull requests found" <<<"$out"; then
		return 0
	else
		log "gh pr view failed: $out"
		exit 1
	fi
}

# approved: the PR has an approving review, whether or not reviews are required
approved() {
	jq -e '.reviewDecision == "APPROVED" or ([.latestReviews[]?.state] | index("APPROVED") != null)' <<<"$1" >/dev/null
}

check_stale() {
	[ "$DRY_RUN" = 1 ] && return 0
	local pr created age
	pr=$(pr_json)
	[ -n "$pr" ] && [ "$(jq -r .state <<<"$pr")" = OPEN ] || return 0
	created=$(jq -r '.createdAt | fromdateiso8601' <<<"$pr")
	age=$(( ($(date -u +%s) - created) / 86400 ))
	if [ "$age" -gt "$STALE_DAYS" ]; then
		log "bot PR $(jq -r .url <<<"$pr") has been open $age days (> $STALE_DAYS): needs review/merge"
		exit 3
	fi
}

if [ "$tag" = "$base_release" ]; then
	log "already at $tag; nothing to do"
	check_stale
	exit 0
fi

pr=""
if [ "$DRY_RUN" != 1 ]; then
	pr=$(pr_json)
	if [ -n "$pr" ] && [ "$(jq -r .state <<<"$pr")" = OPEN ] && approved "$pr"; then
		log "bot PR is approved; leaving it alone until merged"
		check_stale
		exit 0
	fi
fi

# ---- generate ---------------------------------------------------------------
(cd codegen && SDK_REF="$tag" SDK_REPO="$SDK_REPO" go run -tags codegen codegen.go)

# ---- bump -------------------------------------------------------------------
core_before=$(git show "$BASE_REF:go.mod" | awk -v m="$SDK" '$1==m {print $2}')
mods=$(
	echo "$SDK@latest $SDK/config@latest $SDK/credentials@latest"
	ls clients | sed "s|^_|$SDK/service/|; s|\$|@latest|"
)
# A new service module is usually not on proxy.golang.org yet: the proxy fetches it on the first
# request (often ours) and has it a minute or two later. Retry rather than fail the run.
for attempt in 1 2 3 4 5; do
	xargs go get <<<"$mods" && break
	[ "$attempt" = 5 ] && { log "go get failed 5 times"; exit 1; }
	log "go get failed (attempt $attempt; new module not on the Go proxy yet?); retrying in ${GO_GET_RETRY_SECS}s"
	sleep "$GO_GET_RETRY_SECS"
done
go mod tidy
core_after=$(awk -v m="$SDK" '$1==m {print $2}' go.mod)
config_before=$(git show "$BASE_REF:go.mod" | awk -v m="$SDK/config" '$1==m {print $2}')
config_after=$(awk -v m="$SDK/config" '$1==m {print $2}' go.mod)

# ---- diff -------------------------------------------------------------------
base_clients=$(git ls-tree -d --name-only "$BASE_REF:clients" | sort)
new_clients=$(ls clients | sort)
added=$(comm -13 <(echo "$base_clients") <(echo "$new_clients") | sed 's/^_//')
removed=$(comm -23 <(echo "$base_clients") <(echo "$new_clients") | sed 's/^_//')

# minor release when the service set or the core minor version changes, patch otherwise
minor() { echo "$1" | cut -d. -f1-2; }
latest_tag=$(git tag --sort=-v:refname | awk 'NR==1')
latest_tag=${latest_tag:-v0.0.0}
if [ -n "$added$removed" ] || [ "$(minor "$core_before")" != "$(minor "$core_after")" ]; then
	IFS=. read -r maj min _ <<<"${latest_tag#v}"
	echo "v$maj.$((min + 1)).0" >.circleci/tag.dat
	bump_kind=minor
else
	bump_kind=patch
fi

list() { if [ -n "$1" ]; then echo "$1" | sed 's/^/- `/; s/$/`/'; else echo "- none"; fi; }
body=$(
	cat <<EOF
Automated aws-sdk-go-v2 bump to [\`$tag\`](https://github.com/aws/aws-sdk-go-v2/releases/tag/$tag) (from \`${base_release:-unknown}\`). DEVOPS-9288

| Module | Before | After |
|---|---|---|
| \`aws-sdk-go-v2\` | \`$core_before\` | \`$core_after\` |
| \`aws-sdk-go-v2/config\` | \`$config_before\` | \`$config_after\` |

Release: **$bump_kind**

### Added services ($(echo -n "$added" | grep -c . || true))
$(list "$added")

### Removed services ($(echo -n "$removed" | grep -c . || true))
$(list "$removed")

Generated by \`scripts/sdk-bump.sh\`. Later weekly runs update this PR in place until it is merged.
EOF
)

if [ "$DRY_RUN" = 1 ]; then
	log "DRY_RUN=1: not committing, pushing or opening a PR. PR body:"
	echo "$body"
	exit 0
fi

remote_sha=$(git rev-parse --quiet --verify "origin/$BOT_BRANCH" || true)
git add -A
# Same tree already pushed: done, unless no PR is open for it (an earlier run pushed but failed
# to open the PR) -- then fall through and publish again so the PR gets created.
if [ -n "$remote_sha" ] && git diff --cached --quiet "$remote_sha" -- &&
	[ -n "$pr" ] && [ "$(jq -r .state <<<"$pr")" = OPEN ]; then
	log "no change vs origin/$BOT_BRANCH"
	# the tree was clean when we started (checked above); put it back
	git reset --quiet --hard && git clean --quiet -fd
	check_stale
	exit 0
fi

# ---- publish ----------------------------------------------------------------
git checkout --quiet -B "$BOT_BRANCH"
git -c user.name="${BOT_GIT_NAME:-awesome-sdk-bot}" -c user.email="${BOT_GIT_EMAIL:-devops@touchbistro.com}" \
	commit --quiet -m "chore(DEVOPS-9288): bump aws-sdk-go-v2 to $tag"
git push --quiet --force-with-lease="$BOT_BRANCH:${remote_sha}" origin "HEAD:refs/heads/$BOT_BRANCH"

title="chore: bump aws-sdk-go-v2 to $tag"
if [ -n "$pr" ] && [ "$(jq -r .state <<<"$pr")" = OPEN ]; then
	gh pr edit "$BOT_BRANCH" --title "$title" --body "$body"
	action=updated
else
	gh pr create --base master --head "$BOT_BRANCH" --title "$title" --body "$body"
	action=opened
fi
if [ -n "$removed" ]; then
	gh pr edit "$BOT_BRANCH" --add-label breaking || log "could not add 'breaking' label (does it exist?)"
fi
pr_url=$(gh pr view "$BOT_BRANCH" --json url -q .url)
log "published ($action) $pr_url"

# Only written when the run changed something; CI uses it to decide whether to post to Slack.
if [ -n "${SDK_BUMP_RESULT:-}" ]; then
	printf 'tag=%s\npr_url=%s\n' "$tag" "$pr_url" >>"$SDK_BUMP_RESULT"
fi
check_stale
