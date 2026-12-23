#!/bin/sh
# Records the output of the real command for the tests.
#
#   test/record.sh path/to/distrolab
set -eu
distrolab=$(realpath "$1")
cd "$(dirname "$0")/testdata"
out=../recorded
mkdir -p $out
on=ubuntu-24.04,fedora,alpine,arch

record() {
    name=$1
    shift
    "$distrolab" "$@" --format json >"$out/$name.json" || test $? -eq 1
}

for file in main.c broken.c broken.rs broken.go crash.c; do
    record "run-$file" run --on $on "./$file"
done
record run-project run --on $on
record diff-main.c diff --on $on ./main.c
record diff-project diff --on $on
record list list
