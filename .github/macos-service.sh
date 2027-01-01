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
# what the window says of the service, by its own code and from its own place. says <reason> [the service takes calls]
app=/Applications/Mistgate.app
[[ ! -e $app ]] || die "the machine has the app already"
sudo mkdir -p $app/Contents/MacOS
sudo cp "$window_test" $app/Contents/MacOS/mistgate
says() {
  env MISTGATE_REASON="$1" ${2:+MISTGATE_LISTENS=1} $app/Contents/MacOS/mistgate --ignored --exact --nocapture mac_service::tests::the_reason_of_the_installed_service >/tmp/mistgate-ci/reason.log 2>&1 \
    && grep -q '^test result: ok. 1 passed' /tmp/mistgate-ci/reason.log || { cat /tmp/mistgate-ci/reason.log; die "the window does not say \"$1\""; }
}
says absent
go build -o "$program" ./cmd/mistgate-clientd
trap 'sudo "$program" uninstall || true' EXIT
sudo mkdir -m 700 /Library/Mistgate # as a strict umask leaves it: people must still reach the socket
sudo "$program" allow "$me"
sudo "$program" install -fake

until_true "the service does not answer" answers
[[ $("$program" version) =~ ^[0-9]+\.[0-9]+\.[0-9]+ ]] || die "the service does not name its version"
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

# a later service is not replaced by this one, but started again; one that cannot name its version is left as it is
first=$(pid)
later() { # <what it does when asked for its version>
  printf '#!/bin/sh\nif [ "$1" = version ]; then %s; fi\nexec "%s" "$@"\n' "$1" "$program" | sudo tee "$installed.next" >/dev/null
  sudo chmod 755 "$installed.next"; sudo mv "$installed.next" "$installed"
  before=$(sudo shasum "$installed")
}
later "echo 99.0.0; exit"
sudo "$program" install -fake || die "over a later service: code $?"
[[ $(sudo shasum "$installed") == "$before" ]] || die "an earlier service took the place of a later one"
until_true "the later service was not started again" restarted
first=$(pid)
sudo rm "$plist"; sudo dscl . -delete /Groups/_mistgate # its own install or removal was cut off
sudo "$program" install -fake || die "over a later service that is not whole: code $?"
[[ $(sudo shasum "$installed") == "$before" && -e $plist ]] && dscl . -read /Groups/_mistgate PrimaryGroupID >/dev/null || die "a later service was not made whole"
until_true "the later service that was not whole does not answer" restarted
first=$(pid)
later "exit 1"
code=0; sudo "$program" install -fake || code=$?
[[ $code == 14 && $(sudo shasum "$installed") == "$before" && $(pid) == "$first" ]] || die "over a service of an unknown version: code $code"
later "echo usage: mistgate-clientd run; exit 2" # one from before the question
sudo "$program" install -fake || die "over an old service: code $?"
sudo cmp "$program" "$installed" || die "an old service was not replaced"
until_true "the service did not come back after the old one" restarted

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
$app/Contents/MacOS/mistgate --ignored --exact bridge::socket_tests::the_installed_service_answers_the_window | tee /tmp/mistgate-ci/window.log || die "the window did not reach the service"
grep -q '^test result: ok. 1 passed' /tmp/mistgate-ci/window.log || die "the window's test did not run"
says "" listens
# let in, and the service is silent: its access is recorded, and it was stopped for that
sudo launchctl bootout "system/$job"
until_true "the service does not stop" gone
says down
# a list with somebody else: the service takes the call and hangs up
sudo cp /Library/Mistgate/data/users /tmp/mistgate-ci/users
echo 4242 | sudo tee /Library/Mistgate/data/users >/dev/null
sudo launchctl bootstrap system "$plist"
until_true "the service does not start again" sudo test -S "$socket"
says account listens
sudo launchctl bootout "system/$job"
until_true "the service does not stop" gone
sudo cat /tmp/mistgate-ci/users | sudo tee /Library/Mistgate/data/users >/dev/null
sudo launchctl bootstrap system "$plist"
until_true "the service does not answer again" answers

kept() { sudo sh -c 'cd /Library/Mistgate/data && shasum users settings.json subscriptions.bin subscriptions.key'; }
before=$(kept) before_all=$before
plan=/tmp/mistgate-ci/linked; mkdir -p "$plan"; touch "$plan/kept"
sudo "$installed" uninstall
gone || die "the service runs after it was removed"
for file in "$installed" "$plist" "$socket" "$mark"; do [[ ! -e $file ]] || die "$file was left behind"; done
! dscl . -read /Groups/_mistgate >/dev/null 2>&1 || die "the group was left behind"
[[ $(kept) == "$before" ]] || die "the person's data went with the service"
sudo "$program" uninstall || die "removing what is not there is an error"
says absent
sudo rm -r $app

# an install that was cut off: the next one goes on from there, and a removal leaves nothing
half() {
  sudo dscl . -create /Groups/_mistgate
  sudo touch /Library/Mistgate/.mistgate-1.tmp /Library/LaunchDaemons/.mistgate-2.tmp
  sudo touch -t 202001010000 /Library/Mistgate/.mistgate-new.1.1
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

# the data goes only when that is asked for, and only when no service runs, whoever started it
data=/Library/Mistgate/data
code=0; sudo "$program" uninstall erase 2>/dev/null || code=$?
[[ $code != 0 && $(kept) == "$before_all" ]] || die "a word that is not known was taken: code $code"
sudo "$program" run -fake >/dev/null 2>&1 &
until_true "the service run by hand does not answer" answers
code=0; sudo lockf -s -k -t 0 /Library/Mistgate/service.lock true || code=$? # 75: another has it
[[ $code == 75 ]] || die "a service that runs does not hold its lock: code $code"
for _ in 1 2; do # the second time as well
  code=0; sudo "$program" uninstall -erase || code=$?
  [[ $code == 12 && -e $socket ]] && sudo test -e "$data/users" || die "the data of a service that runs: code $code"
done
sudo pkill -f "$program run"; wait || true
! sudo "$program" install -fake -data=/tmp/other 2>/dev/null || die "an installed service was given another data directory"
sudo touch "$data/held"; sudo chflags schg "$data/held"
code=0; sudo "$program" uninstall -erase || code=$?
[[ $code == 13 ]] && sudo test -e "$data/held" || die "data that cannot be erased: code $code"
sudo chflags noschg "$data/held"
sudo mkdir "$data/deep"; sudo ln -s "$plan" "$data/deep/link"
sudo "$program" uninstall -erase || die "the data was not erased: code $?"
! sudo test -e "$data" || die "the data was left behind"
[[ -f $plan/kept ]] || die "the removal went through a link"
sudo "$program" uninstall -erase || die "erasing what is not there is an error"

# an empty list gets the person at the screen before the service starts; with nobody there it does not start
person=$(stat -f %u /dev/console)
code=0; sudo "$program" install -for 4242 -fake || code=$? # who asked has left the screen to another
[[ $code == 11 && ! -e $installed && ! -e $plist ]] && ! sudo test -e "$data/users" || die "another person got the service: code $code"
code=0; sudo "$program" install -for "$person" -fake || code=$?
if (( person >= 500 )); then
  [[ $code == 0 && $(sudo cat "$data/users") == "$person" ]] || die "the first account: code $code"
else
  [[ $code == 1 && ! -e $installed && ! -e $plist ]] || die "root is no person: code $code"
  code=0; sudo "$program" install -fake || code=$?
  [[ $code == 11 && ! -e $installed && ! -e $plist ]] || die "nobody is at the screen: code $code"
  echo "nobody is at the screen of this machine"
  sudo "$program" allow "$me"; sudo "$program" install -fake
fi
until_true "the service of the first account does not answer" sudo test -S "$socket"
grep -q -- "-fake" "$plist" && ! grep -q -- "-for" "$plist" || die "the account went to the service as a flag"
# a damaged list: the service comes, and the code says so
echo damaged | sudo tee "$data/users" >/dev/null
for work in "install -fake" allow-console; do
  code=0; sudo "$program" $work || code=$?
  [[ $code == 10 && $(sudo cat "$data/users") == damaged ]] || die "$work with a damaged list: code $code"
done
[[ -n $(pid) ]] || die "the service did not start with a damaged list"
sudo "$program" uninstall -erase || die "a service with a damaged list was not removed: code $?"
echo "the service on macOS: ok"
