#!/usr/bin/env bash
# Attach the archives in a folder to a release: publish.sh <tag> <folder>
# SHA256SUMS gains their lines and keeps everyone else's, so macOS can be
# added after Linux and Windows. Needs gh, GH_TOKEN and GITHUB_REPOSITORY.
set -euo pipefail

tag="${1:?tag}"
cd "${2:?folder}"
new=(chatwright_*)
[[ -e "${new[0]}" ]] || { echo "nothing to publish" >&2; exit 1; }

# Asked for by name first: a download that failed must not pass for a release
# with no SHA256SUMS yet, or the lines in it would be lost.
rm -f SHA256SUMS
has=$(gh release view "$tag" --repo "$GITHUB_REPOSITORY" --json assets --jq '[.assets[].name] | index("SHA256SUMS") != null')
if [[ "$has" == true ]]; then
  gh release download "$tag" --repo "$GITHUB_REPOSITORY" --pattern SHA256SUMS
else
  : > SHA256SUMS
fi
for f in "${new[@]}"; do
  awk -v f="$f" '$2 != f' SHA256SUMS > sums.tmp
  sha256sum "$f" >> sums.tmp
  mv sums.tmp SHA256SUMS
done
sort -k2 -o SHA256SUMS SHA256SUMS
cat SHA256SUMS
# The archives first: a checksum never names a file that isn't there.
gh release upload "$tag" "${new[@]}" --clobber --repo "$GITHUB_REPOSITORY"
gh release upload "$tag" SHA256SUMS --clobber --repo "$GITHUB_REPOSITORY"
