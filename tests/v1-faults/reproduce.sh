#!/bin/bash
# Reproduces the faults recorded for DistroLab 1.0.7 against its own source.
#
# Usage: tests/v1-faults/reproduce.sh [fault number...]
#
# The 1.0.7 source comes from git history, so this keeps working after the old
# files leave the tree. It needs Docker, Node.js and npm. A line starting with
# REPRODUCED means the fault was seen, NOT REPRODUCED means it was not, and
# SKIPPED means this machine cannot show it.

set -u -o pipefail

V1_COMMIT=85807bf3b0693ddccad328583efc88c84b544db5
HERE="$(cd "$(dirname "$0")" && pwd)"
REPO="$(git -C "$HERE" rev-parse --show-toplevel)"
WORK="$(mktemp -d)"
V1="$WORK/v1"
STUBS="$WORK/stubs"
MACHINE="$(uname -m)"

mkdir -p "$V1" "$STUBS"
git -C "$REPO" archive "$V1_COMMIT" | tar -x -C "$V1" || exit 1
export COMPOSE_PROJECT_NAME="distrolab-v1-faults"

# 1.0.7 calls the standalone docker-compose program. Hosts with only the
# compose plugin do not have it, so give the scripts an equivalent.
SHIMS="$WORK/shims"
mkdir -p "$SHIMS"
if ! command -v docker-compose >/dev/null 2>&1; then
    printf '#!/bin/sh\nexec docker compose "$@"\n' >"$SHIMS/docker-compose"
    chmod +x "$SHIMS/docker-compose"
fi
export PATH="$PATH:$SHIMS"

cleanup() {
    (cd "$V1" && docker-compose down --timeout 1 >/dev/null 2>&1)
    rm -rf "$WORK"
}
trap cleanup EXIT

result() { # result <number> <0 when reproduced> <evidence>
    if [ "$2" -eq 0 ]; then
        echo "REPRODUCED $1: $3"
    else
        echo "NOT REPRODUCED $1: $3"
        touch "$WORK/missed"
    fi
}

# Containers for linux/amd64 only start where the host is amd64 or emulates it.
can_run_amd64() {
    docker run --rm --platform linux/amd64 ubuntu:22.04 true >/dev/null 2>&1
}

# The old scripts use fixed container names and would run in somebody's existing
# environment instead of this one.
if [ -n "$(docker ps --all --quiet --filter name=linux-book-)" ]; then
    echo "linux-book- containers already exist. Remove them before running this." >&2
    exit 2
fi

fault_1() {
    # A stand-in engine that answers "ps" and fails everything else, so that
    # every one of the 15 distributions fails.
    mkdir -p "$STUBS/failing"
    for name in docker docker-compose; do
        printf '#!/bin/sh\n[ "$1" = ps ] && exit 0\nexit 1\n' >"$STUBS/failing/$name"
        chmod +x "$STUBS/failing/$name"
    done
    echo 'int main(void) { return 0; }' >"$V1/code/ok.c"
    local out status
    out="$(cd "$V1" && PATH="$STUBS/failing:$PATH" ./scripts/run-all-distros.sh --compile code/ok.c 2>&1)"
    status=$?
    local failed
    failed="$(printf '%s\n' "$out" | grep -o 'Failed ([0-9]*)' | tr -dc 0-9)"
    [ "$status" -eq 0 ] && [ "$failed" = 15 ]
    result 1 $? "$failed of 15 distributions failed, exit status $status"
}

fault_2() {
    printf '#include <stdlib.h>\nint main(void) { abort(); }\n' >"$V1/code/crash.c"
    local out status
    out="$(cd "$V1" && ./scripts/compile-and-run.sh ubuntu code/crash.c 2>&1)"
    status=$?
    [ "$status" -eq 0 ] && printf '%s' "$out" | grep -q 'Execution complete'
    result 2 $? "program called abort(), exit status $status, last line: $(printf '%s\n' "$out" | tail -1)"
}

fault_3() {
    printf '#include <iostream>\nint main() { std::cout << "hi"; }\n' >"$V1/code/a.cpp"
    printf 'fn main() { println!("hi"); }\n' >"$V1/code/a.rs"
    printf 'package main\n\nfunc main() { println("hi") }\n' >"$V1/code/a.go"
    # Only a message from gcc about the language counts as evidence.
    local ext out line missed=0 evidence=""
    for ext in cpp rs go; do
        out="$(cd "$V1" && ./scripts/compile-and-run.sh ubuntu "code/a.$ext" "a-$ext" 2>&1)" && missed=1
        line="$(printf '%s\n' "$out" | grep -m1 -E "undefined reference to .std::|file format not recognized|cannot execute 'go1'" | cut -c1-110)"
        [ -n "$line" ] || missed=1
        evidence="$evidence [.$ext] $line"
    done
    result 3 "$missed" "valid programs rejected by gcc:$evidence"
}

fault_5() {
    local out status
    out="$(cd "$V1" && ./scripts/run-in-distro.sh alpine gcc --version 2>&1)"
    status=$?
    [ "$status" -ne 0 ] && printf '%s' "$out" | grep -q '"bash": executable file not found'
    result 5 $? "exit status $status: $(printf '%s\n' "$out" | grep -m1 'bash' | cut -c1-160)"
}

fault_6() {
    local pinned images
    pinned="$(grep -c 'platform: linux/amd64' "$V1/docker-compose.yml")"
    images="$(grep -c 'image:' "$V1/docker-compose.yml")"
    if [ "$MACHINE" = x86_64 ]; then
        echo "SKIPPED 6: needs an Arm machine ($pinned of $images images are fixed to linux/amd64)"
        return
    fi
    local out
    out="$(docker run --rm --platform linux/amd64 ubuntu:22.04 uname -m 2>&1 | tail -1)"
    [ "$pinned" -eq 14 ]
    result 6 $? "$pinned of $images images are fixed to linux/amd64. On $MACHINE, uname -m in one gives: $out"
}

fault_10() {
    (cd "$V1" && docker-compose up -d ubuntu alpine >/dev/null 2>&1)
    echo 'int main(void) { return 0; }' >"$V1/code/ok.c"
    (cd "$V1" && ./scripts/compile-and-run.sh ubuntu code/ok.c >/dev/null 2>&1)
    local up forever
    up="$(docker ps --filter name=linux-book- --format '{{.Names}}' | wc -l | tr -d ' ')"
    forever="$(grep -c 'command: tail -f /dev/null' "$V1/docker-compose.yml")"
    [ "$up" -ge 2 ] && [ "$forever" -eq 15 ]
    result 10 $? "$up containers still up after the run ended, $forever services run tail -f /dev/null"
}

fault_11() {
    mkdir -p "$STUBS/gentoo"
    printf '#!/bin/sh\necho "emerge: failed" >&2\nexit 1\n' >"$STUBS/gentoo/emerge"
    chmod +x "$STUBS/gentoo/emerge"
    local out status
    out="$(PATH="$STUBS/gentoo:$PATH" bash "$V1/scripts/setup-distro.sh" gentoo 2>&1)"
    status=$?
    [ "$status" -eq 0 ]
    result 11 $? "both emerge commands failed, exit status $status: $(printf '%s\n' "$out" | tail -1)"
}

fault_12() {
    if ! can_run_amd64; then
        echo "SKIPPED 12: this machine cannot run linux/amd64 images"
        return
    fi
    local image out
    image="$(grep -o 'centos:7' "$V1/docker-compose.yml")"
    out="$(docker run --rm --platform linux/amd64 centos:7 yum -q makecache 2>&1)"
    # The message shows that yum itself ran and found no repository.
    [ -n "$image" ] && printf '%s' "$out" | grep -q 'Could not retrieve mirrorlist'
    result 12 $? "$image reached end of life on 2024-06-30, yum makecache: $(printf '%s\n' "$out" | grep -m1 -iE 'could not|cannot|error' | cut -c1-140)"
}

fault_13() {
    local ext="$V1/vscode-extension" key missing="" wrong=0
    for key in dockerComposePath scriptsPath; do
        grep -q "$key" "$ext/README.md" || wrong=1
        grep -q "distrolab.$key" "$ext/package.json" && wrong=1
        grep -rq "get.*'$key'" "$ext/src" && wrong=1
        missing="$missing $key"
    done
    grep -q 'Problems panel' "$ext/README.md" || wrong=1
    grep -rq 'createDiagnosticCollection' "$ext/src" && wrong=1
    local claimed listed
    claimed="$(grep -o 'across 16 Linux' "$ext/README.md" | head -1)"
    listed="$(grep -c "^    '" "$ext/src/types/distro.ts")"
    [ -n "$claimed" ] && [ "$listed" -eq 15 ] || wrong=1
    result 13 "$wrong" "settings absent from the code:$missing; no diagnostic collection; README says 16 distributions, code lists $listed"
}

# Faults 4, 7, 8 and 9 are in the extension, so its own compiled code runs
# against a small stand-in for the vscode module.
extension_faults() {
    local ext="$V1/vscode-extension"
    (cd "$ext" && npm install --silent --no-audit --no-fund --ignore-scripts \
        typescript@5 @types/node@20 @types/vscode@1.80 >/dev/null 2>&1 && npx tsc -p . >/dev/null 2>&1) || {
        echo "NOT REPRODUCED 4 7 8 9: the extension did not compile"
        touch "$WORK/missed"
        return
    }
    node --no-deprecation "$HERE/extension-faults.js" "$ext" "$WORK" "$wanted" || touch "$WORK/missed"
}

wanted=" ${*:-1 2 3 4 5 6 7 8 9 10 11 12 13} "
want() { [[ "$wanted" == *" $1 "* ]]; }

echo "Machine: $(uname -sm), Docker $(docker version --format '{{.Server.Version}}')"

# These do not share containers, so they run side by side.
for n in 1 11 12 13; do
    want "$n" && { "fault_$n" >"$WORK/result-$n" 2>&1 & }
done
{ want 4 || want 7 || want 8 || want 9; } && { extension_faults >"$WORK/result-4" 2>&1 & }

# These share the ubuntu and alpine containers, so they run in order.
if want 2 || want 3 || want 5 || want 6 || want 10; then
    if can_run_amd64; then
        for n in 2 3 5 6 10; do want "$n" && "fault_$n" >"$WORK/result-$n" 2>&1; done
    else
        for n in 2 3 10; do want "$n" && echo "SKIPPED $n: this machine cannot run linux/amd64 images"; done
        for n in 5 6; do want "$n" && "fault_$n" >"$WORK/result-$n" 2>&1; done
    fi
fi
wait
for n in 1 2 3 4 5 6 10 11 12 13; do
    [ -f "$WORK/result-$n" ] && cat "$WORK/result-$n"
done
[ ! -f "$WORK/missed" ]
