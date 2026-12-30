#!/bin/bash
# The service on macOS, installed and removed at its real places, as root under launchd, with the fake engine:
# nothing here touches the network. For a machine of CI only, it leaves the data directory behind.
# $1: the test program of the window (cargo test in ui/src-tauri), which asks this service as the window does.
set -euo pipefail
cd "$(dirname "$0")/../core"

window_test=$1 me=$(id -u)
program=/tmp/mistgate-ci/mistgate-clientd installed=/Library/Mistgate/mistgate-clientd job=net.mistgate.clientd socket=/Library/Mistgate/mistgate.sock mark=/Library/Mistgate/run.json
plist=/Library/LaunchDaemons/$job.plist
die() {
  echo "FAILED: $*"
  { sudo launchctl list "$job"; sudo ls -la /Library/Mistgate /Library/Mistgate/data "$socket" "$mark"; ask status
    sudo cat "$mark" /Library/Mistgate/data/crash.log; sudo launchctl print "system/$job"; } 2>&1 || true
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
gone() { ! sudo pgrep -f "$installed" >/dev/null; }

[[ ! -e /Library/Mistgate && ! -e $socket ]] || die "the machine has the service already"
mkdir -p "$(dirname "$program")"
go build -o "$program" ./cmd/mistgate-clientd
trap 'sudo "$program" uninstall || true' EXIT
sudo mkdir -m 700 /Library/Mistgate # as a strict umask leaves it: people must still reach the socket
sudo "$program" install -fake

until_true "the service does not answer" answers
[[ $(ask hello) == *not_trusted* ]] || die "a program that is not the window was let in"
[[ $(stat -f '%Su %Lp' /Library/Mistgate/data) == "root 700" ]] || die "the data directory is open: $(stat -f '%Su %Lp' /Library/Mistgate/data)"
[[ $(stat -f '%Su %Lp' /Library/Mistgate) == "root 755" ]] || die "the service's folder: $(stat -f '%Su %Lp' /Library/Mistgate)"
[[ $(stat -f '%Su %Lp' "$socket") == "root 666" ]] || die "the socket: $(stat -f '%Su %Lp' "$socket")"
for file in "$installed" "$plist"; do
  [[ $(stat -f '%Su:%Sg' "$file") == "root:wheel" && ! $(stat -f '%Lp' "$file") =~ [2367].$|[2367]$ ]] || die "$file may be changed by others"
done
group=$(dscl . -read /Groups/_mistgate PrimaryGroupID | awk '{print $2}')
[[ $(ps -o uid=,gid= -p "$(pid)" | xargs) == "0 $group" && $group != 0 ]] || die "the service runs as $(ps -o uid=,gid= -p "$(pid)"), the group is $group"
[[ $(stat -f '%Su %Lp' "$mark") == "root 600" ]] || die "the mark: $(stat -f '%Su %Lp' "$mark")"
! sudo grep -q '"crashes":\[' "$mark" || die "a first start was taken for a crash"

# there is no kill switch on macOS yet: a saved "always" must neither hold the network nor be shown
echo '{"kill_switch":"always"}' | sudo tee /Library/Mistgate/data/settings.json >/dev/null
first=$(pid)
sudo kill -9 "$first"
until_true "the service did not come back after it was killed" restarted
sudo grep -q '"crashes":\[[0-9]' "$mark" || die "the crash was not noticed"

first=$(pid)
sudo launchctl disable "system/$job" # as a person may switch it off: an install switches it on
sudo "$program" install -fake # an update: over a service that runs
until_true "the service did not come back after a second install" restarted
sudo grep -q '"crashes":null' "$mark" || die "an update was taken for a crash"

# the group's number must be nobody else's, and a refusal leaves the service at work (macOS itself keeps two groups from
# one number, but not a group and an account)
first=$(pid)
sudo dscl . -create /Users/_mistgate PrimaryGroupID "$group"
! sudo "$program" install -fake || die "an account has the number of the service's group, and it was used"
sudo dscl . -delete /Users/_mistgate
[[ $(pid) == "$first" ]] && answers || die "a refused install stopped the service"

sudo "$program" allow "$me"
sudo "$program" allow "$me"
[[ $(sudo cat /Library/Mistgate/data/users) == "$me" ]] || die "allow wrote something else"
! "$program" allow 502 2>/dev/null || die "an ordinary account changed the list"

# the window's own code, from the window's own place
[[ ! -e /Applications/Mistgate.app ]] || die "the machine has the app already"
sudo mkdir -p /Applications/Mistgate.app/Contents/MacOS
sudo cp "$window_test" /Applications/Mistgate.app/Contents/MacOS/mistgate
/Applications/Mistgate.app/Contents/MacOS/mistgate --ignored --exact bridge::socket_tests::the_installed_service_answers_the_window | tee /tmp/mistgate-ci/window.log || die "the window did not reach the service"
grep -q '^test result: ok. 1 passed' /tmp/mistgate-ci/window.log || die "the window's test did not run"
sudo rm -r /Applications/Mistgate.app

kept() { sudo sh -c 'cd /Library/Mistgate/data && shasum users settings.json subscriptions.bin subscriptions.key'; }
before=$(kept)
sudo "$installed" uninstall
gone || die "the service runs after it was removed"
for file in "$installed" "$plist" "$socket" "$mark"; do [[ ! -e $file ]] || die "$file was left behind"; done
! dscl . -read /Groups/_mistgate >/dev/null 2>&1 || die "the group was left behind"
[[ $(kept) == "$before" ]] || die "the person's data went with the service"
sudo "$program" uninstall || die "removing what is not there is an error"

# an install that was cut off: the next one goes on from there, and a removal leaves nothing
half() {
  sudo dscl . -create /Groups/_mistgate
  sudo touch /Library/Mistgate/.mistgate-1.tmp /Library/LaunchDaemons/.mistgate-2.tmp
}
clean() {
  [[ -z $(sudo find /Library/Mistgate /Library/LaunchDaemons -name '.mistgate-*') ]] || die "a file of a cut-off install was left behind"
  ! dscl . -read /Groups/_mistgate >/dev/null 2>&1 || die "the group of a cut-off install was left behind"
}
half
sudo "$program" uninstall
clean
sudo dscl . -create /Groups/_mistgate PrimaryGroupID 3999
! sudo "$program" install -fake || die "the service took a number that people's programs have"
sudo "$program" uninstall
dscl . -read /Groups/_mistgate >/dev/null || die "a group of others was removed"
sudo dscl . -delete /Groups/_mistgate
half
# a service that ends at once must not stand in the way of its removal
sudo "$program" install -verify "" -no-such-flag
dscl . -read /Groups/_mistgate PrimaryGroupID | grep -q ' 4[0-9][0-9]$' || die "the group was left without a number"
sleep 2
sudo "$program" uninstall || die "a service that cannot start cannot be removed"
[[ ! -e $installed && ! -e $plist ]] || die "a service that cannot start was left behind"
clean
echo "the service on macOS: ok"
