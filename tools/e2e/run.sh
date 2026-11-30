#!/bin/sh
# The end-to-end check: a recorded visitor talks to the demo page while the gateway runs, and
# what the page reported is printed.
#
#   ELECTRON=/path/to/electron tools/e2e/run.sh <work folder> [say voice]
#
# The gateway must already be listening (LABS_ADDR, default 127.0.0.1:8090).
set -e
here="$(cd "$(dirname "$0")/../.." && pwd)"
work="$1"; voice="${2:-Daniel}"; addr="${LABS_ADDR:-127.0.0.1:8090}"
mkdir -p "$work"
python3 "$here/tools/e2e/make-audio.py" "$voice" "$work/visitor.wav"
rm -f "$work/run.jsonl"
"${ELECTRON:?set ELECTRON to an electron binary}" "$here/tools/e2e/drive.js" \
  "http://$addr/?test=1&face=ada" "$work/visitor.wav" "$work/run.jsonl" 76 46 >"$work/driver.log" 2>&1 || true
python3 "$here/tools/e2e/report.py" "$work/run.jsonl"
