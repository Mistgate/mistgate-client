# Building

Needs Go, Rust (MSVC toolchain), Node with pnpm, on Windows x64.

Go: `core/go.mod` asks for 1.27.4 and an older Go fetches it by itself. Never build the service with Go 1.26.0 or
1.26.1: their Windows UDP read writes into freed stack memory (golang/go#78041) and the service dies at random, a few
times an hour in the forwarder modes, without a message of its own.

```
cd ui
pnpm install
pnpm bundle
```

`pnpm bundle` builds the service into `ui/src-tauri/bin/`, puts `wintun.dll` 0.14.1 beside it (downloaded from
wintun.net once and checked against a pinned SHA-256), then builds the window and the installer:
`ui/src-tauri/target/release/bundle/nsis/Mistgate_<version>_x64-setup.exe`.

It then builds the setup program, the file to give to people:
`ui/src-tauri/target/release/bundle/setup/MistgateSetup_<version>_x64.exe`. It is this same window program built with
the `setup` feature (`ui/src-tauri/src/setup.rs`, `ui/tools/setup-build.mjs`): it shows the design's Setup screens,
carries the installer above inside and runs it silently, with Windows' permission prompt. Where the WebView2 runtime
is missing it shows that installer as it is.

The last step (`ui/tools/no-home-paths.mjs`) stops the build when one of the programs names the home folder or the copy of the
repository it was built in; do not publish what is in `bundle` then. Up to 0.1.15 the window and the setup program did: Rust writes the
paths of its sources into them.

## The service links Xray

VLESS runs on `github.com/xtls/xray-core` as a library, in the service's own process: no second executable. Only what
a VLESS client needs is imported (`internal/xray`: the vless outbound and the tcp, splithttp, websocket, tls and reality
transports; no routing, DNS, stats, commander or config loaders), which makes the service about 7 MB larger (16.1 MB
to 23.1 MB with the flags above). Xray's releases are tagged `v26.x.y`, which Go cannot take as a module version, so
`go.mod` carries the pseudo-version of the release's commit (`v1.260327.1-0.20261109052709-676eaf66f8f0` is v26.11.9).

What is really built is our public fork of that release, by a `replace` in `go.mod`:
[github.com/Mistgate/Xray-core](https://github.com/Mistgate/Xray-core/tree/66e16d25229f), commit `66e16d25229f`. It is
v26.11.9 with two data races fixed and nothing else: in `proxy/proxy.go` the fields of `TrafficState` that the two
directions of a Vision connection share are atomic, and in `common/mux/server.go` `XUDP.Status` is set under
`XUDPManager`'s lock (plus a test, `proxy/vision_test.go`, and the README). The fork's later commits need quic-go 0.65 and
are not used yet. To update, bring the fork to the new release, then `go get github.com/xtls/xray-core@<release commit>`
and move the `replace` to the fork's commit. Xray needs a newer gVisor than the forwarder was written
against (`go.mod` is at the version Xray asks for) and newer `x/net`, `x/sys`, `x/crypto` and uTLS. Xray-core and
`xtls/reality` are MPL-2.0 (a notice of components, if one is shipped, lists them).

## The kill switch, counted in packets

`.github/workflows/live-firewall.yml` (by hand: Actions, live-firewall, Run workflow; about 5 minutes) runs the real session,
engine and firewall as a service on a machine of GitHub and counts with `pktmon` what another program gets out of the network
card while the client is refused, blocked and comes back. Run it before a release and after a change of the session's holds or
of the firewall rules. Never on a PC in use: it closes the network of the whole machine. What it does not cover: the installed
app, a restart of Windows, any protocol but Hysteria2 and AmneziaWG (that one both on the plain adapter and behind the
forwarder, which has no rules for programs or sites to carry here), the real 10 minutes of patience with a refused key (10
seconds here; the checks of the tunnel and the pauses between attempts are shorter too), the way to a server through the card
and the lookup of its name (the server is on the same machine, by address), the local network, DHCP and the neighbours'
addresses (IPv6), Windows' own DNS client, a TCP connection from before the VPN, and what comes in from outside.
A hole shorter than a few milliseconds can be missed; for anything but an open UDP flow, one shorter than 50 ms.

## What the installer does

- Installs for the machine (asks for elevation once) into `Program Files\Mistgate`: `mistgate.exe` (the window),
  `mistgate-clientd.exe` (the service), `wintun.dll`, the uninstaller, Start menu and desktop shortcuts.
- Registers and starts the service (`mistgate-clientd install`: LocalSystem, automatic start). Installing over an
  existing copy stops and removes the old service first, so a VPN connection drops during an update.
- Uninstalling removes the service, the files and the "start with Windows" entry (the entry of the account that
  confirmed the uninstall: when an administrator's password was asked for, the app user's own entry stays). Subscriptions and settings in
  `ProgramData\Mistgate` stay unless "delete application data" is ticked.
- `/S` installs and uninstalls silently.
- `/USER=<SID>` names the Windows account to allow (the setup window passes its own); see "Who may call" in
  `ipc.md`.
- To debug the installed window (a DevTools port through `WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS`), an administrator
  puts an empty file `debug.allow` into the install folder; without it a release window ignores that variable.

The build is not signed yet: Windows SmartScreen warns about the installer, and the service and the window trust
each other by sitting in the same directory (see `docs/ipc.md`), not by a signature.

For development the window's debug binary and a console service are enough: see "Running it by hand" in
`docs/ipc.md`.

## Updates of the installed app

The app looks for a new version in the GitHub releases of this repository (`releases/latest/download/latest.json`),
a little after its start and four times a day, and from Settings > Updates. It installs only an installer whose
signature matches the public key in `ui/src-tauri/tauri.conf.json` (`plugins.updater.pubkey`): a file changed on the
way, or one built by somebody else, is refused and the installed version stays.

`pnpm bundle` signs the installer when it finds the private key (`TAURI_SIGNING_PRIVATE_KEY`, the key or a path to it,
else `~/.mistgate/client-updater.key`) and writes `latest.json` beside it; `MG_RELEASE_NOTES` becomes the "What's new"
list, one line each. Without the key the build is the same app with an installer no installed copy will take as an
update. A fork that wants its own updates makes its own key (`pnpm tauri signer generate`) and puts its public half and
its own release address into `tauri.conf.json`.

A release is the tag `v<version>` with three files: `Mistgate_<version>_x64-setup.exe`, its `.sig`, and `latest.json`
(plus `MistgateSetup_<version>_x64.exe` for a first install). The version is set in `ui/package.json`,
`ui/src-tauri/tauri.conf.json`, `ui/src-tauri/Cargo.toml` and `ServiceVersion` in `core/internal/ipc/server.go`.

## The `mistgate://` link

The installer registers the `mistgate` link scheme for the machine (`HKLM\Software\Classes\mistgate`), so a
subscription page can offer "add to the app": `mistgate://add?url=<the subscription link, URL-encoded>&name=<its title>`.
Windows starts the app with the link; when the app already runs, the second start hands the link to the first and
leaves (`tauri-plugin-single-instance`). The window comes up on its first screen with the link in the "add a subscription" field: nothing is fetched, nothing
is added, and no device is enrolled, until the person presses the button (before 0.1.4 the link was fetched at once
to show its sheet). Only an `https` `url`
is taken (at most 4096 characters, no control characters); `name` is read and not used, the sheet shows the name the
panel gives. The link is never logged. From version 0.1.1.
