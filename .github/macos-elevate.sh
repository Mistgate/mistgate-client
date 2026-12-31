#!/bin/bash
# What root runs for the window (ui/src-tauri/src/elevate_mac.pl), as the window hands it over, with the signatures of this
# machine instead of Apple's: nobody is asked for a password, sudo has the rights. For a machine of CI only.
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

# line <folder> <program> <signature> <words>: the line for root's shell, made by the window's own code
line() {
  MISTGATE_ROOT_COMMAND="$1|$2|$3|$4|$box/line" "$window_test" --ignored --exact elevate_mac::tests::print_the_root_command >/dev/null
  cat "$box/line"
}
root_line=$(line "$folder" "$app" "$wanted" "install more")
# expect <code> <what>
expect() {
  local code=0 began=$SECONDS
  sudo rm -f "$ran"
  sudo /bin/sh -c "$root_line" 2>"$box/said" || code=$?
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

put good; expect 12 "the right program"
[[ $(sudo stat -f '%u %Lp' "$folder") == "0 755" ]] || die "the folder: $(sudo stat -f '%u %Lp' "$folder")"
# the signature
put evil; expect 71 "another program, signed by this machine"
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
  code=0; sudo /bin/sh -c "$root_line" 2>/dev/null || code=$?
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
sudo /bin/sh -c "$(line /Library/Mistgate "$box/clientd" "$wanted" "install -fake")" || die "the service was not installed: code $?"
for _ in $(seq 60); do [[ $(printf '{"id":1,"method":"status"}\n' | nc -U -w 3 /Library/Mistgate/mistgate.sock 2>/dev/null) == *'"state":"off"'* ]] && break; sleep 0.5; done
sudo cmp "$box/clientd" /Library/Mistgate/mistgate-clientd || die "another program was installed"
sudo launchctl print system/net.mistgate.clientd >/dev/null || die "the service was not started"
sudo /bin/sh -c "$(line /Library/Mistgate "$box/clientd" "$wanted" "uninstall -erase")" || die "the service was not removed: code $?"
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
sudo rm -rf "$root"
echo "the rights of an administrator: ok"
