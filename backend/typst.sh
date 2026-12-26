#!/bin/sh
# Brings Typst, the program that makes the PDF files, in the version that is tested here:
#
#   ./typst.sh DIRECTORY [amd64|arm64]
#
# Then DIRECTORY has `typst` and its license. Tell where it is in MD_TYPST_PATH.
set -eu

version=0.15.1
directory=$1
case "${2:-$(uname -m)}-$(uname -s)" in
  amd64-Linux | x86_64-Linux) name=x86_64-unknown-linux-musl sum=a6d077d0a95eed5a2eba715b2dae06be954f624ccbf85758a03f389ded33118c ;;
  arm64-Linux | aarch64-Linux) name=aarch64-unknown-linux-musl sum=5aa8d74a3d906e60ea12a66ac2f37f8eef1b14cbad7182a745e393a10c23dcee ;;
  arm64-Darwin) name=aarch64-apple-darwin sum=48f62ed034aa3a7978309579ac6ca00045e2ef0da73114e8af27cfd8e74dc05a ;;
  x86_64-Darwin) name=x86_64-apple-darwin sum=7f9fdd9584866245de9a79e0add8f9236fae6f40a8a45e2c4771ccc14db4e0fa ;;
  *) echo "Typst has no program for this system." >&2; exit 1 ;;
esac

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
from="https://github.com/typst/typst/releases/download/v$version/typst-$name.tar.xz"
if command -v curl > /dev/null; then curl -sSfL --retry 3 -o "$work/typst.tar.xz" "$from"; else wget -q -O "$work/typst.tar.xz" "$from"; fi
if command -v sha256sum > /dev/null; then check=sha256sum; else check="shasum -a 256"; fi
echo "$sum  $work/typst.tar.xz" | $check -c - > /dev/null || { echo "What was downloaded is not the Typst that is expected." >&2; exit 1; }
tar -xJf "$work/typst.tar.xz" -C "$work"
mkdir -p "$directory"
mv "$work/typst-$name/typst" "$work/typst-$name/LICENSE" "$work/typst-$name/NOTICE" "$directory/"
