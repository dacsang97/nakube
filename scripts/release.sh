#!/bin/sh
# Build desktop release artifacts. Temporarily injects signing and update
# configuration, then restores mygo.json even when the build fails.
set -eu

cd "$(dirname "$0")/.."

if [ "$#" -gt 1 ]; then
	echo "usage: scripts/release.sh [darwin/universal|windows/amd64|linux/amd64]" >&2
	exit 2
fi

platforms=${1:-darwin/universal,windows/amd64,linux/amd64}
needs_macos=false
old_ifs=$IFS
IFS=,
for platform in $platforms; do
	case "$platform" in
	darwin/universal | darwin/arm64 | darwin/amd64)
		needs_macos=true
		;;
	windows/amd64 | windows/arm64 | linux/amd64 | linux/arm64) ;;
	*)
		echo "stop: unsupported platform $platform" >&2
		exit 2
		;;
	esac
done
IFS=$old_ifs

if [ -z "${DESKTOP_UPDATE_PUBLIC_KEY:-}" ]; then
	echo "stop: DESKTOP_UPDATE_PUBLIC_KEY is required" >&2
	exit 1
fi
if [ -z "${MYGO_UPDATER_PRIVATE_KEY:-}" ]; then
	echo "stop: MYGO_UPDATER_PRIVATE_KEY is required" >&2
	exit 1
fi

if [ "$needs_macos" = true ]; then
	if [ -z "${MACOS_SIGNING_IDENTITY:-}" ] || [ -z "${NOTARY_KEYCHAIN_PROFILE:-}" ]; then
		echo "stop: macOS releases require MACOS_SIGNING_IDENTITY and NOTARY_KEYCHAIN_PROFILE" >&2
		exit 1
	fi
	case "$MACOS_SIGNING_IDENTITY" in
	"Developer ID Application: "*) ;;
	*)
		echo "stop: MACOS_SIGNING_IDENTITY must be a Developer ID Application identity" >&2
		exit 1
		;;
	esac
fi

repo=${DESKTOP_UPDATE_GITHUB:-${GITHUB_REPOSITORY:-}}
if [ -z "$repo" ]; then
	remote=$(git remote get-url origin 2>/dev/null || true)
	case "$remote" in
	https://github.com/*) repo=${remote#https://github.com/} ;;
	ssh://git@github.com/*) repo=${remote#ssh://git@github.com/} ;;
	git@github.com:*) repo=${remote#git@github.com:} ;;
	esac
	repo=${repo%.git}
	repo=${repo%/}
fi
if [ -z "$repo" ]; then
	echo "stop: DESKTOP_UPDATE_GITHUB or GITHUB_REPOSITORY must name the owner/repo release repository" >&2
	exit 1
fi

if command -v python3 >/dev/null 2>&1; then
	python=python3
elif command -v python >/dev/null 2>&1; then
	python=python
else
	echo "stop: python3 is required" >&2
	exit 1
fi

base=$(mktemp)
cp mygo.json "$base"
cleanup() {
	cp "$base" mygo.json
	rm -f "$base"
}
trap cleanup EXIT
macos_identity=
notary_profile=
notary_keychain=
if [ "$needs_macos" = true ]; then
	macos_identity=$MACOS_SIGNING_IDENTITY
	notary_profile=$NOTARY_KEYCHAIN_PROFILE
	notary_keychain=${NOTARY_KEYCHAIN:-}
fi

"$python" - "$macos_identity" "$notary_profile" "$notary_keychain" "$repo" "$DESKTOP_UPDATE_PUBLIC_KEY" <<'PY'
import json
import re
import sys

identity, profile, keychain, repo, public_key = sys.argv[1:6]
if not re.fullmatch(r"[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+", repo):
    raise SystemExit(f"stop: {repo!r} is not a GitHub owner/repo")
public_key = "".join(public_key.split())
if not public_key:
    raise SystemExit("stop: DESKTOP_UPDATE_PUBLIC_KEY is empty")

path = "mygo.json"
with open(path) as f:
    cfg = json.load(f)

cfg["updates"] = {
    "github": repo,
    "tagPrefix": "desktop-v",
    "publicKey": public_key,
    "deltas": 3,
}
if identity:
    macos = cfg.setdefault("macos", {})
    macos["signingIdentity"] = identity
    macos["notarize"] = {"keychainProfile": profile}
    if keychain:
        macos["notarize"]["keychain"] = keychain
linux = cfg.setdefault("linux", {})
linux["webview"] = False
linux.setdefault("maintainer", "NaKube")

with open(path, "w") as f:
    json.dump(cfg, f, indent=2)
    f.write("\n")
PY

go tool mygo build -platform "$platforms"
