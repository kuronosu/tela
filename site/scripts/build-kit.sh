#!/usr/bin/env bash
# Builds examples/kit, the gallery of package kit, for the browser into
# site/public/kit, which the site serves at /kit/. It takes a few minutes when
# the program changed, to compress it.
set -euo pipefail
export CGO_ENABLED=0

cd "$(dirname "${BASH_SOURCE[0]}")/../.."
go run ./cmd/tela build -web -o site/public/kit ./examples/kit
