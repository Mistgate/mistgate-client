#!/bin/bash
# The route lock (core/internal/netcfg/lock_darwin.go) in the real routes of a Mac. For a machine of CI only: it closes the
# machine's network for seconds at a time. The halves go with the test's process, so once it is gone the
# network is open again; the routes of the interface beside them, and PF rules of a test that was killed, may stay.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true ]] || { echo "for a machine of CI only"; exit 1; }
cd "$(dirname "$0")/../core"
mkdir -p /tmp/mistgate-ci
go test -c -o /tmp/mistgate-ci/netcfg.test ./internal/netcfg
nets() { netstat -rn | awk '$1 ~ /\// || $1 ~ /^[0-9.]+$/ && $3 !~ /H/ || $1 == "default" { print $1, $2, $4 }' | sort; }
before=$(nets)
sudo env MISTGATE_ROUTES_LIVE=run /tmp/mistgate-ci/netcfg.test -test.v -test.timeout 150s -test.run '^TestRoutesLive' | tee /tmp/mistgate-ci/routes.log
ran=$(grep -c -- '^--- PASS: TestRoutesLive' /tmp/mistgate-ci/routes.log || true)
[[ $ran == 7 ]] || { echo "FAILED: $ran of 7 tests ran"; exit 1; }
diff <(echo "$before") <(nets) || { echo "FAILED: the routes are not as they were"; exit 1; }
echo "the route lock on macOS: ok"
