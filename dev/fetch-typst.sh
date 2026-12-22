#!/bin/sh
# Downloads the Typst release that Invigil draws certificates with into the
# directory given (default: bin), checking it against the SHA-256 below. The
# Dockerfile, `make typst` and CI all use this script, so they get the same
# build. To move to a new release, change the version and both checksums
# (they are listed with each asset on the release's GitHub page).
#
#   sh dev/fetch-typst.sh [dir]
set -eu

VERSION=0.15.1
SHA256_X86_64=a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c
SHA256_AARCH64=5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee

dest=${1:-bin}
case "$(uname -m)" in
x86_64 | amd64) arch=x86_64 sum=$SHA256_X86_64 ;;
aarch64 | arm64) arch=aarch64 sum=$SHA256_AARCH64 ;;
*)
	echo "fetch-typst: no pinned Typst build for $(uname -m)" >&2
	exit 1
	;;
esac
name=typst-$arch-unknown-linux-musl

if [ -x "$dest/typst" ] && "$dest/typst" --version | grep -q "^typst $VERSION "; then
	exit 0
fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
curl -fsSL --proto '=https' --tlsv1.2 -o "$tmp/$name.tar.xz" \
	"https://github.com/typst/typst/releases/download/v$VERSION/$name.tar.xz"
echo "$sum  $tmp/$name.tar.xz" | sha256sum -c - >/dev/null
tar -xJf "$tmp/$name.tar.xz" -C "$tmp"
mkdir -p "$dest"
install -m 0755 "$tmp/$name/typst" "$dest/typst"
"$dest/typst" --version
