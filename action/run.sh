#!/bin/bash
# Runs "distrolab $COMMAND $ARGS" and adds the result to the job's summary.
set -euo pipefail

case "$COMMAND" in
    run | diff | check) ;;
    *)
        echo "::error::Unknown command \"$COMMAND\", use run, diff or check."
        exit 2
        ;;
esac
list=$(mktemp)
report=$(mktemp)
trap 'rm -f "$list" "$report"' EXIT
# Reads quotes and backslashes like a shell, and expands nothing.
python3 -I -c 'import os, shlex, sys
sys.stdout.write("".join(a + "\0" for a in shlex.split(os.environ["ARGS"])))' >"$list"
mapfile -d '' -t args <"$list"
status=0
distrolab "$COMMAND" --format markdown "${args[@]}" >"$report" || status=$?
cat "$report"
if [ -s "$report" ]; then
    { echo "### distrolab $COMMAND"; echo; cat "$report"; echo; } >>"$GITHUB_STEP_SUMMARY"
fi
exit "$status"
