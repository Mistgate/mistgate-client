#!/bin/bash
# What root runs for the window (ui/src-tauri/src/elevate_mac.pl), as the window hands it over, with the signatures of this
# machine instead of Apple's: nobody is asked for a password, sudo has the rights, and at the end the system's own rule is
# changed for a moment, so that the window gets the right without a question. For a machine of CI only.
# $1: the test program of the window (cargo test in ui/src-tauri).
set -euo pipefail
cd "$(dirname "$0")/../core"
window_test=$1 me=$(id -u)
box=/tmp/mistgate-elevate app=$box/service root=/private/var/root/mistgate-elevate folder=/private/var/root/mistgate-elevate/Mistgate
ran=$root/ran
die() { echo "FAILED: $*"; sudo ls -laeR "$root" /Library/Mistgate 2>&1 || true; exit 1; }
rm -rf "$box"; mkdir -p "$box"
sudo rm -rf "$root"; sudo mkdir -m 700 "$root"

# two programs that say who they are, and what they were given
for name in good evil; do
  cat > "$box/$name.c" <<C
#include <stdio.h>
#include <unistd.h>
extern char **environ;
int main(int n, char **a) {
  FILE *f = fopen("$ran", "a");
  int left = 0;
  while (environ[left]) left++;
  if (f) { fprintf(f, "$name uid=%d env=%d words=%d %s\n", getuid(), left, n - 1, n > 1 ? a[1] : ""); fclose(f); }
  return $([[ $name == good ]] && echo 12 || echo 0);
}
C
  cc -o "$box/$name" "$box/$name.c"
  codesign --force -s - -i net.mistgate.clientd "$box/$name"
done
hash_of() { codesign -dvvv "$1" 2>&1 | sed -n 's/^CDHash=//p'; }
wanted="identifier \"net.mistgate.clientd\" and cdhash H\"$(hash_of "$box/good")\""

# prepare <folder> <program> <signature> <words>: what root starts, part by part, made by the window's own code
prepare() {
  MISTGATE_ROOT_WORK="$1|$2|$3|$4" MISTGATE_ROOT_TO="$box/parts" "$window_test" --ignored --exact elevate_mac::tests::write_what_root_starts >/dev/null
  parts=()
  while IFS= read -r -d '' part; do parts+=("$part"); done < "$box/parts"
}
# as_root [variables]: runs that, and looks at its one line; the code is the one of the line and of the process
as_root() {
  local code=0
  sudo env "$@" "${parts[@]}" >"$box/answer" 2>"$box/said" || code=$?
  [[ $(cat "$box/answer") =~ ^mistgate\ [0-9]+\ $code$ && $(wc -l < "$box/answer") -eq 1 ]] || die "the answer with the code $code: $(cat "$box/answer")"
  return $code
}
prepare "$folder" "$app" "$wanted" "install more"
# whoever starts the window sets its environment: a module of his own must not get into root's perl
mkdir "$box/evil-lib"; echo "package Evil; open my \$f, '>', '$box/evil-ran'; close \$f; 1;" > "$box/evil-lib/Evil.pm"
hostile=(PERL5OPT=-MEvil PERL5LIB="$box/evil-lib" BASH_ENV="$box/none" DYLD_PRINT_LIBRARIES=1)
sudo env "${hostile[@]}" /usr/bin/perl -e 1; [[ -e $box/evil-ran ]] || die "the module is not loaded where it should be"
sudo rm "$box/evil-ran"
# expect <code> <what>
expect() {
  local code=0 began=$SECONDS
  sudo rm -f "$ran"
  as_root "${hostile[@]}" || code=$?
  [[ $code == "$1" ]] || die "$2: code $code, want $1: $(cat "$box/said")"
  (( SECONDS - began < 20 )) || die "$2: it waited"
  [[ -z $(sudo find "$root" -name '.mistgate-new.*') ]] || die "$2: the copy was left behind"
  if [[ $1 == 12 ]]; then
    [[ $(sudo cat "$ran") == "good uid=0 env=0 words=2 install" ]] || die "$2: $(sudo cat "$ran")"
  else
    ! sudo test -e "$ran" || die "$2: the program ran: $(sudo cat "$ran")"
  fi
}
put() { rm -rf "$app"; cp "$box/$1" "$app"; }

code=0; "${parts[@]}" >"$box/answer" 2>/dev/null || code=$?
[[ $code == 74 ]] || die "an account that is not root: code $code"
put good; expect 12 "the right program"
[[ ! -e $box/evil-ran ]] || die "a module out of the environment ran as root"
[[ $(sudo stat -f '%u %Lp' "$folder") == "0 755" ]] || die "the folder: $(sudo stat -f '%u %Lp' "$folder")"
# the signature
put evil; expect 71 "another program, signed by this machine"
# for two kinds of processors: each has a hash of its own, so the one that is named fits only a half of the program
rm -f "$app"; cc -arch arm64 -arch x86_64 -o "$app" "$box/good.c"; codesign --force -s - -i net.mistgate.clientd "$app"
prepare "$folder" "$app" "identifier \"net.mistgate.clientd\" and cdhash H\"$(hash_of "$app")\"" "install more"; expect 71 "for two kinds of processors"
prepare "$folder" "$app" "$wanted" "install more"
put good; codesign --remove-signature "$app"; expect 71 "no signature"
put good; perl -0pi -e 's/words=%d/wordz=%d/' "$app"; expect 71 "changed after it was signed"
rm -f "$app"; cp /bin/ls "$app"; expect 71 "a program of Apple's"
# what lies in the program's place
rm -f "$app"; expect 72 "nothing there"
ln -s "$box/good" "$app"; expect 72 "a link"
rm -f "$app"; mkfifo "$app"; expect 72 "a pipe"
rm -f "$app"; mkdir "$app"; expect 72 "a folder"
rm -rf "$app"; : > "$app"; expect 72 "an empty file"
rm -f "$app"; mkfile -n 300m "$app"; expect 72 "a file without end"
rm -f "$app"
# the folder
put good
sudo chmod 777 "$folder"; expect 70 "a folder open to all"; sudo chmod 755 "$folder"
sudo chown "$me" "$folder"; expect 70 "a folder of another account"; sudo chown 0 "$folder"
sudo chmod +a "everyone allow add_file" "$folder"; expect 70 "a folder open by its access list"; sudo chmod -N "$folder"
sudo chmod +a "everyone allow delete_child" "$root"; expect 70 "a folder above it, open by its access list"; sudo chmod -N "$root"
sudo chmod +a "everyone deny delete" "$folder"; expect 12 "an access list that forbids"; sudo chmod -N "$folder"
sudo chmod +a "everyone allow list,search" "$folder"; expect 12 "an access list that lets read"; sudo chmod -N "$folder"
sudo mv "$folder" "$root/other"; sudo ln -s "$root/other" "$folder"; expect 70 "a link in the folder's place"
sudo rm "$folder"; sudo mv "$root/other" "$folder"

# the program is changed again and again while root works: what runs is what was looked at
(while :; do cp "$box/evil" "$box/next"; mv -f "$box/next" "$app"; cp "$box/good" "$box/next"; mv -f "$box/next" "$app"; sleep 0.05; cat "$box/evil" > "$app"; done) 2>/dev/null &
changer=$!
trap 'kill $changer 2>/dev/null || true' EXIT
sudo rm -f "$ran"
taken=0 refused=0
for turn in $(seq 400); do
  (( turn <= 60 || taken < 3 || refused < 3 )) || break
  code=0; as_root PATH=/usr/bin || code=$?
  case $code in 12) taken=$((taken + 1));; 71 | 72) refused=$((refused + 1));; *) die "while it is changed: code $code";; esac
done
kill $changer; wait $changer 2>/dev/null || true
trap - EXIT
! sudo grep -q evil "$ran" || die "a program that was put in after the look was run"
echo "changed meanwhile: $taken taken, $refused refused"
(( taken > 0 && refused > 0 )) || die "the changes and the work did not meet"

# the service itself goes this way
go build -o "$box/clientd" ./cmd/mistgate-clientd
codesign --force -s - -i net.mistgate.clientd "$box/clientd"
wanted="identifier \"net.mistgate.clientd\" and cdhash H\"$(hash_of "$box/clientd")\""
sudo "$box/clientd" allow "$me"
trap 'sudo "$box/clientd" uninstall -erase || true' EXIT
prepare /Library/Mistgate "$box/clientd" "$wanted" "install -fake"
as_root PATH=/usr/bin || die "the service was not installed: code $?"
for _ in $(seq 60); do [[ $(printf '{"id":1,"method":"status"}\n' | nc -U -w 3 /Library/Mistgate/mistgate.sock 2>/dev/null) == *'"state":"off"'* ]] && break; sleep 0.5; done
sudo cmp "$box/clientd" /Library/Mistgate/mistgate-clientd || die "another program was installed"
sudo launchctl print system/net.mistgate.clientd >/dev/null || die "the service was not started"
prepare /Library/Mistgate "$box/clientd" "$wanted" "uninstall -erase"
as_root PATH=/usr/bin || die "the service was not removed: code $?"
[[ $(sudo ls -A /Library/Mistgate | xargs) == "install.lock service.lock" ]] || die "something was left"
trap - EXIT

# a program of a developer whom Apple knows, for the requirement of a signed build
signed=""
for file in "$(command -v node || true)" "$(command -v gh || true)" "$(command -v go || true)" "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" /Applications/Firefox.app/Contents/MacOS/firefox /Applications/Xcode*.app/Contents/MacOS/Xcode; do
  [[ -f $file && $(lipo -archs "$file" 2>/dev/null | wc -w) -eq 1 ]] || continue # each kind of processor has a hash of its own
  about=$(codesign -dvvv "$file" 2>&1 || true)
  [[ $about == *"Authority=Developer ID Application"* ]] || { echo "not a developer's: $file"; continue; }
  signed="$file|$(sed -n 's/^TeamIdentifier=//p' <<<"$about")|$(sed -n 's/^Identifier=//p' <<<"$about")|$(sed -n 's/^CDHash=//p' <<<"$about")"
  break
done
[[ -n $signed ]] || die "no program of a developer on this machine"
echo "a developer's program: $signed"
MISTGATE_SIGNED=$signed "$window_test" --ignored --exact elevate_mac::tests::a_developers_signature_is_told_from_anothers | tee "$box/log"
grep -q '^test result: ok. 1 passed' "$box/log" || die "the test of a developer's signature did not run"

# the whole way through the system: the rule for the right of an administrator lets everybody for as long as this takes
through() { # <answer> <what> <words>
  sudo rm -f "$ran"
  env "${hostile[@]}" MallocDebugReport=stderr MallocScribble=1 MallocStackLogging=1 MISTGATE_ROOT_WORK="$folder|$app|$wanted|$3" "$window_test" --ignored --exact --nocapture elevate_mac::tests::root_through_the_system >"$box/log" 2>&1 || die "$2: $(cat "$box/log")"
  grep -qF "the answer: $1" "$box/log" || die "$2, through the system: want $1: $(cat "$box/log")"
  # the variables work, but only as far as the window
  grep -q ') MallocStackLogging: recording' "$box/log" || die "$2: the variable does nothing: $(cat "$box/log")"
  ! grep -E '(security_authtrampoline|env|perl)\([0-9]+|dyld.*/(security_authtrampoline|env|perl)$' "$box/log" || die "$2: a variable of the window reached root"
  [[ -z $(sudo find /private/tmp /private/var/tmp -user root -name 'stack-logs*') ]] || die "$2: root wrote a file for a variable of the window"
}
wanted="identifier \"net.mistgate.clientd\" and cdhash H\"$(hash_of "$box/good")\""
put good; through NotAsked "nobody can be asked" install
! sudo test -e "$ran" || die "it ran without the right"
rule=system.privilege.admin
security authorizationdb read $rule > "$box/rule.plist" 2>/dev/null
trap 'sudo security authorizationdb write $rule < "$box/rule.plist"' EXIT
sudo security authorizationdb write $rule allow
through "Failed(12)" "the right program" "install -for $me"
[[ $(sudo cat "$ran") == "good uid=0 env=0 words=3 install" ]] || die "through the system: $(sudo cat "$ran")" # uid is the real one
[[ ! -e $box/evil-ran ]] || die "a module out of the environment ran as root"
put evil; through "Failed(71)" "another program" install
! sudo test -e "$ran" || die "another program ran, through the system"
rm -f "$app"; through "Failed(72)" "nothing there" install
sudo security authorizationdb write $rule < "$box/rule.plist"
trap - EXIT
put good; through NotAsked "the rule is back" install
sudo rm -rf "$root"
echo "the rights of an administrator: ok"
