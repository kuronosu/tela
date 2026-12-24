#!/bin/sh
# Builds an unsigned .ipa of a Tela app for an iPhone, until `tela build` does
# (ADR-378):
#
#   internal/platform/uikit/build.sh ./examples/hello dev.telaui.hello Hello out.ipa
#
# TAGS are the build tags, by default telagpu: the app draws with the GPU
# (ADR-382), and TAGS= leaves it out. ENV holds environment variables for the
# app of a test, which a phone cannot be given otherwise:
#
#   ENV='TELA_GPU_TRACE=1 TELA_RENDERER=cpu' internal/platform/uikit/build.sh ...
#
# It needs Go 1.28 (GO28, by default ~/sdk/go1.28rc1), LLVM's ld64.lld and zip:
# no Mac, no Apple SDK, no C compiler. Whatever installs the .ipa signs it.
set -eu
pkg=$1 id=$2 name=$3 out=$(realpath -m "$4")
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
go=${GO28:-$HOME/sdk/go1.28rc1}
work=$(mktemp -d)
trap 'chmod -R u+w "$work"; rm -r "$work"' EXIT
export GOTOOLCHAIN=local GOROOT="$go"

# purego before its next release, without the check that asks for cgo on iOS:
# Go 1.28's own runtime/cgo does what it needs C for.
version=v0.12.0-alpha.2.0.20261218143009-3285936baefd
purego=$(cd "$root" && GOWORK=off "$go/bin/go" mod download -json "github.com/ebitengine/purego@$version" | sed -n 's/.*"Dir": "\(.*\)".*/\1/p')
cp -r "$purego" "$work/purego"
chmod -R u+w "$work/purego"
rm "$work/purego/is_ios.go"
cp "$root/go.mod" "$work/ios.mod"
cp "$root/go.sum" "$work/ios.sum"
"$go/bin/go" mod edit -replace "github.com/ebitengine/purego=$work/purego" "$work/ios.mod"

(cd "$root" && CGO_ENABLED=0 "$go/bin/go" build -o "$work/iosld" ./internal/platform/uikit/iosld)
app=$work/ipa/Payload/$name.app
mkdir -p "$app"
IOSLD_SOURCES=$go/src:$work/purego GOEXPERIMENT=cgobindings CGO_ENABLED=bindings CC=/nonexistent GOOS=ios GOARCH=arm64 \
	"$go/bin/go" build -modfile="$work/ios.mod" -tags="${TAGS-telagpu}" -trimpath -ldflags="-s -w -extld=$work/iosld" -o "$app/app" "$pkg"
sed "s/APP_ID/$id/; s/APP_NAME/$name/" "$here/Info.plist" >"$app/Info.plist"
cp "$go/lib/time/zoneinfo.zip" "$app/"
if [ -n "${ENV-}" ]; then printf '%s\n' $ENV >"$app/tela.env"; fi
rm -f "$out"
(cd "$work/ipa" && zip -q -r "$out" Payload)
ls -l "$out"
