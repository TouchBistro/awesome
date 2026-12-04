#!/usr/bin/env bash
# gh-app-token.sh: mint a short-lived (1h) GitHub App installation token for one repo and print
# shell `export` lines for it plus the App's bot git identity. CI appends them to $BASH_ENV, so
# the token never reaches the job log and no long-lived GitHub token is stored anywhere.
#
#   GH_APP_ID           App ID (or Client ID) of the GitHub App
#   GH_APP_PRIVATE_KEY  the App's private key: PEM text, or the PEM base64-encoded on one line
#   GH_REPO             owner/name; the App must be installed on it
#   GITHUB_API_URL      default https://api.github.com
#
# Output: export GH_TOKEN=... / BOT_GIT_NAME=<slug>[bot] / BOT_GIT_EMAIL=<id>+<slug>[bot]@users.noreply.github.com
set -euo pipefail
: "${GH_APP_ID:?}" "${GH_APP_PRIVATE_KEY:?}" "${GH_REPO:?}"
api=${GITHUB_API_URL:-https://api.github.com}

# the key is only ever passed through a pipe, never written to disk
pem() {
	if grep -q -- "-----BEGIN" <<<"$GH_APP_PRIVATE_KEY"; then
		printf '%s\n' "$GH_APP_PRIVATE_KEY"
	else
		tr -d ' \n' <<<"$GH_APP_PRIVATE_KEY" | openssl base64 -d -A
	fi
}

# App JWT (RS256), valid 9 min; iat backdated 60s for clock skew
b64url() { openssl base64 -A | tr '+/' '-_' | tr -d '='; }
now=$(date +%s)
header=$(printf '{"alg":"RS256","typ":"JWT"}' | b64url)
payload=$(printf '{"iat":%d,"exp":%d,"iss":"%s"}' $((now - 60)) $((now + 540)) "$GH_APP_ID" | b64url)
sig=$(printf '%s.%s' "$header" "$payload" | openssl dgst -sha256 -sign <(pem) -binary | b64url)
jwt="$header.$payload.$sig"

api_call() {
	local out
	if ! out=$(curl -sS --fail-with-body -H "Accept: application/vnd.github+json" -H "X-GitHub-Api-Version: 2022-11-28" "$@" 2>&1); then
		# 404 on /repos/.../installation = App not installed on the repo; 401 = wrong App ID/key
		echo "gh-app-token: ${*: -1} failed: $out" >&2
		return 1
	fi
	echo "$out"
}

need() { [ -n "$2" ] && [ "$2" != null ] || { echo "gh-app-token: could not get $1" >&2; exit 1; }; }
installation=$(api_call -H "Authorization: Bearer $jwt" "$api/repos/$GH_REPO/installation" | jq -r .id)
need installation "$installation"
slug=$(api_call -H "Authorization: Bearer $jwt" "$api/app" | jq -r .slug)
need slug "$slug"
# token limited to this one repo, with whatever permissions the App was granted
token=$(api_call -X POST -H "Authorization: Bearer $jwt" -d "{\"repositories\":[\"${GH_REPO#*/}\"]}" \
	"$api/app/installations/$installation/access_tokens" | jq -r .token)
need token "$token"
bot_id=$(api_call -H "Authorization: Bearer $token" "$api/users/$slug%5Bbot%5D" | jq -r .id)
need bot_id "$bot_id"
echo "gh-app-token: minted token for $GH_REPO as $slug[bot]" >&2
printf 'export GH_TOKEN=%q\nexport BOT_GIT_NAME=%q\nexport BOT_GIT_EMAIL=%q\n' \
	"$token" "$slug[bot]" "$bot_id+$slug[bot]@users.noreply.github.com"
