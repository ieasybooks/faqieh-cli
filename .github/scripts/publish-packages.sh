#!/usr/bin/env bash
set -euo pipefail

: "${RELEASE_TAG:?RELEASE_TAG is required}"
script_dir=$(cd "$(dirname "$0")" && pwd)
metadata_dir=$(mktemp -d)
trap 'rm -rf "$metadata_dir"' EXIT

# Rerunning an older release must never roll package managers back.
latest=$(gh api repos/ieasybooks/faqieh-cli/releases/latest --jq .tag_name)
if [[ "$RELEASE_TAG" != "$latest" ]]; then
  printf 'Skipping %s; latest release is %s\n' "$RELEASE_TAG" "$latest"
  exit 0
fi
gh api "repos/ieasybooks/faqieh-cli/releases/tags/$RELEASE_TAG" > "$metadata_dir/release.json"
gh release download "$RELEASE_TAG" --repo ieasybooks/faqieh-cli --pattern SHA256SUMS --dir "$metadata_dir"
python3 "$script_dir/render-packages.py" "$metadata_dir/release.json" "$metadata_dir/SHA256SUMS" "$1" "$2"

publish() {
  local package_repo=$1 manifest=$2
  git -C "$package_repo" config user.name 'github-actions[bot]'
  git -C "$package_repo" config user.email '41898282+github-actions[bot]@users.noreply.github.com'
  git -C "$package_repo" add -- "$manifest"
  if ! git -C "$package_repo" diff --cached --quiet; then
    git -C "$package_repo" commit -m "Update Faqieh to $RELEASE_TAG"
    git -C "$package_repo" push origin HEAD:main
  fi
}
publish "$1" Formula/faqieh.rb
publish "$2" bucket/faqieh.json
