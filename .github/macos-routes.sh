#!/bin/bash
# The route lock (core/internal/netcfg/lock_darwin.go) in the real routes of a Mac. For a machine of CI only: it closes the
# machine's network for seconds at a time. The halves go with the test's process, so a dead test leaves an open network.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true ]] || { echo "for a machine of CI only"; exit 1; }
cd "$(dirname "$0")/../core"
mkdir -p /tmp/mistgate-ci
go test -c -o /tmp/mistgate-ci/netcfg.test ./internal/netcfg
before=$(netstat -rn | grep -E '/1 |/2 ' || true)
sudo env MISTGATE_ROUTES_LIVE=run /tmp/mistgate-ci/netcfg.test -test.v -test.timeout 150s -test.run '^TestRoutesLive' | tee /tmp/mistgate-ci/routes.log
ran=$(grep -c -- '^--- PASS: TestRoutesLive' /tmp/mistgate-ci/routes.log || true)
[[ $ran == 6 ]] || { echo "FAILED: $ran of 6 tests ran"; exit 1; }
[[ $(netstat -rn | grep -E '/1 |/2 ' || true) == "$before" ]] || { echo "FAILED: routes were left behind"; netstat -rn; exit 1; }
echo "the route lock on macOS: ok"
