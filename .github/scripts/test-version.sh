#!/usr/bin/env bash
set -euo pipefail

version_script="$(cd "$(dirname "$0")" && pwd)/next-version.sh"
test_repo=$(mktemp -d)
trap 'rm -rf "$test_repo"' EXIT
git init -q "$test_repo"
cd "$test_repo"
git config user.name 'Version test'
git config user.email 'version-test@example.invalid'

expect_version() {
  actual=$(bash "$version_script")
  if [[ "$actual" != "$1" ]]; then
    printf 'Expected %s, got %s\n' "$1" "$actual" >&2
    exit 1
  fi
}

git -c core.hooksPath=/dev/null commit -q --allow-empty -m initial
expect_version v0.0.1
git tag v0.0.1
expect_version v0.0.1
git -c core.hooksPath=/dev/null commit -q --allow-empty -m next
expect_version v0.0.2
git tag v0.0.9
git tag v0.0.10-rc.1
git tag unrelated
git -c core.hooksPath=/dev/null commit -q --allow-empty -m later
expect_version v0.0.10
git tag v0.0.10
git -c core.hooksPath=/dev/null commit -q --allow-empty -m latest
expect_version v0.0.11
git checkout -q v0.0.1
expect_version v0.0.1
printf 'Automatic version tests passed\n'
