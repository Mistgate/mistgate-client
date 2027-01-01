#!/bin/bash
# The kill switch's rules in the real packet filter. For a machine of CI only: it closes the machine's network for seconds
# at a time. A timer that does not hang on this script opens it again.
set -euo pipefail
[[ ${GITHUB_ACTIONS:-} == true ]] || { echo "for a machine of CI only"; exit 1; }
cd "$(dirname "$0")/../core"

anchor=com.apple/100.mistgate other=com.apple/200.mgother job=net.mistgate.ci-pf-timer
timer=/Library/LaunchDaemons/$job.plist fired=/tmp/mistgate-pf-timer
die() {
  sudo pfctl -a "$anchor" -F all 2>/dev/null || true
  echo "FAILED: $*"
  { sudo pfctl -s info | head -3; sudo pfctl -s References; sudo pfctl -s rules; } 2>&1 || true
  exit 1
}
reach() { nc -z -G 3 1.1.1.1 443 2>/dev/null || nc -z -G 3 1.1.1.1 443 2>/dev/null; }
rules() { sudo pfctl -a "$1" -s rules 2>/dev/null; }
# arm <seconds>: launchd runs it, not this script; it opens the network every <seconds> from now on
arm() {
  sudo launchctl bootout "system/$job" 2>/dev/null || true
  sudo tee "$timer" >/dev/null <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$job</string>
<key>ProgramArguments</key><array><string>/bin/sh</string><string>-c</string><string>/sbin/pfctl -a $anchor -F all; /sbin/pfctl -a $other -F all; /usr/bin/touch $fired</string></array>
<key>StartInterval</key><integer>$1</integer>
</dict></plist>
PLIST
  sudo rm -f "$fired"
  sudo launchctl bootstrap system "$timer"
}
[[ ! -e /Library/Mistgate && -z $(rules "$anchor") ]] || { echo "the machine has the service or its rules already"; exit 1; }
mkdir -p /tmp/mistgate-ci
go test -c -o /tmp/mistgate-ci/pf.test ./internal/firewall
go build -o /tmp/mistgate-ci/mistgate-clientd ./cmd/mistgate-clientd
reach || die "no network to begin with"

# a number that no group has
gid=499
while dscl . -list /Groups PrimaryGroupID | awk '{print $NF}' | grep -qx "$gid"; do gid=$((gid - 1)); done

echo "the rule ahead closes nothing, and macOS begins no more connections past PF"
arm 150
sudo env MISTGATE_PF_LIVE=run MISTGATE_PF_GID="$gid" /tmp/mistgate-ci/pf.test -test.v -test.run '^TestPFAheadLive$' | tee /tmp/mistgate-ci/ahead.log
grep -q -- '^--- PASS: TestPFAheadLive' /tmp/mistgate-ci/ahead.log || die "the rule ahead"

echo "the timer opens a network that a dead script left closed"
arm 15
token=$(sudo pfctl -E 2>&1 | sed -n 's/^Token : //p')
printf 'block return out quick all\n' | sudo pfctl -a "$anchor" -f - 2>/dev/null
! reach || die "the rule does not close the network"
sleep 20
reach || die "the timer did not open the network"
sudo pfctl -X "$token" 2>/dev/null

arm 150
sudo env MISTGATE_PF_LIVE=run MISTGATE_PF_GID="$gid" /tmp/mistgate-ci/pf.test -test.v -test.run '^TestPFLive' | tee /tmp/mistgate-ci/pf.log
[[ $(grep -c -- '^--- PASS: TestPFLive' /tmp/mistgate-ci/pf.log) == 10 ]] || die "not all of the tests ran"

echo "a removal of the service opens what a dead one left closed, and leaves the rest of PF alone"
sudo mkdir -p /Library/Mistgate
mine=$(sudo pfctl -E 2>&1 | sed -n 's/^Token : //p') # somebody else's reference
printf 'block drop out quick inet proto tcp from any to 192.0.2.77\n' | sudo pfctl -a "$other" -f - 2>/dev/null
main=$(rules '') others=$(rules "$other")
sudo env MISTGATE_PF_LIVE=leave MISTGATE_PF_GID="$gid" /tmp/mistgate-ci/pf.test -test.v -test.run '^TestPFLiveLeave$' | grep -- '--- PASS' || die "the rules were not left"
[[ $(sudo stat -f '%Su %Lp' /Library/Mistgate/pf.json) == "root 600" ]] || die "the token's file is open"
! reach || die "the network is not closed"
sudo /tmp/mistgate-ci/mistgate-clientd uninstall
reach || die "the network stayed closed after the removal"
[[ -z $(rules "$anchor") && ! -e /Library/Mistgate/pf.json ]] || die "rules or the token were left behind"
[[ -n $main && $(rules '') == "$main" && -n $others && $(rules "$other") == "$others" ]] || die "the rules of others changed"
references=$(sudo pfctl -s References 2>/dev/null)
[[ $(grep -c pfctl <<<"$references") == 1 && $references == *"$mine"* ]] || die "the references are: $references"

[[ ! -e $fired ]] || die "the timer went off during the tests: they may have passed on an open network"
sudo pfctl -a "$other" -F all 2>/dev/null
sudo pfctl -X "$mine" 2>/dev/null
sudo launchctl bootout "system/$job"
sudo rm -f "$timer"
sudo rm /Library/Mistgate/install.lock /Library/Mistgate/service.lock # a removal leaves these two and nothing else
sudo rmdir /Library/Mistgate # empty: the service's own check comes after this one
echo "the packet filter on macOS: ok"
