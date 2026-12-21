#!/bin/bash
# Prints an issue body listing upstream multichat commits since the last
# port that touch YouTube's internal API, or nothing when there are none.
# SINCE overrides .github/upstream-ported (for trying it out).
set -euo pipefail
here="$(cd "$(dirname "$0")/../.." && pwd)"
since="${SINCE:-$(grep -v '^#' "$here/.github/upstream-ported" | tr -d '[:space:]')}"
paths=(lib/youtube.js lib/viewers.js)
repos=(IamMrCupp/megarohas_multichat megarohas/megarohas_multichat)

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
git -C "$work" init -q
for i in "${!repos[@]}"; do
  git -C "$work" remote add "r$i" "https://github.com/${repos[$i]}.git"
  git -C "$work" fetch -q --filter=blob:none "r$i" main
done
git -C "$work" cat-file -e "$since^{commit}" 2>/dev/null || { echo "::error::$since isn't in the fork's history" >&2; exit 1; }

found=""
for i in "${!repos[@]}"; do
  repo="${repos[$i]}"
  lines=""
  while IFS=$'\t' read -r sha date subject; do
    [ -n "$sha" ] || continue
    # shellcheck disable=SC2016 # literal backticks: Markdown code
    files="$(git -C "$work" show --name-only --format= "$sha" -- "${paths[@]}" | sed 's/.*/`&`/' | paste -sd, - | sed 's/,/, /g')"
    lines+="- [\`${sha:0:7}\`](https://github.com/$repo/commit/$sha) $date — $subject ($files)"$'\n'
  done < <(git -C "$work" log --format='%H%x09%cs%x09%s' "$since..r$i/main" -- "${paths[@]}")
  if [ -n "$lines" ]; then
    owner="${repo%%/*}"
    found+=$'\n'"**$repo** — [all changes since the port](https://github.com/IamMrCupp/megarohas_multichat/compare/${since:0:12}...$owner:main)"$'\n\n'"$lines"
  fi
done

[ -n "$found" ] || exit 0
# shellcheck disable=SC2016 # literal backticks: Markdown code
cat <<BODY
<!-- upstream-watch -->
multichat's YouTube code has changed since Chatwright's port (\`${since:0:7}\`). These commits touch $(printf '`%s` ' "${paths[@]}" | sed 's/ $//; s/` `/` or `/g'), the parts that read YouTube's undocumented internal API:
$found
To close this, port what applies, move \`.github/upstream-ported\` to the commit ported up to, and close the issue. Found by the weekly upstream watch (\`.github/workflows/upstream-watch.yml\`).
BODY
