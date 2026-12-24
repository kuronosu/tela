#!/usr/bin/env bash
# Builds the examples that run in a browser into site/public: the gallery of
# package kit at /kit/, and the others at /apps/<name>/, where the pages of
# /examples/ show them.
#
#   scripts/build-apps.sh             all of them
#   scripts/build-apps.sh kit chat    only these
set -euo pipefail
export CGO_ENABLED=0

all=(kit dashboard settings login chat player canvas texture hello counter)
cd "$(dirname "${BASH_SOURCE[0]}")/../.."
root="$PWD"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
go build -o "$tmp/tela" ./cmd/tela

for name in "${@:-${all[@]}}"; do
  out="$root/site/public/apps/$name"
  if [ "$name" = kit ]; then out="$root/site/public/kit"; fi
  # GitHub Pages compresses the files itself, so the compressed copies would
  # only make the site three times as large. With nothing but go in the PATH,
  # tela does not find brotli, which takes a minute for each program.
  (cd "examples/$name" && PATH="$(dirname "$(command -v go)")" "$tmp/tela" build -web -o "$out" . >"$tmp/log" 2>&1) ||
    { cat "$tmp/log"; exit 1; }
  rm -f "$out"/*.br "$out"/*.gz
  echo "$name: $(du -sh "$out" | cut -f1)"
done
