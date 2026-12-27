#!/usr/bin/env bash
# Clones the pinned commits of repositories.tsv into <dir>/repos.
set -euo pipefail
dir=${1:?usage: bench/fetch.sh <dir>}
list=$(cd "$(dirname "$0")" && pwd)/repositories.tsv
mkdir -p "$dir/repos"
fetch() {
  to="$3/repos/$(basename "$1")"
  [ -d "$to/.git" ] && return
  git init -q "$to"
  git -C "$to" fetch -q --depth 1 "https://github.com/$1" "$2"
  git -C "$to" checkout -q FETCH_HEAD
}
export -f fetch
awk -v d="$dir" '{print $1, $2, d}' "$list" | xargs -P 6 -L 1 bash -c 'fetch "$@"' _
