#!/bin/sh
# Builds an APK of a Tela app, until `tela build` does (ADR-382):
#
#   internal/platform/android/build.sh ./examples/hello dev.telaui.hello Hello out.apk [arch...]
#
# arch is amd64 (an emulator) or arm64 (a phone); both by default. TAGS are the
# build tags, telagpu by default: the program draws with the phone's GPU
# (TAGS= builds without it, and without purego). MICROPHONE, CAMERA and LOCATION,
# not empty, let the app ask for each. It needs Go 1.28 (GO28, by default
# ~/sdk/go1.28rc1), clang and lld as a linker, a JDK, patch, and the SDK's
# platform 36 and build tools 36 (ANDROID_HOME). It needs no NDK and compiles no
# C.
set -eu
pkg=$1 id=$2 name=$3 out=$(realpath -m "$4")
shift 4
[ $# -gt 0 ] || set -- amd64 arm64
here=$(cd "$(dirname "$0")" && pwd)
sdk=${ANDROID_HOME:-$HOME/Android/Sdk}
go=${GO28:-$HOME/sdk/go1.28rc1}
bt=$sdk/build-tools/36.0.0 jar=$sdk/platforms/android-36/android.jar
tags=${TAGS-telagpu}
work=$(mktemp -d)
trap 'chmod -R u+w "$work"; rm -r "$work"' EXIT
export GOTOOLCHAIN=local GOROOT="$go"

# purego before its next release, with what it lacks for this kind of build
# (shim/purego.patch), through a copy of the program's go.mod.
version=v0.12.0-alpha.2.0.20261218143009-3285936baefd
purego=$(cd "$work" && GOWORK=off "$go/bin/go" mod download -json "github.com/ebitengine/purego@$version" | sed -n 's/.*"Dir": "\(.*\)".*/\1/p')
cp -r "$purego" "$work/purego"
chmod -R u+w "$work/purego"
patch -s -d "$work/purego" -p1 <"$here/shim/purego.patch"
gomod=$("$go/bin/go" env GOMOD)
cp "$gomod" "$work/android.mod"
cp "${gomod%.mod}.sum" "$work/android.sum"
"$go/bin/go" mod edit -replace "github.com/ebitengine/purego=$work/purego" "$work/android.mod"

# The program, for each architecture at once.
build() {
	case $1 in
	amd64) abi=x86_64 triple=x86_64 ;;
	arm64) abi=arm64-v8a triple=aarch64 ;;
	*) echo "build.sh: unknown architecture $1" >&2; exit 2 ;;
	esac
	mkdir -p "$work/stub-$1" "$work/apk/lib/$abi"
	# Empty libraries stand for the system's: the linker writes their names
	# down, and the phone's loader finds the symbols.
	for l in c dl log android aaudio mediandk; do
		clang --target=$triple-linux-android31 -shared -nostdlib -fuse-ld=lld -Wl,-soname,lib$l.so -o "$work/stub-$1/lib$l.so" -x assembler /dev/null
	done
	cat >"$work/ld-$1" <<LD
#!/bin/sh
exec clang --target=$triple-linux-android31 -fuse-ld=lld -nostdlib "-L$work/stub-$1" "\$@" -Wl,--no-as-needed -landroid -laaudio -lmediandk -llog -ldl -lc -Wl,--unresolved-symbols=ignore-all -Wl,-z,max-page-size=16384
LD
	chmod +x "$work/ld-$1"
	GOEXPERIMENT=cgobindings CGO_ENABLED=bindings CC=/nonexistent GOOS=android GOARCH=$1 \
		"$go/bin/go" build -modfile="$work/android.mod" -tags="$tags" -trimpath -buildmode=c-shared -ldflags="-s -w -extld=$work/ld-$1" -o "$work/apk/lib/$abi/libapp.so" "$pkg"
	rm "$work/apk/lib/$abi/libapp.h" 2>/dev/null || true
}
pids=
for arch; do build "$arch" & pids="$pids $!"; done
for p in $pids; do wait "$p"; done

mkdir "$work/classes"
javac -nowarn -source 11 -target 11 -Xlint:-options -classpath "$jar" -d "$work/classes" "$here"/shim/dev/telaui/*.java
"$bt/d8" --min-api 31 --lib "$jar" --output "$work/apk" "$work"/classes/dev/telaui/*.class
sed "s/APP_ID/$id/; s/APP_NAME/$name/" "$here/shim/AndroidManifest.xml" >"$work/AndroidManifest.xml"
# may lets the app ask for a permission.
may() {
	sed -i 's|^    <application|    <uses-permission android:name="android.permission.'"$1"'" />\n&|' "$work/AndroidManifest.xml"
}
# optional has the store offer the app also to phones without a part, which the
# permission would otherwise ask for.
optional() {
	sed -i 's|^    <application|    <uses-feature android:name="android.hardware.'"$1"'" android:required="false" />\n&|' "$work/AndroidManifest.xml"
}
if [ -n "${MICROPHONE:-}" ]; then may RECORD_AUDIO; fi
if [ -n "${CAMERA:-}" ]; then may CAMERA; optional camera; optional camera.autofocus; fi
if [ -n "${LOCATION:-}" ]; then may ACCESS_COARSE_LOCATION; may ACCESS_FINE_LOCATION; optional location; optional location.gps; optional location.network; fi
"$bt/aapt2" link -I "$jar" --manifest "$work/AndroidManifest.xml" -o "$work/base.apk"
# Stored, not compressed: the system maps the library from the APK.
(cd "$work/apk" && zip -q -0 -r "$work/base.apk" .)
"$bt/zipalign" -f -P 16 4 "$work/base.apk" "$work/aligned.apk"

key=$HOME/.android/debug.keystore
[ -f "$key" ] || keytool -genkeypair -keystore "$key" -storepass android -keypass android -alias androiddebugkey \
	-keyalg RSA -keysize 2048 -validity 10000 -dname "CN=Android Debug,O=Android,C=US" >/dev/null 2>&1
"$bt/apksigner" sign --ks "$key" --ks-pass pass:android --out "$out" "$work/aligned.apk"
ls -l "$out"
