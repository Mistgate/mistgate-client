#!/bin/bash
# The service on macOS at its real places (/Library/Mistgate and /var/run), as root under launchd, with the fake engine:
# nothing here touches the network. For a machine of CI only, it leaves the data directory behind.
set -euo pipefail
cd "$(dirname "$0")/../core"

program=/tmp/mistgate-ci/mistgate-clientd job=net.mistgate.ci socket=/Library/Mistgate/mistgate.sock mark=/var/run/mistgate-clientd.json
log=/tmp/mistgate-ci/log
plist=/Library/LaunchDaemons/$job.plist
die() {
  echo "FAILED: $*"
  { sudo launchctl list "$job"; sudo ls -la /Library/Mistgate /Library/Mistgate/data "$socket" "$mark"; ask status
    sudo cat "$mark" /Library/Mistgate/data/crash.log "$log"; } 2>&1 || true
  exit 1
}
ask() { printf '{"id":1,"method":"%s"}\n' "$1" | nc -U -w 3 "$socket" 2>/dev/null || true; }
# until_true <what> <command...>: launchd waits 10 s before it starts a job again
until_true() {
  local what=$1; shift
  for _ in $(seq 60); do if "$@"; then return; fi; sleep 0.5; done
  die "$what"
}
answers() { [[ $(ask status) == *'"state":"off"'* ]]; }
pid() { sudo launchctl list "$job" | sed -n 's/.*"PID" = \([0-9]*\);.*/\1/p'; }
restarted() { local now; now=$(pid); [[ -n $now && $now != "$first" ]] && answers; }
gone() { ! sudo pgrep -f "$program" >/dev/null; }

[[ ! -e /Library/Mistgate && ! -e $socket ]] || die "the machine has the service already"
mkdir -p "$(dirname "$program")"
go build -o "$program" ./cmd/mistgate-clientd
trap 'sudo launchctl bootout "system/$job" 2>/dev/null || true; sudo rm -f "$plist"' EXIT
sudo mkdir -m 700 /Library/Mistgate # as a strict umask leaves it: people must still reach the socket
sudo tee "$plist" >/dev/null <<END
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>$job</string>
<key>ProgramArguments</key><array><string>$program</string><string>run</string><string>-fake</string></array>
<key>RunAtLoad</key><true/>
<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
<key>StandardOutPath</key><string>$log</string>
<key>StandardErrorPath</key><string>$log</string>
</dict></plist>
END
sudo launchctl bootstrap system "$plist"

until_true "the service does not answer" answers
[[ $(ask hello) == *not_trusted* ]] || die "a program that is not the window was let in"
[[ $(stat -f '%Su %Lp' /Library/Mistgate/data) == "root 700" ]] || die "the data directory is open: $(stat -f '%Su %Lp' /Library/Mistgate/data)"
[[ $(stat -f '%Su %Lp' /Library/Mistgate) == "root 755" ]] || die "the service's folder: $(stat -f '%Su %Lp' /Library/Mistgate)"
[[ $(stat -f '%Su %Lp' "$socket") == "root 666" ]] || die "the socket: $(stat -f '%Su %Lp' "$socket")"
[[ $(stat -f '%Su %Lp' "$mark") == "root 600" ]] || die "the mark: $(stat -f '%Su %Lp' "$mark")"
! sudo grep -q '"crashes":\[' "$mark" || die "a first start was taken for a crash"

first=$(pid)
sudo kill -9 "$first"
until_true "the service did not come back after it was killed" restarted
sudo grep -q '"crashes":\[[0-9]' "$mark" || die "the crash was not noticed"

sudo launchctl bootout "system/$job"
until_true "the service did not stop" gone
sudo grep -q '"alive":false' "$mark" || die "a stop was not noted"
[[ ! -e $socket ]] || die "the socket was left behind"

sudo "$program" allow 501
sudo "$program" allow 501
[[ $(sudo cat /Library/Mistgate/data/users) == 501 ]] || die "allow wrote something else"
! "$program" allow 502 2>/dev/null || die "an ordinary account changed the list"
echo "the service on macOS: ok"
