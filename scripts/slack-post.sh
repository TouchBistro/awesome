#!/usr/bin/env bash
# slack-post.sh TEXT: post one mrkdwn line to $SLACK_CHANNEL with chat.postMessage, as the bot
# whose token is $SLACK_BOT_TOKEN (the checkr bot, same as kitchensink). Fails on any Slack error:
# chat.postMessage answers HTTP 200 with {"ok":false,"error":...}, so the body is checked too.
set -euo pipefail
: "${SLACK_BOT_TOKEN:?}" "${SLACK_CHANNEL:?}" "${1:?usage: slack-post.sh TEXT}"
api=${SLACK_API_URL:-https://slack.com/api}
resp=$(jq -n --arg channel "$SLACK_CHANNEL" --arg text "$1" '{channel: $channel, text: $text}' |
	curl -fsS -X POST -H 'Content-Type: application/json; charset=utf-8' \
		-H "Authorization: Bearer $SLACK_BOT_TOKEN" --data @- "$api/chat.postMessage")
if [ "$(jq -r .ok <<<"$resp")" != true ]; then
	echo "slack-post: chat.postMessage failed: $(jq -r '.error // .' <<<"$resp")" >&2
	exit 1
fi
