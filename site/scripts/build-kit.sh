#!/usr/bin/env bash
# Builds examples/kit, the gallery of package kit, for the browser into
# site/public/kit, which the site serves at /kit/. The first build takes a few
# minutes: it compresses the program.
set -euo pipefail
export CGO_ENABLED=0

site="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cd "$site/.."
go run ./cmd/tela build -web -icon site/public/favicon.svg -o "$tmp/kit" ./examples/kit
rm -rf "$site/public/kit"
mv "$tmp/kit" "$site/public/kit"
