#!/usr/bin/env bash
set -euo pipefail

# Reuse a commit's tag when retrying a failed or already-published release.
tag=$(git tag --points-at HEAD --sort=version:refname | awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/ {tag=$0} END {print tag}')
if [[ -n "$tag" ]]; then
  printf '%s\n' "$tag"
  exit 0
fi

latest=$(git tag --sort=version:refname | awk '/^v[0-9]+\.[0-9]+\.[0-9]+$/ {tag=$0} END {print tag}')
latest=${latest:-v0.0.0}
patch=${latest##*.}
printf '%s.%d\n' "${latest%.*}" "$((10#$patch + 1))"
