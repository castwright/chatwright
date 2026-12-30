#!/usr/bin/env bash
# Announce a published release in Discord, or check that the webhook works
# without posting anything.
#
#   .github/scripts/announce-discord.sh post v1.2.3
#   .github/scripts/announce-discord.sh check
#
# DISCORD_RELEASES_WEBHOOK is the webhook's address. Unset means there's
# nothing to announce to (forks), and that's not an error. The address is a
# secret: anyone who has it can post. So it goes to curl on stdin, never in
# its arguments, and nothing here prints it.
#
# `post` reads the release with gh, so it needs GH_TOKEN and GH_REPO. It
# doesn't retry: a timeout can hide a post that worked, and two announcements
# are worse than a failed job you can run again.
set -euo pipefail

die() { echo "::error::$*" >&2; exit 1; }

mode="${1:-}"
tag="${2:-}"
case "$mode" in
  post) [ -n "$tag" ] || die "usage: $0 post <tag>" ;;
  check) ;;
  *) die "usage: $0 post <tag> | check" ;;
esac

webhook="${DISCORD_RELEASES_WEBHOOK:-}"
if [ -z "$webhook" ]; then
  echo "::notice::DISCORD_RELEASES_WEBHOOK isn't set, so nothing goes to Discord."
  exit 0
fi
[[ "$webhook" =~ ^https://(discord|discordapp)\.com/api/webhooks/[0-9]+/[A-Za-z0-9_-]+$ ]] ||
  die "DISCORD_RELEASES_WEBHOOK isn't a Discord webhook address."

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# call <query> <curl args...>: prints the HTTP status, leaves the answer in
# $work/answer.
call() {
  local query="$1"
  shift
  printf 'url = "%s%s"\n' "$webhook" "$query" |
    curl --config - --silent --show-error --max-time 30 \
      --output "$work/answer" --write-out '%{http_code}' "$@"
}

if [ "$mode" = check ]; then
  # Discord answers with the webhook's details, address included. Don't print it.
  status="$(call "")" || die "Couldn't reach Discord."
  [ "$status" = 200 ] || die "Discord doesn't know this webhook (HTTP $status)."
  echo "The Discord webhook works. Nothing was posted."
  exit 0
fi

gh release view "$tag" --json body,url,isDraft,isPrerelease,assets > "$work/release.json"
if [ "$(jq '.isDraft or .isPrerelease' "$work/release.json")" = true ]; then
  echo "::notice::$tag is a draft or a pre-release, so it isn't announced."
  exit 0
fi

# release-please's notes, made to read well in Discord: no version heading (the
# title has it), no scopes or commit links, and cut between lines if it's long.
jq -r .body "$work/release.json" | tr -d '\r' | sed -E \
  -e '/^## /d' \
  -e 's/^### (.*)$/**\1**/' \
  -e 's/^\* (\*\*[^*]+:\*\* )?/• /' \
  -e 's/ \(\[[0-9a-f]{7,40}\]\([^)]*\)\)//g' |
  awk 'NF { if (/^\*\*/ && n) print ""; print; n++ }' |
  awk '{ size += length($0) + 1 } size <= 1500 { print; next } !cut++ { print "…" }' > "$work/notes"

# The Mac builds can land hours after the rest, so say so when they're missing.
jq -n --arg tag "$tag" --rawfile notes "$work/notes" --slurpfile release "$work/release.json" '{
  allowed_mentions: { parse: [] },
  embeds: [{
    title: "Chatwright \($tag)",
    url: $release[0].url,
    description: ($notes + "\n[Download it](\($release[0].url))"
      + if any($release[0].assets[]; .name | contains("_darwin_")) then ""
        else ". The macOS downloads are still on their way." end)
  }]
}' > "$work/message.json"

# wait=true makes Discord say whether the message really went out.
status="$(call "?wait=true" --header 'Content-Type: application/json' \
  --data-binary "@$work/message.json")" ||
  die "Couldn't tell if Discord got the announcement. Look in the channel before running this again."
[ "$status" = 200 ] ||
  die "Discord refused the announcement (HTTP $status): $(jq -r '.message // empty' "$work/answer" 2>/dev/null || true)"
echo "Announced $tag on Discord."
