#!/usr/bin/env bash
set -euo pipefail

cd -- "$(dirname -- "${BASH_SOURCE[0]}")"

old='github.com/dlukt/templ-datastar-starter'
usage() { printf 'Usage: %s [owner/repository | module/path]\n' "$0"; }
fail() { printf 'Error: %s\n' "$*" >&2; exit 1; }

if [[ ${1:-} == -h || ${1:-} == --help ]]; then
    usage
    exit 0
fi
(( $# <= 1 )) || { usage >&2; exit 1; }
if (( $# == 0 )); then
    read -r -p 'New Go module path (or GitHub owner/repository): ' new || fail 'No module path provided.'
else
    new=$1
fi

# Accept GitHub shorthand as well as a full module path on any host.
if [[ $new =~ ^[A-Za-z0-9_-]+/[A-Za-z0-9_.-]+$ ]]; then
    new="github.com/$new"
fi
# Restrict input to ordinary Go module paths and exclude sed metacharacters.
if [[ ! $new =~ ^[a-z0-9][a-z0-9.-]*\.[a-z0-9][a-z0-9.-]*(/[A-Za-z0-9_~-][A-Za-z0-9_.~-]*)+$ || $new == *..* || $new == *. || $new == *./* ]]; then
    fail 'Use a module path such as github.com/your-org/your-project (without a URL scheme or trailing slash).'
fi
[[ $new != "$old" ]] || fail 'The new module path must differ from the starter path.'
[[ -f go.mod ]] || fail 'go.mod not found.'
IFS= read -r module_line < go.mod
if [[ $module_line == "module $new" ]]; then
    printf 'Module path already set to %s; continuing.\n' "$new"
    exit 0
fi
[[ $module_line == "module $old" ]] || fail 'This project already has a different module path; use its current path to resume initialization.'
[[ $(git rev-parse --show-prefix) == '' ]] || fail 'Run this script in the root of a Git checkout.'

# Search tracked text files only; exclude this one-time initializer itself.
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
if git grep -Ilz -F -e "$old" -- . ':!init.sh' > "$tmp/files"; then
    :
else
    fail 'Could not find starter module references in tracked files.'
fi

while IFS= read -r -d '' file; do
    [[ -f $file && ! -L $file ]] || fail "Not a regular file: $file"
    sed "s|github\\.com/dlukt/templ-datastar-starter|$new|g" "$file" > "$tmp/replacement"
    cat "$tmp/replacement" > "$file"
    printf 'Updated %s\n' "$file"
done < "$tmp/files"

printf '\nModule path set to %s.\n' "$new"
