#!/bin/bash
# Installs the release that belongs to this version of the action.
set -euo pipefail

version=1.1.0
case "$RUNNER_OS-$RUNNER_ARCH" in
    Linux-X64) arch=amd64 sum=30abea335415c184238d4b6f3a1cfcf829e05fc2c617a0e95db2cb4e47a34534 ;;
    Linux-ARM64) arch=arm64 sum=6965263e66a7eb64aa49860c44a19535a184a18c7e28ae365fbe7170816fa4cf ;;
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
