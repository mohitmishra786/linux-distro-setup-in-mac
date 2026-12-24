#!/bin/bash
# Installs the release that belongs to this version of the action.
set -euo pipefail

version=1.1.1
case "$RUNNER_OS-$RUNNER_ARCH" in
    Linux-X64) arch=amd64 sum=747b22f5be6e4b94bdf769aadd91e984a3fd55debdc2660f0ce2c9e7153475bb ;;
    Linux-ARM64) arch=arm64 sum=c220e0b7a96a35150b0d80ab3b9da4779bdf88e260ec3075395c4af042e20809 ;;
    *)
        echo "::error::The DistroLab action needs a Linux runner on x86-64 or Arm64."
        exit 1
        ;;
esac
dir=$RUNNER_TEMP/distrolab-$version
archive=$dir/distrolab.tar.gz
mkdir -p "$dir/bin"
curl --fail --silent --show-error --location --retry 3 --output "$archive" \
    "https://github.com/mohitmishra786/distrolab/releases/download/v$version/distrolab_${version}_linux_$arch.tar.gz"
echo "$sum  $archive" | sha256sum --check --quiet
tar -xzf "$archive" -C "$dir/bin" distrolab
rm "$archive"
echo "$dir/bin" >>"$GITHUB_PATH"
