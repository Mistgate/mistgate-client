#!/bin/bash
# The window itself, opened on this machine with its real page. Whoever starts it sets its environment, and a library of macOS
# may add to it later: with any strange name there the window asks for no rights. So it drops what it was given, as the first
# thing it does, and nothing may come after: looked at when the page is there and 20 s later. For a machine of CI.
# $1: the window (cargo build --features tauri/custom-protocol, which has the page in it).
set -euo pipefail
log=$(mktemp)
MISTGATE_STRANGE=1 MallocScribble=1 LANG=xx_XX "$1" >"$log" 2>&1 &
window=$!
trap 'kill $window 2>/dev/null || true' EXIT
for after in 0 20; do
  for _ in $(seq 60); do grep -q "the page is there, $after s" "$log" && break; kill -0 $window || break; sleep 1; done
  grep -qxF "the page is there, $after s: strange names []" "$log" || { echo "FAILED: $after s after the page:"; cat "$log"; exit 1; }
done
echo "the window's environment is its own"
