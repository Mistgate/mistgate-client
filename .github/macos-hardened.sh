#!/bin/bash
# ui/tools/check-mac-signature.mjs against programs signed on this machine: which of them let a stranger's library in, and
# that a build with a team does not get past the check. For a machine of CI.
set -euo pipefail
cd "$(dirname "$0")/../ui"
box=$(mktemp -d)
trap 'rm -rf "$box"' EXIT
die() { echo "FAILED: $*"; exit 1; }
printf '#include <stdio.h>\nint main(void) { puts("words before"); return 0; }\n' > "$box/main.c"
printf '#include <stdio.h>\n__attribute__((constructor)) static void in(void) { puts("a stranger is in"); }\n' > "$box/lib.c"
cc -o "$box/plain" "$box/main.c"
cc -dynamiclib -o "$box/lib.dylib" "$box/lib.c"

weak() { node --input-type=module -e "import { weaknesses } from './tools/check-mac-signature.mjs'; console.log(weaknesses(process.argv[1]).join('; '))" "$1"; }
# enters <program>: the library gets in; the program has to have run either way
enters() {
  local said; said=$(DYLD_INSERT_LIBRARIES="$box/lib.dylib" "$1" 2>&1) || die "$1 did not run: $said"
  case $said in "words before") return 1;; "a stranger is in"$'\n'"words before") return 0;; *) die "$1 said: $said";; esac
}
# sign <name> <options of codesign>: a fresh program with this signature
sign() { cp "$box/plain" "$box/$1"; codesign --force -s - "${@:2}" "$box/$1"; }
entitled() {
  local file="$box/entitlements.plist"
  { echo '<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>'; for name in "$@"; do echo "<key>$name</key><true/>"; done; echo '</dict></plist>'; } > "$file"
  sign entitled --options runtime,library --entitlements "$file"
}

sign hard --options runtime,library
[[ -z $(weak "$box/hard") ]] || die "a hardened program: $(weak "$box/hard")"
! enters "$box/hard" || die "a library gets into a hardened program"
sign soft
[[ $(weak "$box/soft") == "no hardened runtime; no library validation" ]] || die "a plain signature: $(weak "$box/soft")"
enters "$box/soft" || die "a library does not get into a plain program: this shows nothing"
sign half --options runtime
[[ $(weak "$box/half") == "no library validation" ]] || die "the runtime alone: $(weak "$box/half")"
# machines of CI have System Integrity Protection off, and there the runtime alone lets a library in
if csrutil status | grep -q disabled; then enters "$box/half" || echo "the runtime alone keeps a library out here too"; else ! enters "$box/half" || die "a library gets into a program with the runtime"; fi
sign other --options library
[[ $(weak "$box/other") == "no hardened runtime" ]] || die "library validation alone: $(weak "$box/other")"
cs=com.apple.security.cs
for name in $cs.allow-dyld-environment-variables $cs.disable-library-validation $cs.allow-unsigned-executable-memory $cs.disable-executable-page-protection $cs.debugger com.apple.security.get-task-allow; do
  entitled "$name"
  [[ $(weak "$box/entitled") == "the entitlement $name" ]] || die "$name: $(weak "$box/entitled")"
done
cp "$box/plain" "$box/none"; codesign --remove-signature "$box/none"
[[ $(weak "$box/none") == "no signature that can be read" ]] || die "no signature: $(weak "$box/none")"
sign broken --options runtime,library; perl -0pi -e 's/words before/words behind/' "$box/broken"
[[ $(weak "$box/broken") == "its signature is not whole" ]] || die "changed after it was signed: $(weak "$box/broken")"
cc -arch arm64 -arch x86_64 -o "$box/two" "$box/main.c"; codesign --force -s - --options runtime,library "$box/two"
[[ $(weak "$box/two") == *"not for one kind of processor"* ]] || die "two kinds of processors: $(weak "$box/two")"

# a whole app: everything in it is looked at, and without Apple's signature of the team it never passes
app=$box/Mistgate.app
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources" "$app/Contents/Frameworks"
cat > "$app/Contents/Info.plist" <<'P'
<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>mistgate</string><key>CFBundleIdentifier</key><string>net.mistgate.client</string></dict></plist>
P
cp "$box/plain" "$app/Contents/MacOS/mistgate"; cp "$box/plain" "$app/Contents/Resources/mistgate-clientd"; cp "$box/lib.dylib" "$app/Contents/Frameworks/other.dylib"
codesign --force -s - --options runtime,library -i net.mistgate.clientd "$app/Contents/Resources/mistgate-clientd"
codesign --force -s - "$app/Contents/Frameworks/other.dylib"
codesign --force -s - --options runtime,library "$app"
hash=$(codesign -dvvv "$app/Contents/Resources/mistgate-clientd" 2>&1 | sed -n 's/^CDHash=//p')
check() { MISTGATE_MAC_TEAM_ID=$1 MISTGATE_MAC_SERVICE_CDHASH=$2 node tools/check-mac-signature.mjs "$app" 2>&1; }
said=$(check ABCDE12345 "$hash") && die "an app without the team's signature passed"
want="not to be given to people: the app: not signed by the team
not to be given to people: the service: not the one the window was built for
not to be given to people: Contents/Frameworks/other.dylib: not signed by the team
not to be given to people: Contents/Frameworks/other.dylib: no hardened runtime
not to be given to people: Contents/Frameworks/other.dylib: no library validation
not to be given to people: Contents/MacOS/mistgate: not signed by the team
not to be given to people: Contents/Resources/mistgate-clientd: not signed by the team"
[[ $(sort <<<"$said") == "$(sort <<<"$want")" ]] || die "the app: $said"
said=$(check "" "$hash") && die "an empty team passed"
said=$(check ABCDE12345 "") && die "an empty hash passed"
# another file in the signed app
echo more > "$app/Contents/Resources/more"
said=$(check ABCDE12345 "$hash") && die "a changed app passed"
[[ $said == *"the app: its signature is not whole"* ]] || die "a changed app: $said"
# run through a link it looks just the same
ln -s "$PWD/tools" "$box/tools"
MISTGATE_MAC_TEAM_ID=ABCDE12345 MISTGATE_MAC_SERVICE_CDHASH=$hash node "$box/tools/check-mac-signature.mjs" "$app" >"$box/said" 2>&1 && die "through a link nothing is looked at"
grep -q "its signature is not whole" "$box/said" || die "through a link: $(cat "$box/said")"

# the whole build, with a `pnpm` that builds nothing: an earlier app is not looked at in place of the new one, and only a
# build with a team that is looked at gets the word that src-tauri/build.rs waits for
mkdir "$box/bin"; printf '#!/bin/sh\necho "checks=$MISTGATE_BUNDLE_CHECKS."\n' > "$box/bin/pnpm"; chmod +x "$box/bin/pnpm"
built=src-tauri/target/release/bundle/macos
[[ ! -e $built/Mistgate.app ]] || die "this machine has built the app already"
mkdir -p "$built"; cp -R "$app" "$built/"
said=$(PATH="$box/bin:$PATH" MISTGATE_MAC_TEAM_ID=ABCDE12345 MISTGATE_MAC_SERVICE_CDHASH=$hash node tools/tauri-bundle.mjs 2>&1) && die "a build that has made no app passed"
[[ $said == *"checks=1."*"there is no app"* && ! -e $built/Mistgate.app ]] || die "an earlier app was looked at: $said"
said=$(PATH="$box/bin:$PATH" node tools/tauri-bundle.mjs 2>&1) || die "a build without a team: $said"
[[ $said == *"checks=."* ]] || die "a build without a team says that it is looked at: $said"
echo "the check of a signed build: ok"
