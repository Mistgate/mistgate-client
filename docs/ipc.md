# The bridge: window ↔ service

The window (`Mistgate.exe`, the user's rights) never touches the network. Everything is done by the service
(`mistgate-clientd.exe`, LocalSystem), and the window asks it over one named pipe.

## Transport

- Pipe `\\.\pipe\mistgate-client`, byte mode, created by the service. Remote clients are rejected.
- DACL: SYSTEM and Administrators full; the allowed accounts read and write (all interactive users, `IU`, only
  while no account has been recorded yet). The caller check below is the second lock.
- One JSON object per line (UTF-8, `\n`), at most 1 MiB a line. A longer line closes the connection.

```
→ {"id": 7, "method": "connect", "params": {"server": "auto"}}
← {"id": 7, "result": {...}}            or   ← {"id": 7, "error": {"code": "not_trusted", "message": "…"}}
← {"event": "status", "data": {...}}    pushed at any time, no id
```

Errors are codes (`snake_case`); `message` is for the log, the window words its own text from the code. Unknown
method: `unknown_method`. Bad params: `bad_params`.

## Who may call

On every connection the service takes the client's process id from the pipe (`GetNamedPipeClientProcessId`), opens the
process and reads its image path. The connection is **trusted** when:

- the service binary carries an Authenticode signature: the caller's image is signed by the same certificate
  (same signer thumbprint), and the signature is valid;
- the service binary is unsigned (a development build): the caller's image is `Mistgate.exe` or `mistgate.exe` in the
  service's own directory, or the path in `MISTGATE_DEV_CLIENT` (read only by an unsigned build).

Which Windows accounts (from 0.1.6). Besides the above, the installed service serves only the accounts an
administrator allowed. The list (account SIDs) is the file `users` in the data directory, which only SYSTEM and
Administrators can write. `mistgate-clientd allow <SID>` (elevated) adds an account; the setup window passes the
account it runs as (`/USER=<SID>` to the installer inside, which calls `allow` before `install`), so an install
confirmed with another account's administrator password still allows the person who will use the app. With a
list, the pipe's DACL names those accounts instead of all interactive users, and a caller is trusted only if its
process token's account is on the list. With no list (an install updated from a version before 0.1.6, or the
installer run without the setup window) the first caller that passes the check above is written to the list, and
the DACL narrows at the service's next start. To let another account of the same PC use the app, run the setup
program under that account. A console (development) run has no list.

What this check is, and is not. It tells the app, run by an allowed account, from everything else. It does not tell
the app from another program of the same account that drives it: such a program can inject into the window, as it
can into any program of its own account. The simplest way in is closed: a release window drops the engine's
environment variables (`WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS` and its kin: a debugging port, another browser
program, another profile) unless a file `debug.allow` lies beside the program, where only an administrator can put
it. So a program of an allowed account that goes to the length of injecting code can still call everything the
window may call (read the subscription link and the proxy password, switch the kill switch off, connect the machine
elsewhere): Windows gives no boundary between programs of one account.

The window checks the other end too. The installed service runs as LocalSystem, and Windows does not let an ordinary
program open such a process to read its path; so the service names LocalSystem the pipe's owner, and the window
trusts a pipe with that owner (a program without those rights that takes the pipe name first cannot be that owner).
The owner belongs to the pipe's name, though, and the DACL lets an interactive user's program add an instance of its
own to the service's pipe: so the window also wants the process that answered to run in session 0, where services
run and no user's program does (from 0.1.6).
A console service (development) runs as the user: there the window reads the server's path and wants
`mistgate-clientd.exe` in its own directory, or the path in `MISTGATE_DEV_SERVICE` (debug builds only).

An untrusted connection may call `status` and nothing else: every other method (`hello` too) answers `not_trusted`,
and it gets no events. `subscribe` sends future events only: ask `status` once after it. The 1 MiB cap counts the line
without its `\n`. Signatures are checked offline (no revocation lookups); a catalog-only signature does not count. The result of the check is logged once per connection (pid, image path, verdict), never a token or a key.

What this boundary does not cover, on purpose. A program that already runs as an allowed account can do what the
window can: it could press its buttons. So two things are left as they are: the window passes any method to the
service (a list of methods in the window would not take anything away from such a program), and the setup program's
own temporary folder is the user's (the step from that user to an administrator is the UAC prompt, not that folder).

Addresses the service fetches for a caller (a subscription link, a route list by its link): the service runs as
SYSTEM and such a link can name anything the machine reaches. Link-local addresses (`169.254.0.0/16`, `fe80::/10`)
are refused when the connection is made, after the name is resolved; private and loopback addresses are not, a panel
at home or on the same PC is a real case.

## On macOS

The service has the same protocol on a unix socket; the engine is not there yet. The installed service is root's, started by
launchd.

- `mistgate-clientd install [run flags, but not -data]` (root) copies the program to `/Library/Mistgate/mistgate-clientd`, where only root
  may write, makes the group `_mistgate` and the job `net.mistgate.clientd` (`/Library/LaunchDaemons`), and starts it; over
  a service that is there it is an update. The service never runs from the app's own folder: whoever may replace the app
  would get root with it. launchd starts the service again after a crash or an error, not after a stop. A later version that
  is there is not replaced, only started again; when its version cannot be told (`mistgate-clientd version`), nothing is
  written over it. A service from before that command counts as an earlier one. An empty list of accounts gets the person who
  has the screen before the service starts; with `-for <uid>` first, only when that is this account.
- `mistgate-clientd uninstall` (root) takes all of that away, also when the service is dead or cannot start, and with it the
  service's own packet filter rules and its hold on the filter, those of others are left alone. The data stays.
  With `-erase` the data goes too, but only after everything else is gone and no service runs, by launchd's word and by the
  lock `service.lock`, which a service of root's holds from its start to its end; otherwise it is whole. No link in it is followed.
  A group `_mistgate` that has members, or a number outside 400–499, is not used and not removed; one whose number others
  have too is not used.

- `mistgate-clientd allow-console [-for <uid>]` (root) adds the person who has the screen to the list and starts the service
  again.
- These commands wait for each other on `/Library/Mistgate/install.lock`, which stays. One that was cut off is finished
  by the same command again. Exit codes: 0 done, 10 the list of accounts is damaged (`install` has installed and started
  the service, `allow-console` has added nobody), 11 nobody has the screen, or another than the account of `-for`, 12
  not all was removed (the data is whole), 13 the data was not erased, 14 the version of the installed service cannot be
  told, 1 any other failure.
- The window asks an administrator itself (`ui/src-tauri/src/elevate_mac.rs`). It asks only when the build was given a
  team (`MISTGATE_MAC_TEAM_ID`) and the code hash of its service (`MISTGATE_MAC_SERVICE_CDHASH`), the app runs from `/Applications` with the "Developer ID Application" signature of
  that team, its service has that signature and that hash, the person has the screen, and the system is macOS 13, 14, 15
  or 26: a later one has to be looked at first. The window drops the environment it was started with, but for seven names,
  and asks nobody if it finds another one there later; the log then has the name, without the value. At any doubt nobody is asked.
  Each work has a request in words of its own. This look is there so that a build without
  a signature asks for no password; it does not protect from a hostile program of the same account, which can show such
  a request itself. The boundary is what root does. The request goes through the system's Authorization Services, once
  for each piece of work, and not through `osascript`, which loads additions out of the account's own folder. Root then
  runs `elevate_mac.pl`: it copies the service from the app into `/Library/Mistgate`, looks at the signature of the copy
  and runs that copy, with one of four fixed commands, and with the number of the account
  that asked where it is to be let in (`install` and `allow-console`, not `uninstall`). Its answer is one line,
  and only the whole line together with the same exit code of the process counts. In a build without a signature the
  service is installed in a terminal, and the window says nothing of it but that it does not answer.
- What is wrong with the service the window finds out without any rights (`ui/src-tauri/src/mac_service.rs`): from its own place, the
  files of the service, whether macOS has it turned off, and its attempts to connect. Hung up on three times in a row without a
  word, it says that the account is not let in; a damaged list looks the same from outside, and is known only by the code 10. The
  code 1 does not say how far a command got: after `allow-console` the window looks whether the service takes calls, after
  `uninstall` whether its files are there.

- Socket `/Library/Mistgate/mistgate.sock`, in a folder where only root can make a name, mode 0666: who may talk to the service is decided by the caller's account, not by the
  file. A service that is not root (development) listens on `mistgate-client.sock` in the account's own temporary folder
  (`$TMPDIR`), mode 0600.
- The account of the caller comes from the kernel (`LOCAL_PEERCRED`). The accounts are numeric user ids, in the file
  `users` of the data directory; the system's own accounts (below 500) are never on it. As on Windows, the first caller
  that is the window is written to an empty list, and `mistgate-clientd allow <uid>` (root) adds another, which counts
  from the next start of the service, or from the moment the first caller would be written: a list that is there by then is
  taken and not written over. A list that cannot be read, or has no account in it, serves nobody but root until it is
  removed and the service started again. While the list is empty any person's account may connect; with a list, a connection
  of an account that is not on it is closed without an answer (root may connect and read the status). A connection that
  another account had before the list got its first entry stays, untrusted, until it ends.
- One service at a time has the socket: it holds a lock on `mistgate.sock.lock` beside it while it runs.
- The program of the caller comes from the kernel too (`LOCAL_PEERPID` and the path of that process). It is the window when
  it is `/Applications/Mistgate.app/Contents/MacOS/mistgate`, or `mistgate` in the service's own directory, or, for a
  service that is not root, the path in `MISTGATE_DEV_CLIENT`. An app started from another folder is not trusted.
- The boundary is the account. The program is a second look only: a program of an allowed account can start the window's
  file in its own place after it has connected, or drive the window, so it can do what the window can.
- The window checks the other end before it says a word: the account of the socket's peer, from the kernel, has to be root (0).
  A debug build of the window also takes a developer's service, on the socket in `$TMPDIR`, of the developer's own account.
- The window counts the service as there once it has answered `hello` and `subscribe`: anybody may connect to the socket, and
  the service hangs up on an account that it does not serve. On Windows such an account cannot open the pipe at all, and
  there the open pipe is enough.
- The data directory is `/Library/Mistgate/data`, root's alone (0700). A link, a directory of another account, or one where
  somebody else may write, itself or a folder above it, is refused, and the service does not start. The owner, the mode and
  the access control list are looked at.
- There is no kill switch yet: the setting is always "off" and cannot be switched on. A settings file that says
  otherwise keeps its word for later, and the network is not held.

## Methods (v0)

| Method | Params | Result |
|---|---|---|
| `hello` | `{"client": "0.0.1"}` | `{"service": "0.0.1", "trusted": true, "api": 0}` |
| `status` | — | Status |
| `connect` | `{"server": "auto" \| "<server id>", "protocol": "auto" \| "hysteria2" \| "awg" \| "vless" \| "trusttunnel" \| "mist", "sub": "<subscription id>"}` (all optional) | Status |
| `disconnect` | — | Status |
| `pause` | `{"for": "15m" \| "1h" \| "tomorrow", "confirmed": false}` (`confirmed` optional) | Status; `needs_confirm`, `not_on`, `pause_not_saved` (see "Pause") |
| `pause.end` | — | Status; connects now, does nothing without a pause (see "Pause") |
| `portal.open` | — | Status; `no_portal` when no sign-in page was found or the network is not held (see "A network that asks to sign in") |
| `portal.close` | `signed_in` (bool, `false` when left out) | Status |
| `subscribe` | `{"events": ["status", "traffic", "log", "subs", "settings", "diag", "routes", "bypass", "speed"]}` | `{}`; the events then arrive on this connection |
| `subs.list` | — | `{"subs": [Subscription…]}` |
| `subs.preview` | `{"text": "<URL, links, Mihomo profile, or AWG config>"}` | Subscription, not saved (`id` is empty) |
| `subs.add` | `{"text": "<URL, links, Mihomo profile, or AWG config>"}` | Subscription |
| `subs.refresh` | `{"id": "<subscription id>", "auto": false}`; `auto`: the window asks by itself, nobody pressed Update, so the request gives way to what a person does | Subscription |
| `subs.rename` | `{"id": "<subscription id>", "name": "<text>"}` | Subscription, now under the person's own name (64 characters at most) in every answer and event; an update does not change it. An empty name gives back the one of the panel or the link. It stays on this computer |
| `subs.remove` | `{"id": "<subscription id>"}` | `{}` |
| `subs.link` | `{"id": "<subscription id>"}` | `{"url": "<link the user pasted>"}`; `no_link` for a subscription that is not a `url` one |
| `servers.ping` | `{"sub": "<subscription id>", "servers": ["<server id>", …]}` (both optional; empty `sub` selects the first subscription, empty `servers` means all of its servers) | `{"rtt": {"<server id>": <ms>, …}}` |
| `servers.hosts` | `{"sub": "<subscription id>"}` (optional; empty selects the first subscription) | `{"hosts": {"<server id>": {"host": "<name or address>", "ips": ["<address>", ...]}}}`; `ips` are the addresses the name has now (empty for an address or a name that did not resolve in 2 s). For the hint on a server row; never logged |
| `settings.get` | — | Settings |
| `settings.set` | the settings keys to change | Settings |
| `damaged.get` | none | `{"settings": bool, "routes": "all" \| "part" \| "", "subs": bool}`: the damaged files the person has not been told of (see "Damaged files") |
| `damaged.seen` | `{"file": "settings" \| "routes" \| "subs"}` | The `damaged.get` object, after; the person has been told of that file |
| `history.get` | none | the moves between servers of the last 7 days (see "Moves between servers") |
| `proxy.get` | none | ProxyState (see "The local proxy"); carries the password |
| `proxy.password` | none | ProxyState, after a new password was made and the connections that needed the old one were cut |
| `proxy.free_port` | `{"port": "socks"}` or `{"port": "http"}` | ProxyState, after a proxy that could not have its port was moved to a free one; see "The local proxy" |
| `routes.get` | none | Route state, rules, and named collection status |
| `routes.update` | none | The `routes.get` object as it is now; the downloads go on in the background and a `routes` event follows when they end |
| `routes.lists` | none | `{"lists": [{"id": "<list id>", "entries": N, "updated_unix": N, "error": "<code>"}], "unique": N, "duplicates": N}` |
| `routes.set` | `{"direct": Selection, "vpn": Selection, "block": Selection, "bypass": Selection}` (any key may be omitted; an omitted one keeps what is stored). A `Selection` is `{"collections": [...], "sites": [...], "apps": [...]}`, any key may be omitted too, and an omitted one keeps what is stored | The `routes.get` object |
| `routes.check` | `{"site": "<name>"}`; a host name or an https URL of one, checked like a site entry | `{"route": "direct" \| "vpn" \| "block", "by": "mode" \| "site" \| "collection" \| "region" \| "default", "rule": "<entry or collection id>", "dns": "direct" \| "vpn", "bypass": "always" \| "auto" \| "never"}` |
| `routes.dismiss` | `{"route": "direct" \| "vpn", "site": "<name>"}`; `route` is the `suggest` list the site was in | The `routes.get` object |
| `bypass.get` | none | BypassState (see "Bypass state"), with the catalogue |
| `bypass.check` | none | BypassState with `check.running` true, or the error `bypass_off` or `offline`; starts a check unless one is under way |
| `apps.list` | none; a trusted caller only | `{"apps": [{"path": "c:\\tools\\app.exe", "name": "App", "running": true}]}`: the programs for the "Programs" tab (see "Rules by program") |
| `flows.now` | none; a trusted caller only | `{"source": "tunnel", "apps": [{"path": "c:\\tools\\app.exe", "name": "App", "vpn": 5, "direct": 2, "bypass": 0}]}`: the programs with open connections (see "What is going on now") |
| `diag.run` | `{"sub": "<subscription id>"}` (optional; empty selects the first subscription) | Diagnostic State |
| `diag.get` | none | Diagnostic State |
| `diag.cancel` | none | Diagnostic State |
| `speed.run` | `{"direct": false}` (`direct` optional) | Speed State (see "Speed"), or the error `no_vpn_result` |
| `speed.get` | none | Speed State |
| `speed.cancel` | none | Speed State |
| `log.get` | none | `{"entries": [LogEntry...]}`; at most the latest 500 entries |
| `log.clear` | none | `{}`; the log ring is emptied |
| `debug.preview` | `{"sub": "<subscription id>", "parts": ["system", "checks", "log"], "note": "…", "request": "dbr_…"}` (`note`, `request` optional) | `{"id": "<snapshot id>", "count": N, "bytes": N, "lines": [{"ts": 0, "lvl": "info", "src": "…", "msg": "…", "kv": {…}}]}`, see "Debug logs" |
| `debug.send` | `{"id": "<snapshot id>"}` | `{"ok": true, "id": "dbr_…", "lines": N}` or `{"ok": false, "code": "<code>", "retry_s": N}` |
| `debug.decline` | `{"sub": "<subscription id>", "request": "dbr_…"}` | `{"ok": true}` or `{"ok": false, "code": "<code>", "retry_s": N}` |
| `report.set` | `{"sub": "<subscription id>", "on": true \| false}` | Subscription (with the new `report`), see "Block reports" |
| `report.preview` | `{"sub": "<subscription id>"}` | `{"body": {…}, "servers": N}`: exactly the JSON that would go out |
| `report.send` | `{"sub": "<subscription id>"}` | `{"ok": true, "accepted": N}` or `{"ok": false, "code": "<code>", "retry_s": N}` |

Status:

`connect` with server `auto` makes handshakes to the paths the settings allow, a wave of three at a time (outside the
tunnel; the paths of a wave start 250 ms apart, a little at random), and takes the quickest direct path of the first
wave that answers. A wave takes the paths of different transports (UDP: Hysteria2, AmneziaWG; TCP: VLESS, TrustTunnel, Mist)
and different hosts first. The first wave is direct paths only; relays and WARP exits come in the waves after them, or
first when the subscription has no direct path. At most three waves are tried; when none answers, the first path of the
first wave is tried anyway. A first `connect` of Auto whose path failed with `server_not_found`, `no_server_answers` or
`verify_failed` goes on to another path at once, with no backoff and no `error`, up to four attempts and 40 seconds in
all (and while a path is left); only then does it end as any first `connect` does. Paths that failed are left out of
Auto's next choice (see `on_server_down`). `server_id` is the id of the server in use while connected: names repeat,
ids do not.

A path whose entry address (a relay arm's: the relay's) is an IPv6 literal is not for a device without IPv6 outside the tunnel (a route out of the
tunnel to a global address, through an interface that has a global address that is not Teredo's or 6to4's; looked up at most every 30 s).
Auto then takes no such path: not in a race, not in the background probes or a move to a quicker path, and nothing is noted for it in
the memory or the quarantine (one `info` line `auto: IPv6 paths left out` per attempt). A `connect` to one by name ends
at once with `no_ipv6`, with no wait for a server that cannot be reached; so does an Auto whose every path is such. `servers.ping` and
`diag.run` still try these paths as before. The paths stay in `subs.list`, marked `needs_ipv6`.

Auto remembers, for each network, which paths worked: a connect that came up through a path, a failed attempt that
ended in `verify_failed`, and a `no_server_answers` of the known path Auto went to at once are noted for the network the
machine is on (a race nobody answered names no path, so an outage of the network sets none aside; `offline`,
`auth_rejected`, `tunnel_failed`, `cert_rejected`, `server_not_found`, a cancelled attempt, and the death of a live connection (but for one in a stall, below) are not noted either).
A path that failed twice in a row is left out of Auto's choice for 2 minutes, then 10, 30 and 120 for each failure
after that; a success lifts it. When the first attempt of a round meets a path that worked in this network within the
last 24 hours, has not failed since and is not set aside, Auto goes to it at once, with no race of handshakes (the best
by round trip, failure share and kind of path if there are several); if that fails, the next attempt is a race as above.
A network is told by the kind of the interface that has the default route and its IPv4 gateway, hashed with a random
salt of the install; the file `<data directory>\auto.json` holds the salt, those hashes and the ids of paths with the
times (also of the last data seen to go through the path and of the last freeze), a failure share, a round trip and a
quarantine end for each, for at most 16 networks and 128 paths each. It has
no addresses, no names of networks, hosts or paths, and no account names; a missing or broken file is an empty memory,
and one that another program held when the service started is left as it is and not written in that run,
and a path that is gone from the subscriptions is dropped from it.

`auto: true` in the status says that Auto picked the path in use (a server the person named leaves it out), and `reason`
why: `known` (the memory's path, at once), `only` (it is the one candidate), `failover` (another path failed in this
round, or the connection died on another path), `freeze` (the last path let the connection start and carried no data, see
below), `degraded` (the last path was poor, and Auto moved on by choice, see below), `upgrade` (Auto moved by choice
to a much quicker path while the connection was well, or went back from the path for allowlists to an ordinary one; see
below) or else `fastest` (the race). Both keys are absent when they do not apply and while the session is not connected.

`switched` in the status says which path Auto left on its own in this session and why, once the path it went to is up:
`{"from_protocol": "hysteria2", "from_server": "Germany", "reason": "no_server_answers", "unix": 1767225600}`. `from_server`
is the name of the path as the status gives it in `server`. `reason` is the code the attempt on that path failed with
(`no_server_answers`, `verify_failed`, `server_not_found`, `tunnel_failed`, `cert_rejected`, ...; a failed attempt of a network that is not
there, `offline`, names no path), or `session_lost` (the connection on it died), `verify_failed` (it carried no data, the
`freeze` above) or `degraded` (it was poor). When several paths failed in a row, it is the first of them. An `upgrade` move
and a return to the same path leave it out. It stays while the session goes on on that path (it is not cleared by a
reconnect), and is absent after the person's `connect` or `disconnect`, and for a named server. A move to another path
has a note of its own, or none, as when a refresh took the path out of the subscription.

### Moves between servers

`history.get` answers with every move of the last 7 days, 100 at most, the newest first:

```json
{"kept": "disk", "since_unix": 1766700000, "moves": [
  {"n": 41, "unix": 1766760000, "reason": "session_lost", "by": "service", "auto": true,
   "from": {"id": "…", "name": "Frankfurt", "protocol": "hysteria2", "sub": "…"},
   "to": {"id": "…", "name": "Amsterdam", "protocol": "vless", "sub": "…"}}]}
```

A move is noted when the path it goes to is up, before the `status` with `connected` goes out: a window that reads the
history again at that event has it. `from` is the path that was up before. When none was, it is the first path that failed:
a first connect that went from a path that did not answer to another one is a move too, with a named server as with Auto (not
one whose server had not heard of a new device yet: that is asked again). So it is when the server the person picked did
not come up and the session went on to another (`on_server_down`): from the one they picked, by the service. A session that
ended by itself (`error`, `blocked`) still counts as where the VPN was, until the status is `off` or the person disconnects.
The same path again is none, nor is a `connect` after `disconnect`, nor anything in the bypass, nor attempts that all failed.

- `reason`: why `from` was left: a code as in `switched`, or a move by choice: `upgrade` (to a path that has proved much
  quicker) or `return` (from the path for allowlists back to an ordinary one, which is within reach again in this
  network; it says nothing of its speed; `reason` in the status is `upgrade` for both). Empty when it did not fail (the
  person's connect, a changed setting, a path that is no longer in the subscription) or when it is not known any more.
  With `person` it is there when Auto tried that very path first and it failed.
- `by`: `person` when they connected while the session was there, `service` otherwise. `auto`: Auto picked the path in `to`, so
  `person` with `auto` is a press on Connect that landed elsewhere, not a pick of that server.
- `from` and `to` may have the same name: a provider that changes a server's key makes another path of it.
- `name` is the one the list had then, `sub` the subscription's id. There are no addresses and no sites, except
  where the author of a link named a server by its address.
- `n` only grows: it is the order, whatever the clock did. Moves noted while the clock was ahead are left out until then.
  A clock that is more than 7 days ahead for a while takes the older moves with it; `since_unix` says so (it is the
  time of the answer, until the clock has caught up). Moves noted while it was more than 7 days behind go when it is right.
- `since_unix` is always there, with no moves too: from then on nothing is missing (when the history began, 7 days ago, or the oldest of the 100).
- `kept`: `disk` (`server-history.json` in the data directory) or `memory`: until the service ends (a router, or a file
  that another program held when the service started: it is left as it is, for the next start).

The moves of a subscription go when it is removed. The history is in no report, no debug log and no event.

A session that ended in `no_subscription` or `auth_rejected` comes back by itself: when a change of the subscription names
the chosen path again and the person has not disconnected since (`last_on`), the service connects to what they had chosen.
After `auth_rejected` the path and its key may be the same as before, so the change must be one of these: other paths or keys
(or a path that was gone and is back); another end or traffic limit, or a plan that is valid again; or, with nothing new, a
refresh that went through after the last attempt, at least 10 minutes after it. The service asks for such a refresh once,
10.5 minutes after the refusal that ended the session (at most once an hour while the subscription stays as it was; a connection, a disconnect or a new attempt
calls it off, and a request without an answer changes nothing). A return that fails for another reason is
tried again by the same rule. A `blocked` session comes back with the network held through every attempt, as a reconnect
(from `no_subscription` as a new connect: `connecting` first).
A return that ends while the network is closed (a setting changed meanwhile, or `always`) ends in `blocked` with its code,
not in `error`, so that the window has its "Unblock internet". One press opens the network: the window calls `disconnect`
and, where `always` still holds the network after it (`blocked`, `kill_switch`), sets `kill_switch` to `while`. Where `always`
alone holds it already (`blocked` with `kill_switch` or `no_subscription`) the window only does the second, which keeps the
return after a renewal. The same button is there with `perhaps_closed` (below), and not with `cannot_close` alone: the network
is open then, and there is nothing to unblock. `always` alone goes on trying in `off` and after `no_subscription`.
Right after the panel enrolled this device anew (a removed device that the person returned with "Update" or by adding the
link, a changed link, a new subscription) a server may refuse the key because the panel has not told it yet. Such a refusal
is not shown: the state stays `connecting` (or `reconnecting`), the network as closed or open as it was (`always` turned on
meanwhile closes it at once; a hold with the kill switch `off` ends with the refusal), and the service tries again after 0.5, 1, 2, 3, 5, 5 and 5 s, no pause ending later than 30 s
after the enrolment; `auto` takes another path meanwhile. After that the refusal ends the attempt as any other. A key that is not
new gets none of these attempts.
`renewed_unix` in the status says when such a connection came up; it is absent after any other connect. A kill
switch turned to `always` after the session makes the status `blocked`, `kill_switch`: the VPN comes back from it too, and
when that hold is lifted first the status is the old `error` again, not `off`. At start, when `autoconnect`, `restore` or the kill switch
would have brought the VPN back and the subscription has no path now, the service begins the connect all the same: it ends in
`no_subscription` at once (`blocked` in `always`) and waits for the renewal.

Known limits: a session that ended in `auth_rejected` is not remembered over a restart while the subscription still has its
paths; a server chosen by hand from a plain link counts as gone when its key changes; a subscription removed and added again
is another one; with a clock that runs ahead a plan looks ended early; "Unblock internet" ends a `blocked`, `auth_rejected`
session (`disconnect`), so a renewal does not bring that one back.

Auto also watches the connection it made (only with the memory above, and not on a server the person named or on the
path marked `purpose: whitelist`, except for the return from it, below). Nothing here changes what Auto does when there
is no memory.

- Does data go? A few seconds (2 to 5, by chance) after the connection came up, Auto downloads 128 KiB through the
  tunnel itself, from the first of the two public speed-test hosts that the network check's freeze test uses (the second
  when the first fails; the targets and the verdicts are those of `core/internal/diag/freeze.go`; the download leaves
  the machine only through the VPN). When it completes, the memory notes that data went through the path (good for 24
  hours, which spares the check). It is not made when that note is fresh, when 256 KiB have already come through the
  connection, in the game mode (`game`), or when the subscription has no other path. When the download began and then
  stalled or was cut, and the second host did not complete either, the path is marked as failed and as frozen (a failure
  share and a cost in the choice of paths that lasts 24 hours, until data is seen to go through it), and Auto goes to
  another path at once: the network is held as for a change of route, the path is left out of the choice, and the status
  says `reason: "freeze"`. Only one such move is made in a row: when the next path does not pass either, the network or
  the target is more likely at fault, and Auto stays on it, unmarked. A person's `connect` starts the count again. A
  check that could not tell (nothing could be reached) does nothing. `auto_switch` does not stop this move.
- Stall. Data going out (32 KiB or more in 6 seconds or longer) with none coming back is a stall. Two health probes in a row that
  fail during a stall end the connection at once instead of after the usual 20 seconds, and the path is marked as
  failed in the memory (an ordinary death is not marked: a change of Wi-Fi is no fault of the server). But two deaths in a
  row on one path, each within 10 minutes of its connection, are marked, and put the path aside.
- A lost network and a sleep. No stall, freeze or young death is held against the path when the network changed or the PC
  woke up while the connection was up and less than a minute before, or, for the first young death, up to 6 seconds after. What the
  session does then is the same. At most three changes in 30 minutes count so (not among them: a sleep of 2 minutes or
  longer, after which the session makes a new connection itself). A return from the path for allowlists (below) is marked
  whatever the network did.
- Degraded. The probes of the last 3 minutes are kept. When at least 9 of them are there and 30% have failed (45% for
  AmneziaWG, whose single probes fail with no loss at all), the connection is
  *degraded*; in the game mode only a loss of half of the probes of 2 minutes (at least 6) counts. A degraded connection
  makes Auto look for a replacement: the quickest answer of the other paths (the handshakes of `connect`, outside the
  tunnel), without the paths in quarantine and the paths it left in the last 30 minutes. None found: it stays, with the
  status as it was, and looks again no sooner than 3 minutes later. One found: it waits for a quiet moment (the speed, up
  and down together, under 64 KB/s for 5 seconds on end; at most 60 seconds, then it goes anyway), looks once more at
  the connection and the limits, and goes to that path as for a change of route; the status says `reason: "degraded"`.
  The limits: no sooner than 3 minutes after the last such move, at most 4 in an hour and 12 in a day (counted since the
  service started, not kept in a file), and not back to a path it left by choice within 30 minutes. A server the person
  named, the path marked `purpose: whitelist` and a setting `auto_switch: false` are never moved by choice; with
  `auto_switch: false` a connection that died, and a freeze, still go to another path.
- Probes of the other paths. Now and then, about every 30 minutes (70 to 130 percent of it, by chance; every 10 minutes
  while the connection is degraded or on the path for allowlists), Auto makes one handshake, outside the tunnel and as
  `connect` makes it, to the best few other paths and writes what it saw to the memory: an answer is a success with its
  round trip, no answer a failure (two in a row put the path aside as above), but only once a health probe of the
  connection has passed after the round, and never when the network changed during it, and a path that is not tried (the one
  whose AmneziaWG key the live tunnel uses, or another with the same key: a second handshake with a key cuts the first
  tunnel) is noted for neither. The rounds are made while the connection works: not while its own health probes are
  failing two in a row, since a path that is silent then may be a cut network. The paths are those of the subscription's
  round that are not set aside, the best by the memory's score: three, each at most once in 2 hours, and at most 2 probes
  in an hour while the connection is well; while it is degraded, and on the path for allowlists (there: the two best
  ordinary paths, set aside or not, since only a probe tells that one answers again), each at most once in 5 minutes and 6 probes in an hour. In the game mode never more than 2 in an
  hour, and in any mode never more than 48 in 24 hours (all counted since the service started, not kept in a file). The
  log has `auto: probed count=...` for a round, and once more when its silent paths are marked.
- Upgrade. A connection that is well (not degraded) moves by choice to a path that has proved much quicker, when all of
  this holds: `auto_switch` is on and the game mode is off; the connection has been on its path for 60 minutes; the line
  has been idle for 60 seconds (rx and tx together under 4 KB/s the whole time; the move is not forced by waiting);
  the round trip of the path in use is known (`rtt_ms` of `traffic`, the same handshake outside the tunnel); the other path
  answered the two last probes made 10 minutes apart or more, the later no more than 3 hours ago; its round trip (the later
  answer) is at most 0.6 of the path in use and at least 60 ms less; it is not set aside; the limits of the degraded move
  allow it (3 minutes since the last move, 4 in an hour, 12 in a day) and Auto did not leave that path by choice in the
  last 2 hours (30 minutes for the degraded move). With a probe of a path at most once in 2 hours, the earliest an upgrade
  can come is about 2 hours after the connection. The move is made as the degraded one is, and the status says
  `reason: "upgrade"`; the log has `auto: switch path=... reason=upgrade`.
- Back from the path for allowlists. When `whitelist_auto` has taken the session to the path marked `purpose:
  whitelist` (`whitelist_by_rule`), an Auto that has the memory goes on probing the two best ordinary paths (every 10
  minutes about, each at most once in 5 minutes). When one has answered two probes, made after the session came to the
  path for allowlists and 5 minutes apart or more, and is not set aside, the session goes back to it at a quiet moment
  (the speed under 64 KB/s for 5 seconds; at most 60 seconds, then it goes anyway), as for a change of route, and the
  status says `reason: "upgrade"`, with the marks of the path for allowlists gone. `auto_switch: false` does not stop
  this move: the path for allowlists is an emergency path, and the person does not want to stay on it. If the attempt to
  the ordinary path fails (whatever the code but `offline` or a refused account), or the check of data finds it frozen
  in the first minute, the path is marked in the memory (two failures, which put it aside for 2 minutes and then longer
  while they go on, and the freeze mark) and the session goes straight back to the path for allowlists, with no round of
  the ordinary paths first; the next return needs two new answers. Without the memory, the session stays on the path for
  allowlists until the person reconnects or picks another server, as before.

The log has, for these, lines with the path's id and numbers only: `auto: proof path=… state=ok|freeze`,
`auto: dead path=… reason=stall`, `auto: degraded path=… count=… ms=…` (failed probes and the median round trip of the
probes of the window), `auto: switch path=… reason=degraded|upgrade` and `auto: probed count=…`.

While connecting, `server` and `protocol` reflect the request. Once connected, they hold the profile name and
protocol that are actually in use (`hysteria2`, `awg`, `vless`, `trusttunnel` or `mist`; a window that only knows the first two must show an
unknown value as plain text, not guess).

VLESS runs on an embedded Xray-core (REALITY or TLS; raw, xhttp or ws transport; Vision flow), only from a panel's
client API. Its handshake is a whole session through the server (the transport's security, the user, and the server's own
way out), made before the adapter exists. A failed one ends the connect with `auth_rejected` when the server answered
but would not take the client (an unknown user, a REALITY key or short id it does not know), `tunnel_failed` for a profile
Xray cannot use, and `no_server_answers` otherwise. Xray's own log is off and nothing it could write reaches the log of the
service. VLESS has no answer to a connection before the target speaks, so a target that cannot be reached shows to
the application as a connection that closes right after it opens.

```json
{"state": "off", "step": "", "since_unix": 0, "server": "", "server_id": "", "protocol": "", "route": "", "error": ""}
```

`state`: `off` · `connecting` · `connected` · `reconnecting` · `error` · `blocked` · `sign_in` (the network is open for a sign-in page, see "A network that asks to sign in") · `paused` (see "Pause").
`step` while connecting or retrying: `resolve` · `handshake` · `tunnel` · `verify`; `step_unix` is when the step began
(absent before the first one). Most steps take seconds; `handshake` of a `dnstunnel` path takes up to 90 s, the time
its session needs to come up. `error`: a code such as `no_server_answers`,
`no_subscription`, `offline`, `server_not_found`, `auth_rejected`, `tunnel_failed`, `cert_rejected` (TrustTunnel and Mist: the server's
certificate did not pass the check; retried like `tunnel_failed`), `verify_failed`, `unsupported_os`,
`no_ipv6` (the path's address is IPv6 and the device has no IPv6; retried like `server_not_found`), or `kill_switch`.

`reconnecting` means the service detected a dead tunnel and is retrying; whether the network stays closed depends on
`kill_switch`. `error` may contain the most recent failed retry code. `blocked` means that the network is closed: an attempt
that held it ended the session, or the `always` kill switch is holding it. An attempt that did not hold it ends in `error`
with the same code, and the network is open. So a retry given up for good (`auth_rejected`, `unsupported_os`) is `blocked`
with `while` and `error` with `off`, and a change of the server whose new one does not answer is `blocked` with `while`.
Whether it was held is the attempt's own: a kill switch changed to `while` during it closes nothing until the
tunnel is up or the next attempt begins (`always` closes the network at once, and an attempt that left it open begins again),
and a change of `dns`,
`mtu` or the route mode holds the network for the attempt that follows, in a first `connect` too; with `off` for that one
attempt only: when it fails the network opens and the attempts go on. Where the
firewall is not available (a console run) it is always `error`. With the kill switch `off` the next change of any setting
opens a `blocked` network (the status goes to `error` with the same code), and turned off during an attempt that holds the
network it opens it at once and the attempt starts again without the hold (an attempt that begins before the service has
heard of the change opens it at its end). `no_subscription` (the server
is gone from the subscriptions) is never retried and never holds the network: the session ends in `error` with the code
and the engine is stopped. In `always` the network stays closed, as after a `disconnect`, and the status is `blocked` with
the code; `always` turned down opens it (`error`, the same code). Calling
`connect` in `reconnecting`, or in `blocked` with another code than `kill_switch` and `no_subscription`, retries immediately, with the network as closed as it was, and again until it
connects, `disconnect` is called or an attempt ends the session: `auth_rejected` (in `always` at once, otherwise when the
refusals have lasted ten minutes; after that every `connect` gets one attempt, until one succeeds), `unsupported_os`, and `no_subscription`, which
ends as above. From `blocked` with `kill_switch` or `no_subscription` it
starts a normal connect with the network held, and the subscription is refreshed first. Calling `disconnect` stops retries; in `always` it leaves the network
held and reports `blocked` with `kill_switch`, otherwise it opens the network. A first
user-initiated `connect` failure ends in `error` with the network open (but for the changes named above). In `always` the network is held already, so a
failed first `connect` goes the way of a dropped session: `reconnecting` with the attempt's error code and the usual
retries (and a network change starts an attempt at once; in one that the service began itself, `offline` is no failure of a
server); only `auth_rejected`, `unsupported_os` and `no_subscription` end in `blocked`.

While the server in use (connecting or connected) is one marked `purpose: whitelist`, the status carries
`purpose: "whitelist"`, and `whitelist_by_rule: true` when `whitelist_auto` chose it. `whitelist_hint: true` says "the
ordinary servers do not answer and this subscription has a server for allowlists": it rises when an ordinary server
failed for a reason of the network (a connect that failed outright; two failed retries in `reconnect`; a whole failed
round in `next`) and `whitelist_auto` did not act, and falls when an ordinary server connects, the person picks a
server, or the subscriptions change. The three keys are absent when they do not apply. A session on the server that
`whitelist_auto` chose which ends (`error`, `blocked`) keeps `purpose` and `whitelist_by_rule`, so that the window can
say which server it was that did not come up.

`resync` says that the service asked the panel for the subscription again because the session ended an attempt with
`no_server_answers` (in `reconnecting`, `error` or `blocked`; not for `offline`, `server_not_found` or `auth_rejected`; a
`auth_rejected` has its own refresh, which sets no `resync`). One request at most in 10 minutes for each subscription,
shared with that refresh (the panel counts 30 requests an hour per device, a `304` too); it leaves outside the tunnel,
as `subs.refresh` does. Values: `running` (the request is on its way), then how it ended: `changed` (the panel gave other
paths: a `reconnecting` session makes its next attempt at once
instead of waiting for the retry delay), `same` (a `304`, or the same paths: the retries go on as before, the cause
is more likely the network) or `failed` (the panel did not answer or refused, or the link is dead and its wait is not
over, so nothing was asked). `resync_unix` is when the value was set.
Both keys stay while the session keeps trying, and are gone once it connects, is stopped or `connect` is called; they
are absent otherwise. A first `connect` that ended in `error` with `no_server_answers` gets one new attempt after
`changed`, as if the person pressed it again: the status goes to `connecting` and keeps `resync: "changed"` until that
attempt ends. If it fails too, the session stays in `error`. From `blocked` it goes to `reconnecting`, as a `connect` does.

`other_vpn` says that another VPN is on this PC while the session runs: `{"engine": "amnezia", "state": "default_route"}`.
The service looks once, when `connect` begins (Windows; the network adapters and the routes of the PC), and the key
stays in the status of that session; it is absent when nothing was found, on other systems, and once the session is
stopped. `engine` is one of `amnezia`, `happ`, `mihomo` (Clash, Meta), `wireguard`, `openvpn`, `outline`, `v2ray`,
`singbox`, `hiddify`, or `tap`, `wintun`, `other` for an adapter that is a VPN's but has no name of its own. `state` is
`default_route` when that VPN owns the route that wins for all traffic (both halves `0.0.0.0/1` and `128.0.0.0/1` count):
a strong sign, Mistgate's traffic may not get out and the attempt may end in `no_server_answers`; `present` when the
adapter is only up (a weak sign). It is a warning only: the connect is not held up and the other VPN's routes are not
touched. The log has the same two words (`other vpn found`), with the engines of all the adapters found and no adapter
names.

`on_server_down` is about a server the person chose by name. `auto` has its own way round the paths: it picks a path at
every attempt (as above) and leaves out the paths that failed twice since the last success, until every path has had its
two failures (then the round starts again); a tunnel that came up but carried no traffic (`verify_failed`) counts as two
failures at once. `status.server` stays `auto` while it retries, and none of the values below moves it to a server.

With `on_server_down: "reconnect"` (default) every retry targets the same server. With `"next"`, a `reconnecting`
session that fails two attempts in a row on one server sends its next attempt to the next server of the same
subscription (the order of the subscription's list, wrapping around), and again after every two failures; `status.server`
shows the server being tried. Servers the `protocol` setting rules out are skipped; the server the user chose is always in
the round, so after every server has had its two attempts the round starts again from it. The backoff keeps growing
across switches. A single server has no next one and is retried.

With `"fastest"` the trigger is the same (two failed attempts in a row on one server), but the third attempt first
sends a handshake to the other servers of the round (the same set `"next"` walks, outside the tunnel, in waves like
those of `auto`, 3 s each) and goes to the one that answered with the smallest round trip in the first wave that answers. If none answers, it goes to the next server in
list order, as `"next"` does. `status.server` shows the new server once that attempt has finished (the pick itself takes
a few seconds). Everything else in the paragraph above holds. This applies only to retries
of a session that was connected or is reconnecting, and to those after a pause, never to the first `connect` (in `always` a failed first `connect` is
retried as a reconnect, so it counts there), and it does not change the user's choice:
`last_server` stays, and a `connect` call goes to the server it names (an omitted or `auto` server in `reconnecting`
means the user's original choice, not the one the retries moved to; in `blocked` it is Auto).

Settings are saved as plain JSON in `<data directory>\settings.json`; a missing file starts with defaults. A value that this
version does not know, as after a return to an older version, is replaced by its default in the replies and stays in the file
until that setting is changed; an unknown `kill_switch` counts as `while` (on macOS, which has none, as `off`). Of a damaged file the settings before the damage
are kept (`kill_switch` is written first), and before it is written over the file is copied to `settings.bad`, if
that can be written; `routes.json` and the subscriptions have such copies too (`routes.bad`, `subscriptions.bad`). A later
damage takes `.bad2` and `.bad3`, and only the last of the three is written over. When the
subscriptions cannot be copied, the service does not start rather than write over them.

**Damaged files.** The service also tells the window what a damaged file cost, once. `damaged.get` has `settings`
`true` for a settings file that could not be read whole; `routes` is `all` when no rule of a damaged `routes.json` is
left and `part` when some are; `subs` is `true` when the subscriptions were started empty (not when the spare took their
place). The note is kept beside the file (`settings.lost`, `routes.lost`, `subscriptions.lost`: a word and the sha256 of
the damaged content), so it outlives a restart and the service writing the file anew. `damaged.seen` ends it: it changes
no file of settings, rules or subscriptions, and a file that is still as it was is not told of again. Once it has been
written over, a later damage is told of. A list with a subscription in it ends the note of the subscriptions by itself.
A note that cannot be read counts as `all`; one that cannot be written does not stop the service, which then tells it until
the file has been written over and the service restarts; `damaged.seen` answers `service_error` when it cannot write. There is no event.

With an unknown `mode` the service does not bring back at its start what was up,
unless `restore` or `autoconnect` is on: these connect the VPN.
`kill_switch` is `off`, `while`, or `always` (default `while`); `lan` allows private and link-local addresses through
the kill switch (default `true`); `protocol` is `auto`, `hysteria2`, `awg`, `vless`, `trusttunnel` or `mist` (default `auto`); `game` prefers AWG
when protocol selection is automatic (default `false`); `route_mode` is `all`, `smart`, or `selected` (default `all`), and
`route_region` is `auto`, `none`, or a two-letter lower-case country code (default `auto`). `mode` is `vpn` or `bypass`
(default `vpn`): what `connect` does. In `bypass` no server is used and the kill switch is not in force whatever `kill_switch` says: the
network is never held, and the service start connects by `autoconnect` or `restore` without a `last_server`. `bypass_direct` (default `true`)
gives the bypass to the direct flows of `smart` and `selected` in `vpn`. In `bypass` every flow goes direct, TLS through the bypass, DNS through resolvers the service asks itself; the
rules read as in `smart` (the direct selection are exceptions, the block list blocks). `bypass_direct` does nothing yet. `settings.set` accepts only these keys, updates only the keys
provided, and returns `bad_params` for an unknown key or invalid value. Changes apply immediately to the active
firewall policy and are pushed to subscribers of `settings` as a Settings object. When `connect.protocol` is omitted
or `auto`, automatic selection uses the configured `protocol`; when that is also `auto`, `game: true` prefers AWG if
the selected subscription has one. A concrete server id always uses that server's protocol.

Connection settings added after the first ones (all keys of `settings.get` / `settings.set`):

| Key | Values | Default | Meaning |
|---|---|---|---|
| `on_server_down` | `reconnect`, `next`, `fastest` | `reconnect` | What the retries do when the server stays down: keep trying the same server, move to the next server of the subscription, or move to the one that answers soonest (see the reconnect text above) |
| `auto_switch` | `true`, `false` | `true` | Whether Auto may move to another path by itself while the connection works but is poor (see "degraded" above). `false`: only when the connection has stopped working (it still moves for a freeze, and back from the path for allowlists, see "Back from the path for allowlists" above); it also stops the move to a quicker path of an idle connection ("Upgrade"). The background probes go on |
| `whitelist_auto` | `true`, `false` | `false` | When the ordinary servers of the subscription have all failed in a row (each twice) in a session that was up, after a pause, or with `always` in a first connect too, move to the subscription's server marked `purpose: whitelist`. With `on_server_down: "reconnect"` the retries then walk the ordinary servers first, when the subscription has such a server. The session stays on that server until the person reconnects or picks another; an Auto that has the memory also goes back to an ordinary path that answers the background probes again (see "Back from the path for allowlists" above) |
| `restore` | `true`, `false` | `false` | Bring the VPN back when the service starts if it was on when the service stopped (see Auto-connect) |
| `dns` | `auto`, or one or two IP addresses joined with a comma | `auto` | The tunnel's DNS servers. `auto` takes the first that exists of: the profile's own (AmneziaWG), the panel's (managed subscriptions, see "The panel's DNS"), `1.1.1.1` and `1.0.0.1` |
| `mtu` | `0`, or `1280` to `1500` | `0` | The tunnel adapter's MTU. `0` is automatic |
| `proxy` | `true`, `false` | `false` | The local proxy (SOCKS5 and HTTP, this machine only); see "The local proxy" |
| `proxy_lan` | `true`, `false` | `false` | Let the devices of the home network use the proxy too; does nothing while `proxy` is off |
| `proxy_local_login` | `true`, `false` | `false` | Programs on this machine need the proxy's login too; does nothing while `proxy` is off |
| `proxy_socks_port`, `proxy_http_port` | 1024 to 65535, and the two differ | `1080`, `8080` | Where the local proxy listens. A file of an older version has none and gets the defaults; so does one where both are the same |

`dns` takes one or two valid IPv4 or IPv6 addresses (no port, not unspecified, not loopback); a value is stored
normalised (`netip.Addr` text, joined with `,`), and anything else is `bad_params`. The servers are reached through the
tunnel like any other destination, in every protocol and every route mode; they are the adapter's DNS and the only DNS
the kill switch lets out. `mtu` replaces the adapter's value in every protocol (Hysteria2 and VLESS otherwise use 1500). For
AmneziaWG the adapter gets the smaller of `mtu` and the profile's own MTU (1280 when the profile has none), because
a size above the one the server expects only breaks packets. Changing `dns` or `mtu` while connecting, connected or
reconnecting restarts the attempt with the network held, like a change of the AmneziaWG path (the status goes
`reconnecting`; with `off` it is held for the first attempt only); with no tunnel it applies to the next connect.

`last_server`, `last_sub` and `last_on` are kept by the service for Auto-connect and `restore`: `connect` sets
`last_on: true` and `disconnect` sets it `false`. They are ordinary keys of `settings.set` too, but the window has no reason
to write them.

| `kill_switch` | connected | tunnel died / retrying | off or first connect failed | service start |
|---|---|---|---|---|
| `off` | DNS rules only | network open; retries are unheld (`reconnecting`; `error` for `auth_rejected`, `unsupported_os`) | open | open |
| `while` | full rules | held | open | open |
| `always` | full rules | held; failed attempt is retried (`reconnecting`; `blocked` for `auth_rejected`, `unsupported_os`, `no_subscription`) | held; `reconnecting` with the failure code while retrying, `blocked` with `kill_switch` after `disconnect` | held at once |

`off` still denies DNS outside the tunnel's resolvers while connected. `lan: false` removes the local network permits
from full rules, including while held. `always` uses the dynamic WFP session, so its rules start when the service
starts and disappear if the service crashes. The network is open from boot until service startup and after a crash;
persistent firewall rules are not installed. A console run has no service SID, so Windows rejects the rules with
`ERROR_NO_SUCH_GROUP`; it cannot hold the network. It warns once and reports ordinary `off` or `error` status instead
of claiming the network is blocked.

Windows changes the rules in one step, so new ones that it refuses leave those before them. When they close the network it
stays closed and the status says so; the service tries the new ones again every 2 seconds. When they do not, the network is
open against the setting, and the status has `cannot_close: true` beside its `state` (`off`, `error`, `connecting` or
`reconnecting`) until it is closed: the service tries that every 2 seconds too, `off` and `error` become `blocked` then, and the
attempts go on meanwhile. The same is said where Windows does not tell whether it still has the rules before: they are left
alone, so the network may be closed all the same, and `perhaps_closed: true` beside `cannot_close` says so. With `kill_switch` turned down, in the bypass and after `disconnect` (but in `always`) it goes, and the
network is open by the setting. Those open it whatever the firewall refuses, and so does the end of an attempt that held it
with `off`. While the network is open for a sign-in it is `error` that says
it, see "A network that asks to sign in".

Routing: `all` sends all connections through the VPN. `smart` sends IPv4 connections to addresses in the selected
region directly over the physical network and sends other addresses through the VPN. `none`, an unavailable region
list, or an unresolved `auto` selection behaves as `all`. Private, loopback, link-local, multicast and port 53 DNS
flows stay out of the direct path. Routing uses addresses only: it does not inspect site names or choose by application,
and it does not route IPv6 directly.

Country lists are fetched from `https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/<cc>.list`,
with `https://cdn.jsdelivr.net/gh/MetaCubeX/meta-rules-dat@meta/geo/geoip/<cc>.list` as the fallback. Plain cached
files are kept at `<data directory>\geo\<cc>.list` and refreshed after 24 hours over ordinary sockets, so refreshes
use the VPN when it is connected. A stale list remains in use if refresh fails. A list whose download failed or was refused
is asked for again after about a minute, then after 2, 4, 8 and so on, an hour at most. The waits begin anew when requests take
another way (another network, the VPN up or down), and end with a good download or `routes.update`; they are kept in
memory only. The site lists below wait the same way, and are asked for again without being used. For `route_region: "auto"`, the
service checks one STUN answer against `ru`, `by`, `kz`, `cn`, `ir` and `tr`. The public address is used only for that
local country lookup, then discarded; it is never stored, logged or returned.

`routes.get` and the `routes` event share this object: `mode` and `region` are the configured settings; `effective`
is the selected country (`none` when auto has no match), `selected` in selected mode, or `none` in all mode;
`available` reports whether the smart-mode region list is cached; `entries` is the number of IPv4 prefixes in that
list; and `updated_unix` is the cached file time, or `0` when no file exists. `rules` has `direct`, `vpn` and `block`
selections, each with `collections`, `sites` and `apps` arrays (all three are always present, empty ones are `[]`;
`block.apps` is always empty). `collections` reports each named collection's `id`,
`available` (whether a valid cached list is present), `entries` (the number of valid unique domains), and
`updated_unix`, for the collections of all three selections. `block_active` is `true` in `smart` and `selected` and
`false` in `all`: the block lists work only where the forwarder runs (see "Blocking by name").

`routes.update` downloads again, whatever their age, the region list of the effective region (when it is a country) and
every collection that `rules.direct`, `rules.vpn` and `rules.block` name, all at once and within 60 seconds in all. A list
that fails does not stop the others: it keeps its old copy in use and its error (below). A call made while another runs
waits for it and downloads nothing. The call does not wait for the downloads: the answer is the `routes.get` object as it
is, and the `routes` event fires when they end, as after any list refresh. `routes.lists` downloads nothing: `lists` has one row per list in use, `region:<cc>` for the region list of the
last `routes` state (`entries` is its number of IPv4 prefixes) and the collection ids as in the rules (`geosite:<name>`,
`list:<url>`; `entries` is the number of domains). `updated_unix` is the time of the last good download (the cached file's
time; `0` when there is none). `error` is the code of the last failed download, empty when the last one worked:
`fetch_failed` (no answer, or not `200`, or too large), `bad_list` (an answer that is not a valid list; also a region list with a prefix shorter than /8, and a daily
refresh whose list is under half or over three times the size of the copy in use: that copy stays, and `routes.update`,
which the person asks for, takes the list as it is) or
`write_failed`; it never holds a URL or server text. `unique` is the number of distinct domains over all the collections
together (the region list is not counted) and `duplicates` is the sum of their `entries` minus `unique`.

`suggest` is the "Doesn't open?" part of the same object: `{"vpn": [{"site": "example.com", "count": 3}], "direct": [...]}`.
`vpn` lists sites that failed on the direct path and could go through the VPN; `direct` lists sites that failed
through the VPN and could go direct. Both are arrays (empty, never `null`), at most 10 sites each, most failures first,
and always empty in `all`. `site` is the registrable domain (public-suffix list), lower case. A failure is a TCP flow to
port 443 with a TLS server name that (a) could not be dialed on its exit (not because the app closed), (b) was closed
or reset by the site before one byte came back, or (c) got nothing back for 10 seconds (the flow is left alone). A flow
that gets a byte is a success: it clears that site's failures on that exit. A failure counts only if the same exit
answered another flow within the 60 seconds before it or the 15 seconds after it, so a dead network or a dead VPN
produces nothing. A site is offered with 3 or more counted failures in 24 hours and no success on that exit since the
first of them. It is not offered when `rules.direct.sites` or `rules.vpn.sites` already lists it (or a name under or
above it), or when a list of the side it would move to already matches it; a collection on the other side may be
overridden. Adding the site with `routes.set` therefore removes it from `suggest`. `routes.dismiss` forgets the site and
keeps it out of that list until the service stops; an invalid `route` or `site` returns `bad_params`. At most 200 sites
are tracked (the oldest are dropped). The `routes` event also fires when `suggest` changes, at most once every 5
seconds.

Privacy: the names of failed sites live only in the service's memory, in one small structure. They are never logged,
never written to disk and never put into errors or the log; they leave only in `suggest`, to a trusted caller, and are
gone when the service stops. Successful flows keep one time stamp per exit and no name. To read the TLS name, port 443
flows are read first (as for port 80) in `smart` and `selected` even without site rules.

In `all`, all public destinations use the VPN. In `smart`, a public destination uses the direct path when its site
matches `rules.direct` or its address is in the selected region; other destinations use the VPN. In `selected`, a
public destination uses the VPN only when its site matches `rules.vpn`; all other destinations use the direct path.
An unknown site is decided by address alone: smart uses the region list, while selected uses the direct path. DNS
to port 53 uses the VPN, except the questions of regional DNS below. Private, loopback, link-local, multicast, and
unspecified destinations always use the VPN. Existing flows keep their chosen path; rule updates and list refreshes
affect new flows immediately.

### Debug logs

A managed subscription carries `"debug": {"intake": true, "unasked": true, "request": {"id": "dbr_…", "level": "info", "note": "…", "expires_unix": 0}}`
in `subs.list` and the `subs` event. `intake` says the panel takes debug logs; `unasked` that the person may send on
their own (always present, false without `intake`); `request` is support's open request (`level` is `info` or `debug`,
`note` at most 300 characters) and is left out when there is none or it has expired. The whole `debug` key is left out
for a subscription that is not managed.

`debug.preview` builds the bundle and returns it, line for line, before anything leaves the machine. The window for a
request names the parts and opens the lines on demand; once they are open, only lines that were on the screen are sent. `parts`: `system`
(one line: version, Windows build, architecture, route mode, session state, protocol), `checks` (the last finished
network check: one line per verdict and per server path, with the panel's path id, never a host), `log` (the log ring,
last 24 hours). A `note` adds one line, or several in order when it is long. Every text goes through a second scrub
(addresses, links, e-mail addresses, `\Users\<name>` paths, MAC addresses and long tokens become `[removed]`) and the panel's limits are kept (a line 8 KiB,
a message 1 KiB, 16 allowed `kv` keys of 160 characters, 20000 lines, 1 MiB gzipped; the oldest log lines go first).
`request`, when given, must be the open request of that subscription (`no_request`), and the bundle then answers it.
The service keeps only the latest preview (the gzip bytes, the subscription and the request) for 10 minutes.
Errors: `bad_params` (also an unknown part or no line at all), `not_found` (no such subscription), `debug_off` (the
subscription has no intake), `no_request`, `too_large`.

`debug.send` sends exactly the stored bytes and drops them after a success. The result is never an RPC error: `code`
is the panel's (`too_many_requests`, `device_removed`, `device_blocked`, `link_changed`, `cross_origin`, `debug_off`,
`too_large`, `no_request`, `user_inactive`, `app_disabled`, `debug_full`, `retry`, `bad_request`, …) or `offline`,
`decoy` (the panel answered like a normal page), `no_device` (the subscription is not enrolled), `expired` (no such preview, or it is older than 10 minutes). `retry_s`
is the panel's `Retry-After`, 0 when it sent none. After a success the service syncs the subscription, so the request
goes away. `debug.decline` tells the panel the person will not answer a request; a request that is not the open one
gives `{"ok": false, "code": "no_request"}` without a call.

### Block reports

A managed subscription carries three more keys in `subs.list`, the `subs` event and the answers that return a
Subscription:

- `"probe": {"intake": true, "v": 1}`: what the panel's sync says. `intake` is whether the panel's owner takes block
  reports, `v` the newest report version it reads. The key is left out when the panel did not say (a subscription that is
  not managed, an old panel). The ASN the panel gives the device is not shown anywhere; only a report uses it.
- `"report": false`: the person's own switch, **off by default** and stored per subscription. It only decides whether a
  finished network check, and what Auto learns, is sent by itself. It is kept when the panel stops taking reports (then `probe.intake` is false
  and the switch cannot be turned on).
- `"report_last": {"at_unix": 0, "accepted": 0, "error": ""}`: how the latest send of this subscription ended; kept in
  memory only (gone when the service restarts), left out before the first send. `error` is empty on success, else the code
  of `report.send` below; `accepted` is how many servers the panel kept (it drops a server whose host and port are not in
  the person's subscription, so it can be less than `servers` of the preview).

`report.set` turns the switch. `on: true` needs `probe.intake` true and `probe.v` at least 1. Errors: `bad_params`,
`unknown_subscription`, `probe_off` (the panel does not take reports). `on: false` always works. A `subs` event follows.

`report.preview` builds the report from the last finished network check (`diag.get`) of that subscription and returns
the body as it would be posted, so the window can show it. `servers` is `len(body.servers)`; it may be 0 (nothing in
the check can be told honestly; `report.send` then refuses with `no_servers`). The preview does not need the switch or
the panel's intake. Errors: `bad_params`, `unknown_subscription`, `no_check` (no finished check of this subscription,
or it is older than 24 hours).

`report.send` posts that same report now, whatever the switch says: it is the person's own act. The result is not an RPC
error: `ok: true` and `accepted`, or `ok: false` with a `code` and `retry_s`, the seconds until a send may start again
(0 when nothing is held). `code` is the panel's (`probe_off`, `cross_origin`, `user_inactive`, `too_large`,
`unsupported_media_type`, `bad_request`, `too_many_requests`, `retry` for a 429 or 503 without a body, …) or the
service's: `offline`, `fetch_failed`, `decoy` (the panel answered like a normal page), `probe_off` (the panel does
not take reports, no request is made), `no_servers`, `too_soon` (see below), `no_link`. RPC errors, before anything is
built: `bad_params`, `unknown_subscription`, `no_check`. A `403 probe_off` also sets `probe.intake` to false until the next sync (a
`subs` event follows); the switch keeps its value.

The same send runs by itself when a network check ends in `done`, for a subscription whose `report` is true and
`probe.intake` is true. At most one send per subscription in 10 minutes (`too_soon`, the check's result is not kept
for later), and none before a `Retry-After` of the panel has passed. A request that never reached the panel (`offline`,
`fetch_failed`) does not start the wait. The request uses the same HTTP client as the sync, with a 15 second timeout.

With the same switch on, the service also sends, about once an hour and only while the tunnel is up on a path Auto picked,
what Auto's memory of the current network holds (a path that carried nothing, a path that answered): each finding once,
without the person's action; the outcome shows in `report_last` like any send. See `client-api.md`,
"probe: v1", "What Auto sends".

The service log gets only a fact and a code (`block report sent: accepted N`, `block report failed: <code>`): never
the link, the token, a host or port, the ASN or the body. See `client-api.md`, "probe: v1", for what the body holds.

### Regional DNS

In `smart` and `selected` the forwarder reads every UDP DNS question (port 53) once: one question, class IN, type A,
AAAA or HTTPS, no answer records, a name of letters, digits and hyphens. Any other packet (other types, TCP, a name with
`_`, junk) travels as before. A question whose name *goes direct* is sent outside the tunnel to the panel's resolver or
to the one of the user's own network instead of the address the app asked, so that a site of the user's own region gets
an address chosen for the user's own network and not for the VPN's exit country. The answer returns to the app on the
same flow, as if from the address it asked, and is remembered like any other answer (the names learned from DNS for QUIC
and other ports).

A name goes direct when: in `smart`, it matches `rules.direct`, or the effective region has its own top-level domains
and the name is under one; in `selected`, it does not match `rules.vpn`. Block wins over both (below). The
decision is the same code that routes flows (`rules` by name), with no address.

Regions and their top-level domains: `ru` (`ru`, `su`, `рф`, `москва`, `дети`), `by` (`by`, `бел`), `cn` (`cn`, `中国`),
`ir` (`ir`), `tr` (`tr`). A resolver given by the panel for the name or for the region is asked first. Without one,
`ru`, `by` and `cn` ask the DNS resolver of the network the computer is in: the first IPv4 one of the network's adapter
that is not on this computer (at `127.0.0.1` or at an address of an adapter). It is read again after every change of
routes or interfaces, and at the latest 2 seconds after the last reading. No public resolver is built in. When there is
nobody to ask (`none`, an unknown region, `ir`, `tr`, `auto` not yet detected, a `selected` mode whose `route_region` is
`auto` and not detected, a network with no such resolver), and with `all`, the question goes through the VPN. In
`selected` the region is the configured `route_region` (or the detected one), used only to pick the resolver.

If the resolver does not answer within 2 seconds, the same question is sent through the VPN, so the app never loses DNS
to a resolver that is blocked on this network; after one such silence, or a failed send, direct resolvers rest for 30
seconds and every question goes through the VPN. The network's own resolver may block names or not know them: when it
answers with an address no public site has (`0.0.0.0`, loopback, private), with "no such name" or with a failure, the
question goes through the VPN at once, and the app sees only that answer. An address of a page of the provider's cannot
be told from a true one. An answer of the panel's resolver is taken as it is, also when the network has the same one. An
answer counts only with the same id and the same question; a late answer after the fallback is dropped. A socket that
has asked one resolver never asks another: after a change of the network its questions go through the VPN. The kill
switch limits DNS to the tunnel's resolvers for other programs; the service's own sockets are exempt in every kill
switch mode, and in a console run there is no firewall.

Privacy: questions and names are not logged, not stored and not put into errors.

### Blocking by name

`rules.block` (a selection like the other two, saved in `routes.json`; an older file without it loads as empty)
lists names to block, ads for instance. In `smart` and `selected` a DNS question handled as above whose name
matches (the name or a subdomain, as for the other lists) is answered by the service itself with the unspecified address (`0.0.0.0` for A, `::` for AAAA, TTL 60 s; no data for
HTTPS) and goes nowhere, whether or not the name would go direct. It is not `NXDOMAIN`: Windows then walks its suffix
search list over every adapter and the app waits for seconds. A name that goes direct gets no AAAA answer (no data)
when the machine has no IPv6 route beside the tunnel, and a direct decision for an IPv6 address then falls to the VPN:
the app would otherwise connect to an address the flow cannot reach, and would not fall back to IPv4.
A TCP flow to port 80 or 443 whose sniffed name matches is closed without a dial. Block wins over `direct` and `vpn`.
So is a QUIC flow to port 443 (below): the program gets an ICMP unreachable and goes on over TCP, which is closed as well. Flows that never show a name (other ports) are not blocked by name. In `all` there is no forwarder:
block does nothing (`block_active` is `false`).

### Rules by program

`rules.direct.apps` and `rules.vpn.apps` name programs by the full path of their exe. In `smart`, the connections of a
program in `rules.direct.apps` go direct, outside the VPN. In `selected`, a connection goes through the VPN when its
site matches `rules.vpn` **or** its program is in `rules.vpn.apps`; everything else goes direct. `smart` reads only
`direct.apps` and `selected` only `vpn.apps` (the other list is kept and used when the mode changes). Rules apply to
new connections at once; connections already open keep their path.

A rule outlives an update that moves the program to a new folder: the version is left out of the comparison in the folder
`app-<version>` that holds the exe (`...\discord\app-1.0.9200\discord.exe`) and in the package folder of a Store app
(`c:\program files\windowsapps\<name>_<version>_<architecture>_<resource>_<publisher>`). All the rest of the path must be the same.
So a rule for `c:\tools\app-1.0\client.exe` holds for `c:\tools\app-2.0\client.exe` too, even if these are two programs: by
the path they cannot be told from an update, and asking for the updater's files next to them would break the rule during one.
The stored path stays as it was given; of two versions of one program in a selection the first is kept,
and `vpn` takes the path that `direct` has. In a `routes.json` from an older version the two lists may name different versions;
the program is then dropped from `direct`, whose path may be the stale one, so that it does not leave the VPN by itself.
It stays where `direct` names every version that `vpn` does: those went direct before too, by the person's choice.

A path is checked when it comes in (`routes.set`, and `routes.json` on load): an absolute Windows path on a drive letter
(`C:\dir\app.exe`, `/` is taken for `\`), ending in `.exe`, at most 512 bytes, no control characters, none of
`<>"|?*`, no `:` after the drive, no empty, `.` or `..` parts and no part that ends in a space (a directory also not
in a dot). It is stored in lower case with backslashes, without duplicates, sorted; at most 200 per selection. UNC
paths, `\\?\` paths and relative paths are refused with `bad_params`, and so is a non-empty `rules.block.apps`.
A `routes.json` from an older version without `apps` loads with empty lists. An entry of `routes.json` that this version
cannot use is left out, the others stay; a file that is not JSON gives no rules. Either way it is copied to `routes.bad`
before it is written over, and `damaged.get` tells of it. A section that this version does not know is not kept. A file
that is there and cannot be read is not written over: the service does not start.

A program's rule is stronger than the rules for sites and addresses in its own direction, and nothing else. These
stay as they are: `rules.block` (a flow to port 80 or 443 of a listed program is still read for its name and closed when
the name is blocked), port 53 (DNS goes as for every program: through the VPN, or to the regional resolver, by the
rules of the name), private, loopback, link-local and multicast destinations (always the VPN), a public IPv6 destination
when the machine has no IPv6 beside the tunnel (the VPN, or refused when it has none either), and the address of the
tunnel check (always through the VPN). A flow decided by its program is not counted for the "Doesn't open?" suggestions.

In `selected`, while some program is in `rules.vpn.apps`, the DNS questions of names that are not on the VPN list go
through the VPN too, not to the regional resolver: the question is asked by the system's DNS service, so the program
that causes it is not visible, and a question sent in the clear could give away the program's. The cost is that the DNS
of names that go direct passes through the VPN; `rules.block` still answers a blocked name at once.

The owner of a flow is found from the local port of the program's socket (the IP Helper owner tables for TCP and UDP,
the process id, then its image path). It costs nothing while no program is named for the current mode: nothing is
looked up. Otherwise a table is read at most once per 50 ms for all waiting connections, and the owner of a port is
kept for 5 seconds. A new connection of a program may wait for one table read (about a millisecond, plus up to 50 ms
when the program opened several at once). If the owner cannot be found (the process is gone, a system process closed to
the service, a connection of another machine routed through this one) the flow is decided as if it had no program. Paths
of programs are never logged.

Where it does not apply: in `all`, where the forwarder takes no decisions and everything uses the VPN (the lists are
kept for when the mode changes); with AmneziaWG in `all` and no IPv6 address the tunnel does not even pass through the
forwarder. A program's own DNS questions (port 53) are decided like anyone's.

`apps.list` gives the window the programs to choose from, at most 300: those running in any user's session, not only the caller's (not the
services of session 0, not the Windows directory, not the client's own folder) and, even when they are not running,
the ones already named in `rules.direct.apps` and `rules.vpn.apps` (`running: false`). Each `path` is lower case in the
form the rules store; when an update has moved a chosen program, `path` stays the one in the rules and `file` is the exe that is
there now. Several versions that run at once are one row. `name` is the file description of the exe, or the file name without the extension. Running
programs come first, then by name; past 300 the unchosen ones are dropped first. A scan is reused for 2 seconds. The
answer is not logged. Programs that are installed but not running are not listed: the window adds one by its path in
`routes.set`.

### What is going on now

`flows.now` answers which programs have connections open and which way those go. One entry per program; `path` is its
full path in lower case, `name` as in `apps.list`. `path` and `name` `""` stand for every connection whose program is not
known (the process is gone, a process closed to the service, a TCP connection of another machine routed through this one):
they are one entry, the last one. `vpn`, `direct` and `bypass` are the connections open now that way, TCP and UDP. DNS
(port 53) is not counted; destination addresses and site names are never given. A program with no open connection is not
in the answer. The entries go by the number of connections, then by name; at most 100, of which the unknown one is never
the one left out. Nothing is written to disk or to the log, and nothing is worked out until somebody asks: the window asks
every 2 seconds while the list is open and in sight.

`source` says what was counted, by what protects the internet now:

| `source` | When | What is counted |
|---|---|---|
| `tunnel` | There is a tunnel, of the VPN or the bypass: also while it is being checked, and after it is lost until it is taken down | the connections of the tunnel |
| `system` | No tunnel and the internet is open: the VPN is off or has failed, a pause, a sign-in to a network, an attempt to connect with no kill switch | Windows' table of TCP connections, all in `direct` |
| `none` | The kill switch keeps the internet closed and there is no tunnel (yet) | nothing, `apps` is empty |

In `tunnel` the service counts the flows its forwarder has open. A TCP flow counts from when its way out is open until
both directions have ended (a connection that one side has closed may stay a while longer, as it does on the wire); a UDP
flow until its program closes the socket, or until it has been silent for its idle time (2 minutes). Whether the socket is
still open is seen by its port in Windows' table: a UDP flow whose port nobody has is left out, one of another machine
too; if another program has taken the port within those 2 minutes, the flow is counted as its own; if the table cannot be
read, the flow is of an unknown program. The ways:

- `vpn`: through the server, the fallback to it from the bypass ladder included.
- `direct`: beside the tunnel. In the bypass mode, which has no server, everything that the ladder did not open.
- `bypass`: a TCP flow that was opened direct through the bypass ladder. The ladder works on TCP only: a UDP flow is never
  `bypass`, and the QUIC that the bypass refuses is no connection.

A UDP flow here is one source port to one destination: a program that talks to many peers from one socket is counted once
for each. What Windows sends to the whole network (multicast and 255.255.255.255) is not counted.

In `system`, and for native AmneziaWG below, a connection is an `ESTABLISHED` one to a public address (not private,
loopback, link-local or multicast), the service's own left out. UDP is not counted there: Windows' table of UDP sockets
has no remote address.

AmneziaWG in `all` runs directly on the adapter, without the forwarder, when the profile has no IPv6 address and neither
blocks ads or Max nor marks the path as without IPv6. `source` is `tunnel` then, the connections are counted by Windows' TCP
table as in `system`, but in `vpn`, and only those made from the adapter's own address: one that was open before the
tunnel came up is not counted. UDP is not counted.

Not counted: connections made before the tunnel came up (they stay on the network they were made on); connections of the local network (they do not go through the adapter, and from Windows' table only public
addresses are taken), and what goes through the service's local proxy (the program's connection is to this machine or
comes from another one, and the connection that leaves is the service's own).

### Where a site goes

`routes.check {"site": "example.com"}` answers what the forwarder would do with that name now, by the same code
as a flow (no lookup, no network): `route` is `direct`, `vpn` or `block`; `by` is `mode` (the `all` mode; always
`vpn`; except a name the panel blocks, see below), `site` (an entry of the matching selection, named in `rule`),
`collection` (the collection id in `rule`; for a name of the panel's ad list with `block_ads` it is
`geosite:category-ads-all`, `route` is `block` in every mode, and the list counts once it has loaded; a name of Max with `block_max` is `site` with `max.ru` or `oneme.ru`),
`region` (the name is under the effective region's own top-level domain; `rule` is empty) or `default`; `dns` says
where the question goes: `direct` when `route` is `direct` and a regional or panel resolver is known, otherwise `vpn` (a
blocked name's question is answered by the service and reported as `vpn`). In `smart`, `vpn` with `default`
means that no rule names the site: the address of the flow still decides, so it may go direct. A name under a
region's top-level domain is `direct` by `region` here because its question goes direct; the flow itself still follows
the address list. `selected` reports `direct` with `default` for names that match no `rules.vpn`. A bad name is `bad_params`.
The answer is not logged.

### The panel's DNS

For a managed subscription each `sync` carries a `dns` object (`docs/client-api.md`). The service keeps, with the
subscription, the plain resolvers only: from `dns.servers` the entries with transport `plain` (the `address` when it is
an IP, or an IP with port 53, else the entry's `ips`), at most two, and, when `split_direct` is true, for every entry of
`dns.split` what it names and its plain resolvers (at most two): the country codes of `geo`, the `geosite:<name>`
entries of `geo` (lower-case letters, digits, `-`, and `!` or `@` after the first character, up to 48; at most 16 per
entry) and the `suffixes` (lower-case ASCII labels, no leading dot, up to 253 characters, at most 256 per entry). At most
64 entries are kept, and anything malformed is dropped without a word; an entry with no plain resolver, or naming
nothing usable, is dropped. DoT and DoH entries and other ports are skipped there. From `dns.servers` the first DoH entry
(its own `transport`, else `dns.transport`) is kept as well: an `https` URL of up to 255 characters with no credentials or
fragment, a host of DNS characters or an IP, an optional port, and its `ips` (at most 4 valid ones). `dns.ipv4_only` true makes the profiles of
the subscription carry no IPv6, as a path whose `ipv6_egress` is false does. `dns.block_ads` true is kept as well: the
names of `geosite:category-ads-all` are blocked before any other rule, in every route mode (in `all` through their DNS
questions only; see `docs/client-api.md`), and so is `dns.block_max` for the names of Max. A sync without `dns`, or with a status
other than `active`, clears all of it. None of it is part of the `Subscription` object.
The tunnel's DNS is the first that exists of: the user's `dns` setting, the profile's own servers (AmneziaWG), the panel's
`dns.servers`, `1.1.1.1` and `1.0.0.1`. The panel does not decide which names go direct (the route rules and the region
do); it says where a direct name's question goes: the resolver of the first entry, in the panel's order, that has a
suffix the name equals or ends in (`.` + suffix) or a `geosite:` list that contains the name; else the one of an entry
whose `geo` contains the effective region; else, in `ru`, `by` and `cn`, the network's own resolver ("Regional DNS").
The questions that go through the VPN (the adapter
and the firewall keep the plain address above) are sent to the kept DoH resolver instead when the user's `dns` setting is
empty and the profile is not AmneziaWG: a `POST` of the same message as `application/dns-message` over TLS through the
VPN (certificate checked against the host of the URL; the addresses are the kept `ips`, else the host if it is an IP,
else its name is asked once of the tunnel's DNS over TCP through the VPN, and when that fails DoH stays off until the
next start). The answer must be a 200 of that type, up to 64 KiB, within 3 s; otherwise the question goes through the
VPN as before and DoH rests for 30 s; after silence on a connection from before the question the next one goes over a new connection. Nothing of it (name, URL, host, address) is logged. `routes.check` reports `dns` as `direct` for a
name that has such a resolver. A `geosite:` list the panel names is loaded like a collection of the rules (from the
cache, downloaded when stale) when the tunnel starts and when the routes are read, and matched from memory only: a name is matched against a list once it
has loaded. These lists are not in `routes.lists`. All of it is read when the tunnel starts; a `sync` that changes it makes a tunnel of that subscription start again.

The `bypass` selection names the sites and services that get a bypass strategy at once; it takes no programs, and
rules saved before it existed read as an empty one. A name in it is read after every other rule: `block`, `direct`
(an exception: never a strategy) and `vpn` win. `routes.check` answers `bypass`: `always` (in the selection), `auto`
(a strategy after a plain attempt failed) or `never` (the route is not direct, the name is an exception, or the bypass
is not in force). While the bypass is in force, `smart` sends a name of the selection direct too (`by` and `rule` then
name the selection's entry; `vpn` still wins). The bypass of `vpn` (`bypass_direct`) is not in force yet, so the answer is `never` there for now. With `mode` `bypass`,
`routes.check` answers for that mode, whatever the route settings say: `route` is `direct` (`block` for a name of the
block list), `dns` is `direct` (`vpn` for a blocked name, which the service answers itself, as in the other modes), the rules read as in `smart`, and `by` is `mode` for a name no rule names.

Each selection accepts at most 200 collections and 500 sites. A collection is `geosite:<name>` (lower-case letters,
digits, `!`, `@`, and `-`, up to 48 characters) or `list:<https URL>` (up to 512 URL characters, HTTPS only, no
credentials). `service:<id>` (lower-case letters, digits, `-` and `_`, up to 32 characters) is a
service of the bypass catalogue: its domains come from the catalogue, nothing is downloaded, and it is not available
while the catalogue does not know the id. GeoSite collections are fetched from MetaCubeX with a jsDelivr fallback. Lists are limited to 8 MiB,
fetched with a 20-second timeout, cached in `<data directory>\geo\` for 24 hours, and refreshed in the
background; a valid stale cache remains usable while refreshing. A site is a hostname whose labels contain letters,
digits, or hyphens. An HTTPS URL such as `https://Example.com/x` is accepted and stored as `example.com`. Sites
are lower-cased, a trailing dot is removed, and matching includes subdomains. IDNs may be entered as UTF-8 or
punycode (`пример.рф` or `xn--e1afmkfd.xn--p1ai`) and are stored as lower-case punycode (IDNA lookup rules), the form
names carry in DNS questions, SNI and `Host`; `routes.check`, `routes.dismiss` and downloaded site lists take either
form the same way. Answers give site names in UTF-8 (`пример.рф`), converted back from the stored punycode by the same
IDNA rules, so a name reads the same everywhere: the site lists of `routes.get` and the `routes` event, `suggest`, the
`rule` of `routes.check`, and `sites[].site` of `bypass.get` and the `bypass` event. A name IDNA cannot convert back is
given as stored. Either form sent back to `routes.set` is the same entry. A `routes.json` from an older version that
holds UTF-8 entries loads them as punycode (the file is rewritten at the next `routes.set` that changes the rules); an
entry IDNA refuses (for example a label mixing Latin and Hebrew) is dropped on load, and the rest of the file is kept.
Invalid route data and over-limit selections return `bad_params`.

Site list lines may be bare (`example.com`), dot-prefixed (`.example.com`), wildcard-prefixed
(`*.example.com`), or plus-wildcard-prefixed (`+.example.com`). All four forms include the name and its
subdomains; a bare TLD such as `.ua` matches that TLD and its subdomains. Blank lines, `#` and `//` comments, and
invalid lines are skipped. So is a large zone where anyone registers names (`com`, `net`, `org`, `xyz` and the like, though not every small one, in any of
the four forms): it would send a large part of the internet one way. The zones of a country, a city or a language (`.сайт`, `.онлайн`) are taken. A person's own entry may be an open zone too. A list with
no valid domain is refused.

For TCP to ports 80 and 443, the forwarder reads at most 4 KiB for up to 300 ms when site rules are configured (port 443 also in `smart` and `selected` without them, for `suggest`). It
uses an HTTP `Host` header or TLS ClientHello SNI, then replays the bytes to the chosen exit. Other TCP ports and UDP
use names learned from A answers to UDP DNS responses passing through the forwarder; names are retained
for the answer TTL clamped to 60 seconds through 1 hour, in a cache capped at 50,000 addresses. Encrypted DNS is
not visible here, and ECH can hide the actual TLS server name.

For QUIC (versions 1 and 2, UDP port 443) the forwarder reads the name in the ClientHello of the first packets when site rules are
configured: at most 8 datagrams for up to 300 ms; they then go on unchanged. At most 128 flows wait for the rest of a hello at once. What does not begin
like a QUIC connection goes on after its first datagram. Both the name read and the names learned from DNS count: in
`selected` one of them on the list is enough for the VPN, in `smart` the direct way needs both to allow it. A program's
rule still wins over both, except over a block. A site for the VPN is closed over IPv6 when the VPN carries none.
The names of a connection are kept in memory for 10 minutes after its flow ends (at most 1024 connections, also when the
VPN connects again), because a program goes on after a silence with packets that carry no name; the rules of that moment
decide. Without a name (a connection begun before the VPN, a hello that did not come in time or found 128 others waiting, ECH
together with encrypted DNS, a program that moved the connection to another port, one that began in a version not known here)
the flow goes by its address, in `selected` direct. The name is read once for a flow: a second connection from the same port to the same address,
while the first goes on, takes the first one's way.
The name is what the program says, as over TCP: one that forges its packets to hide a site is not caught.
With the bypass active, TCP ports 2053, 2083, 2087, 2096 and 8443 are also read for TLS names when a DNS name for the address is handled by the bypass, with the same 300 ms limit. Such a server-first connection waits for that limit before the server is dialed; non-TLS bytes are replayed. Site names, DNS questions, and destination addresses are never logged.

`status.route` is `all`, `smart:<cc>` when a smart region list is available, `smart` when it is not, `selected`, or
`bypass` (`mode` is `bypass`: no server, `server` and `protocol` are empty). Changing `mode` starts a new attempt.
`route` is `bypass` in `error` too when it was the bypass that did not start; otherwise it is set only while connected. `error`
then says why, as for a VPN: `offline`, `tunnel_failed` or another code. Once there is a network again, `offline` is taken off such a
status: it stays `error` with `route` `bypass` and an empty `error`, and the service starts nothing by itself. That failure is
over, and not told any more, once `mode` is `vpn` with the kill switch `always`: the status is then `blocked` with `kill_switch`,
or `off` with `cannot_close` where the network could not be closed. While the
service goes on trying by itself the status is `reconnecting`: after its own start, after a bypass that worked, and when `mode`
became `bypass` while a VPN was on or reconnecting.
Changing route rules or refreshing a list does not reconnect. An AmneziaWG session reconnects with the network held
only when switching between its native path in `all` and its forwarder path in `smart` or `selected`.

Events: `status` (a Status, on every change), `traffic` (`{"rx_bps": 0, "tx_bps": 0, "rtt_ms": 0}`, once a second while
connected), `log` (`{"t_unix_ms": 0, "level": "info", "msg": "…"}`), `subs` (`{"subs": [Subscription…]}`)
after subscription data changes, `settings` (a Settings object) after settings change, and `routes` (the same object
as `routes.get`) after any route state changes, and `bypass` (a BypassState without the catalogue, at most twice a second, see "Bypass state"). Subscribe to `subs`, `settings`, `routes` or `bypass` to receive those updates.

`subs.link` returns the link of a `url` subscription, so the window can open its page or copy the link. The link holds the
subscription token: the service never logs it, and the other kinds (pasted server links, AmneziaWG configs) answer
`no_link`. `servers.ping` makes one handshake to each server outside the tunnel, at most 8 at a time, and gives the round
trip in whole milliseconds (at least 1). A server that does not answer within 3 seconds, or is not in the subscription,
is left out of `rtt`; the whole call stops after 20 seconds. An unknown `sub` answers `unknown_subscription`.

Subscription errors use `bad_link`, `insecure_link`, `no_servers`, `unsupported_format`, `refused`, `offline`,
`fetch_failed`, `server_error`, `service_error`, `unknown_subscription`, and `no_link` (`subs.link` only); `subs.add` can also answer with
the enrol codes below (a link that moves a subscription to a rotated link). `too_many_requests` is never a subscription's
`error`: a `429` from the panel's sync or enrol is `server_error` (that of a sync moves the next one by its `Retry-After`), and the code
itself comes only from `debug.send` and `report.send`. `no_servers` carries two more optional fields in the RPC error,
so that the window can say what the link holds instead of calling it a bad link: `unsupported` (how many links or proxies
were left out) and `unsupported_kinds` (kind -> count, the same as `Subscription.unsupported_kinds`; see there). The
other errors have neither. `offline` is said only when the PC has no network: a server that refuses, breaks the connection or
whose name is not found is `fetch_failed`, and so is a `200` that a sync cannot read (a page of the network, say). `server_error` is an answer with any
other status that says nothing of the link (`401`, `403`, `404` and `410` of a link that is not managed are `bad_link`) or of the device. `insecure_link` (an `http://` link) and `unsupported_format` (a JSON body, or a profile with
no `proxies` list) have no more fields: the code says it. Managed subscriptions add the codes below. `connect` returns `no_subscription` if the selected subscription or
server is no longer present. Removing a subscription does not stop an active tunnel; a later reconnect or connect
must select a server that still exists.

A `url` subscription that is not managed and gets `bad_link` keeps its servers. Once its ordinary interval has passed, the
service asks again 30 minutes after such an answer, then after 1, 2, 4, 8 and 16 hours, and once a day from then on.
Everything that the service or the window asks by itself keeps this wait: after a refused key, when no server answers,
and `subs.refresh` with `auto`, which answers the stored error at once.
`subs.refresh` without `auto` asks at once, and so does a person's connect (unless the link was refreshed, or asked by a connect, in the last 5
minutes; when Auto chooses among all the subscriptions, each dead link is asked, for 3 seconds together, shared between them); neither makes the wait longer. Any other answer of the link ends this. When the panel had stopped the subscription before
its link went dead, the stop stays, and the link is asked once a day, whichever of the service's own requests comes first.
No answer (`offline`, `fetch_failed`, `server_error`, `service_error`) neither
begins nor ends it: the RPC error says it, and `error` stays `bad_link`. In the same way a subscription that the panel has
stopped (the table below) stays stopped, with its code in `error`, when a refresh by hand gets no answer.

The service stores subscriptions in `<data directory>\subscriptions.bin`. On Windows the JSON state is protected
with DPAPI for the service account, and the data directory has a protected ACL granting access only to SYSTEM and
Administrators. `subscriptions-spare.bin` beside it is the same bytes under the same protection, made anew after every
successful read or write of the first. When a subscription is removed the spare is first renamed to
`subscriptions-spare.bin.old`, which is never read, then the first file is written, then a new spare, and the old one is
deleted; when the first cannot be written the subscription stays and the spare gets its name back. A stop before the first
file is written leaves the subscription where it was, and after that no file brings it back. (In that moment there is no
spare for the others, and a start deletes the `.old`. If another program holds the `.old`, it stays until the next start or
removal, and a removal that failed cannot give the spare its name back.) A spare that cannot be written is deleted too. If another program
holds the spare so that it cannot be renamed, the subscription is removed all the same and the next write or start makes the
spare anew; only when the first file is damaged or lost before that does the old spare bring the subscription back.
When the first is missing or damaged, the
spare takes its place: the subscriptions, the installation's number and the device keys stay, so a panel does not count the PC
as one more device. A damaged file is kept as `subscriptions.bad` (the spare as `subscriptions-spare.bad`), and the store
starts empty only when both are missing or damaged; `damaged.get` then says so, unless there was neither, as at the first start (see "Damaged files"). A file that is there
and cannot be read is not written over: the service does not start. On macOS both files are sealed with one key, so the spare does not help when the key is lost. URLs, server links, profile proxies and AWG configs are stored there; IPC subscription objects contain
no secrets. URL fetches send `User-Agent: mihomo/1.19.33 Mistgate/0.0.1 (Windows)` (`(macOS)` on a Mac) with `x-hwid` and `x-device-os` so
panels that recognize Mihomo return their full client profile. A URL body may be the usual plain or base64 link list,
or a Mihomo YAML profile with a top-level `proxies` list. Only `proxies` is used; groups, rules and DNS are ignored
because Mistgate applies its own routing. Supported proxies are Hysteria2 and WireGuard with or without
`amnezia-wg-option`, and `vless` (below); other types are counted as unsupported. A panel's client API
(`docs/client-api.md`) hands VLESS out too, and a path with a transport, security or flow the client does not know is
counted as unsupported like any other unknown protocol.

A server of a panel's client API also carries its place in the panel's structure: `node` (the paths of one node share
it), `country` (code), `city`, `via` (`direct`, `relay` or `warp`), `ipv6`, `load` (`low`, `medium`, `high`, or absent) and, for AmneziaWG, `version`
(`2.0`, `3.1`). The window draws one row per node and
lists the node's paths as its protocols. Other subscriptions have only `id`, `name` and `protocol`; the window then
groups by the first part of the name, which is a guess.

The owner's own words and the rest of what `sync` says, all optional (absent on a subscription that is not managed and
on a panel that does not send them):

| Where | Field | Meaning |
|---|---|---|
| server | `label` | The owner's name of the path's profile (for example a protocol and transport), plain text, shortened |
| server | `node_label` | The owner's name of the node |
| server | `via_country` | Country code where a `relay` path enters, when it is not the node's own |
| server | `ipv6_egress` | `true` or `false`: whether IPv6 leaves through this path. Absent: the panel did not say. On `false` the engine treats the path as having no IPv6 at once (names get no IPv6 addresses, IPv6 destinations are turned away), without probing |
| server | `insecure` | `true` when a Hysteria2 link or proxy asks not to check the server's certificate (`insecure=1`, `skip-cert-verify`) and gives no pin: the server is accepted and the window marks its row. Absent otherwise. Set when the subscription is read, from 0.1.7 |
| server | `needs_ipv6` | `true` when the path's entry address (a relay's arm: the relay's) is an IPv6 literal and this device has no IPv6 outside the tunnel just now; absent otherwise. Auto passes such a path by, a `connect` to it ends at once with `no_ipv6`, and the window may dim its row. It is read afresh with every `subs.list` and `subs` event, never stored, and is not the `ipv6` flag of the panel |
| server | `purpose` | `whitelist`: a slow last-resort path for networks that pass only an allowlist of sites (the panel marks it). The service never chooses such a server by itself (not in `auto`, not as "the next server") and does not measure it for `rtt`; it is used when named in `connect`, or by `whitelist_auto`. Absent for every other server |
| subscription | `telegram` | Telegram proxies: `[{"node", "country", "city", "via", "via_country", "ipv6", "link"}]`. `link` opens in Telegram; it is a secret of the same kind as a server's credentials: for the trusted window only, never logged |
| subscription | `devices_used`, `devices_limit` | Devices of this person on the panel and the allowed number; both absent when the panel does not count |
| subscription | `debug` | `{"intake": bool, "unasked": bool, "request": {"id", "level", "note", "expires_unix"}}`: whether the panel takes debug logs, whether a send without a request is allowed, and the owner's open request. Absent: no intake (see "Debug logs") |

Subscriptions expose `notice` (empty when the panel sent no message), the panel's `Announce` response header decoded
from plain text or `base64:<value>`, or the text of a sync: at most 1000 characters, a longer one ends in `…`. It keeps the
owner's line ends (`\n`, at most one empty line in a row) and has no other control characters.
Experimental, Windows only: a `dnstunnel` path (a DNS tunnel for allowlisted networks, see `docs/client-api.md`) is a
`purpose: whitelist` server of protocol `dnstunnel`; it is never in `auto`, and the connection checks and `rtt` skip it.
A build without the engine reads the path and the sync's `dns_tunnel` resolver block and keeps them, but offers no such
server and counts it in `unsupported`. A connect to it: `resolve` takes the resolvers of the panel's list for this
network (`system` is the DNS of the physical interface) and asks nothing yet; `handshake` brings the session up and
may take 90 s (`step_unix` says since when); `tunnel` and `verify` are as for the other forwarder paths, with 20 s for
the check. The server never refuses, so every failure to get a session is `no_server_answers` (`offline` without a
default route), which also makes the service ask for the subscription again (`resync`); a credential or server key the
library cannot use is `tunnel_failed`. While connected: UDP flows are refused (a program that tried QUIC goes on over
TCP), the DNS questions that would go through the VPN are answered by the tunnel's server (the custom DNS and the
preset's DoH are not used on this path), and the health check has 10 s. The adapter gets no route around itself for
this path: there is no one server, and every socket to a resolver is bound to the physical interface, which the kill
switch lets through for the service alone. When the network changes (another interface, address or DNS servers) the
session is started again on the new network's resolvers and the connections through the old one end.
`tt://` links of TrustTunnel are read too (the binary form of its DEEP_LINK.md, versions up to 2, with or without the
`?`; protocol `trusttunnel`): the client connects over HTTP/2 only, whatever the link asks; `anti_dpi` and
`dns_upstreams` are not used; a link that needs a TLS client random (`client_random_prefix`,
`client_random_auth_key`) or carries only a subscription address is counted in `unsupported` (kinds
`trusttunnel (client random)`, `trusttunnel (subscription)`); `skip_verification` marks the server `insecure`.
`vless://` share links are read too (the v2rayN form), and `vless` proxies of a Mihomo profile: REALITY, TLS or no
outer encryption at all (`security=none`, as some providers give it: the network then sees that it is VLESS), over raw
(`type=tcp`), `xhttp`, `ws`, `httpupgrade` or `grpc`, with `sni`, `fp`, `pbk`, `sid`, `spx`, `flow` (Vision, on raw with
TLS or REALITY), `path`, `host`, `mode`, `alpn`, and from xhttp's `extra` the padding and the `xmux` (`maxConcurrency`,
`maxConnections`, `cMaxReuseTimes`, `hMaxRequestTimes`, `hMaxReusableSecs`: a number or `from-to`; `hKeepAlivePeriod` in
seconds; what the link does not give stays at the client's default, and an `xmux` the client cannot read is left out
without refusing the link). Of `extra` are also read the fields a server insists on: `headers`, `noGRPCHeader`,
`xPaddingObfsMode` with `xPaddingKey`, `xPaddingHeader`, `xPaddingPlacement` and `xPaddingMethod`, `uplinkHTTPMethod`,
`sessionIDPlacement` and `sessionIDKey` (also `sessionPlacement`, `sessionKey`), `seqPlacement`, `seqKey`,
`uplinkDataPlacement`, `uplinkDataKey`, `uplinkChunkSize`, `scMaxEachPostBytes`; a Mihomo proxy has them in `xhttp-opts`
under Mihomo's names, with `x-padding-bytes`. A place the client does not know refuses the link (`transport`);
headers that cannot be sent (also `Host`, `Connection`, `Upgrade`, `Transfer-Encoding`), such a method and a chunk size that
cannot be used are left out.
`downloadSettings` is not used: the download goes the way of the upload. gRPC takes `serviceName` (required, at most 128 printable
characters), `mode=gun|multi` (`gun` by default) and `authority` (the HTTP/2 `:authority`; `host` is taken when there is
no `authority`); in a Mihomo proxy it is `network: grpc` with `grpc-opts: {grpc-service-name}`. As in Xray, gRPC needs no
TLS, and REALITY carries only raw, xhttp and gRPC (not ws or httpupgrade). HTTP upgrade takes `path` and `host`; in a
Mihomo proxy it is `network: ws` with `ws-opts: {v2ray-http-upgrade: true}` (also read: `network: httpupgrade` with
`http-upgrade-opts` or `httpupgrade-opts`). Refused, and counted in `unsupported`: other transports (kcp, quic, h2 and the
like), VLESS's own `encryption`, a header disguise on raw, and a link or proxy that asks to accept any certificate
(`allowInsecure=1`, `skip-cert-verify`).

`unsupported_kinds` (a Subscription key) says what `unsupported` was made of: an object of kind to count whose counts add
up to `unsupported`, for example `{"trojan": 3, "ss": 2, "vless (transport)": 1, "vless (any certificate)": 1}`. A kind
is the scheme of a link or the `type` of a Mihomo proxy in lower case; a `vless` that failed is `vless (<reason>)`, the
reason being one of `transport`, `encryption`, `any certificate`, `flow`, `security`, `disguise` or `invalid` (anything
else: a malformed or unknown value). A kind is at most 40 characters of `a-z 0-9 space ( ) + . _ -`, there are at most 12
kinds, and whatever does not fit (a name that does not look like a kind, a thirteenth kind, servers past the list limit)
is counted in `other`. Nothing of a server is in it: no address, name, key, id or path. The key is left out when nothing
is unsupported, on a managed subscription (its servers come from `sync`), and on a subscription saved by an older build
until its next refresh; `subs.preview`, `subs.add`, `subs.refresh` and `subs.list` carry it like `unsupported`.
Port hopping is accepted from Hysteria2 `ports` of a profile, with or without `port`, and from the `mport` and
`host:ports` link forms. Ports are a list of ports and `from-to` ranges, separated by commas (in `ports` and `mport` also by `/`); in a link
`host:port,from-to` is the server's port and its range. `hop-interval` is in seconds; of `"15-30"` the shorter is taken, and less
than 5 counts as 5. If every profile proxy uses a refusal endpoint (`0.0.0.0`, `127.0.0.1`, `::`, or port
0/1), the refresh fails with `refused`, its first proxy name becomes `notice`, and existing servers are kept. A first
add also fails with `refused`; the RPC error message carries the notice.

**Managed subscriptions** (`docs/client-api.md`). Every URL fetch also sends `X-Mistgate-Caps`. When the plain answer
carries `Mistgate-Client-Api: 1`, `subs.add` and `subs.refresh` enrol this device (`POST <link>/client/enrol`, with a
device key the service makes and saves first) and take the servers from `sync`; the subscription then has
`managed: true` and refreshes only through `sync`, on the panel's interval (at least 10 minutes, plus up to 10%
random wait) and after `Retry-After`. While the panel gives no answer the service can use, it asks again after 10 minutes, then after
20, 40 and so on, up to that interval (a day at most); a subscription that is not managed waits the same way, up to the
interval of its link. The request goes out at the nearest turn of a 10-minute timer. A request that goes through, no
network at the time of a request, another network, and the VPN coming up or going down start the count anew.
`subs.refresh` and a connect do not wait for it. `subs.preview` never enrols. Servers are one per path; their `id` is the path's
id and their name is the city (else the country) plus ` · relay`, ` · warp` or ` · IPv6`. `subs.remove` of a managed
subscription calls `leave` first (5 s; whatever it answers, the subscription is removed). The hwid sent as `X-HWID` and
in `enrol` is per origin of the link once the origin has been enrolled; other origins keep the install id. Secrets
(device key, base URL, paths with their credentials) are kept only in the protected store; `Subscription` carries
`managed` and nothing else new.

When a sync changes the path of the tunnel in use (anything of the path but its name), or takes it away, the tunnel is
rebuilt as it is for a change of route mode: `reconnecting`, the network held, `auto` choosing a path again. A named
server that is gone ends in `error` (in `always`, `blocked`) with `no_subscription`, as a `connect` to it would. A sync that changes nothing of
the path (its data, the usage numbers, a new name) leaves the tunnel alone.

A managed subscription reports its state in `error`; `subs.refresh` also returns it as the RPC error, except
`inactive` and the enrol codes. What the window should say:

| `error` | `managed` | Servers | Automatic refresh | The window says |
|---|---|---|---|---|
| `offline`, `fetch_failed` | any | kept | goes on | Cannot reach the panel; the saved servers still work |
| `server_error` | any | kept | goes on | The panel's server answered with an error; the saved servers still work |
| `unsupported_format` | true | kept | goes on | This panel is newer than the app; update the app |
| `inactive` | true | none | goes on | The subscription is not active; `stopped` is the status (`disabled`, `expired`, `limited`), see below; `notice` is the owner's announcement, or the same status when there is none |
| `app_disabled` | true | none | goes on | The owner switched the app off for this person; the device stays, and the servers return by themselves when it is switched on |
| `link_changed` | true | kept | stopped | The panel's link has changed; add the new link (same panel) to keep this one |
| `device_blocked` | true | none | stopped, one request about every 6 hours and at a connect | This device is blocked by the owner; once unblocked it comes back by itself |
| `device_removed` | false | none | stopped | This device was removed; refresh to enrol again |
| `device_exists`, `device_limit` | false | the plain ones | stopped; a session that reaches no server and the window that comes to the front still ask for other paths | The panel did not accept this device (the code says why); refresh by hand to try again |
| `user_inactive`, `app_disabled`, `client_api_off`, `device_blocked` | false | the plain ones | stopped, one attempt a day | The panel did not accept this device, and the owner can undo it by switching the subscription or the app back on or unblocking the device; the service asks again 24 hours after each refusal, and a refresh by hand works at any time |

`stopped` (absent when empty) is why the panel gives the subscription no servers: `disabled`, `expired`, `limited`, or `app_disabled` of a
managed one. It stands with `inactive` and `app_disabled`, and stays when a later request brings nothing new of the
subscription, over a restart of the service too: `error` is then `offline`, `fetch_failed`, `server_error` or
`unsupported_format`, there are still no servers, and the window says both. Any other answer of the panel replaces it or takes it away.

After `device_removed` the subscription has `"removed": true` until the panel takes the device again, whatever `error` becomes
later. The service asks nothing for such a subscription by itself, since the panel makes the device anew at any request that
names it: only `subs.refresh` without `auto`, `subs.add` and `subs.preview` do, so a client must call them at a person's press alone, and not as
its window opens. A panel without the Client API takes the device by giving servers to such a press, and the mark goes. `device_exists`
to a key that was sent before means a removed device too: the panel had taken it, and the answer or the first sync was lost.

The last two rows are an enrol that the panel refused: the subscription stays in basic mode with the servers of the plain
answer. After `user_inactive`, `app_disabled`, `client_api_off` and `device_blocked` the ordinary schedule stays stopped, but one automatic
attempt is made 24 hours after the refusal; if the panel refuses again the next one is 24 hours after that, and when it
accepts the device the subscription is managed and on the usual schedule again (the attempt is kept in the service's
store only, `Subscription` does not show it). The other refusals wait for the person: asking again would change nothing,
or would use up a device slot. When the plain answer is a placeholder that cannot be read as servers (it would fail with
`no_servers`, `bad_link` or `unsupported_format`), `subs.add` and `subs.refresh` answer with the refusal's code instead,
and a refresh keeps it in `error` with the same stop; a first add saves nothing then. Any other enrol or first-sync failure also leaves basic mode with `fetch_failed`, `server_error` or `offline` in `error` (a stopped subscription, or one with a dead link, keeps its code when the plain answer is such a placeholder; `device_blocked` stays when it was there: the service asks again at the time of the block, or within 10 minutes when it was a connect that had the link answered but no time to enrol), and
is repeated with the same device key at the next refresh. Adding a link of the same panel while a subscription is in
`link_changed` moves that subscription to the new link (one subscription, not two). Adding a link that is already
managed refreshes it. `unreachable` in the contract is `offline`, `fetch_failed` or `server_error` here.

The `diag` event sends the full Diagnostic State after each state or progress change. The `speed` event sends the full
Speed State after each change and about every 500 ms while a measurement runs. Log events include `src` in the
same shape returned by `log.get`. `log.get` returns `{"entries": [...]}` with entries shaped as
`{"t_unix_ms": 0, "level": "info", "msg": "...", "src": "ipc"}`.
The log ring is in memory only and holds at most 500 entries. `src` is `ipc`, `session`, `engine`, `diag`, or `subs`.

### Bypass state

`bypass.get` and the event `bypass` carry what the window draws of the bypass (the mode `bypass`, see `status.route`).
`bypass.get` takes no params. `bypass.check` takes none either: it starts a check of the services that are on and of the
person's own sites, unless one is under way, and answers with the state in which `check.running` is `true` (it waits for the
run to take the request, two seconds at most, and not for the check; the window sees how it goes in the events). A call during
a check starts nothing and answers with the state. A request is not held to the 10 minutes of the automatic check
(below). `bypass.check` answers `bypass_off` when the bypass is not on, and `offline` when it is on and there is no network.

```json
{ "active": true,
  "set": {"seq": 3, "date_unix": 1796083200},
  "network": {"kind": "wifi", "known": true, "changed_unix": 0},
  "allowlist": false,
  "check": {"running": false, "first": false, "done": 3, "total": 3, "last_unix": 0},
  "services": [ {"id": "svc", "on": true,
                 "parts": [ {"id": "site",  "outcome": "bypass", "strategy": 6, "at_unix": 0, "checking": false},
                            {"id": "quic",  "outcome": "quic_off"},
                            {"id": "voice", "outcome": "unsupported"} ] } ],
  "sites": [ {"site": "example.com", "outcome": "self", "strategy": 1, "at_unix": 0, "checking": false} ],
  "catalog": { "seq": 3, "date_unix": 1796083200, "categories": ["popular"], "services": [ … ] } }
```

- `active` is `true` while the service runs the bypass. When it is `false` no part or site that a check can reach has a
  result (`unchecked`), and `network` and `check` are empty; `quic_off` and `unsupported` are facts of the set and stay as
  they are.
- `set` is the set of strategies in use. `network.kind` is `wifi`, `ethernet`, `mobile`, `other`, or `""` when it is not
  known; `known` says the service has this network from before: its memory had it in the file, or a check of it has ended in this run of the service (a network that is not known is checked by itself, a known one is not);
  `changed_unix` is when the run came to this network. The network is never named or identified here.
- `allowlist` is `true` when every target of the last check was closed and only the sites the network allows opened.
- `check`: `first` is a check of a network the service has not met; `done` of `total` targets are ready; `last_unix`
  is the end of the last check of this run (0 before the first).
- `catalog` is the catalogue of the set (`id`, `name`, `icon`, `categories`, `ways`, and the `parts` of each service). It
  is in the answer of `bypass.get` only, never in an event; it holds no domain names or addresses.
- `services` are the catalogue's services that have a way to try in the country (`ways`), in the order of the set;
  `on` is `true` when `service:<id>` is in `rules.bypass.collections`. `parts` are the parts the set does not hide, in its order.
- `sites` are `rules.bypass.sites`, in order. The names are the person's own, so they are in the state.
- `outcome` is one of `self` (it opens as it is), `bypass` (a strategy opens it, `strategy` says which), `address_closed`,
  `allowlist`, `exhausted` (it connects and no strategy opened it), `stalls` (it opens, the download freezes after the first
  kilobytes, and no strategy helped), `no_address` (the name did not resolve),
  `unchecked`, `quic_off` (QUIC to the part is refused while TCP is open or unknown, so that the app falls to TCP; only a part that the set
  refuses in the country is listed) and `unsupported` (a part the service cannot act on yet). Only the first seven come
  from a check or from what the ladder learnt. `strategy` and `at_unix` are left out when they are 0, `checking` and `short` when they are `false`.
  `short` is `true` when the last check read only the start of the page: nothing is known of a download, and `exhausted` may be a page that froze.
  It is left out when such a look left an earlier `stalls` as it was.
- A part or a site has one answer out of two: the last check of this run, and what the memory of the ladder holds for
  the network (`1` is `self`, a larger number is `bypass` with that strategy). A check that opened a target (`self`,
  `bypass`) has written it to the memory itself, so the memory has the last word on it (a connection of the ladder made
  after the check began is a better witness than the probe, and a fresher strategy is not taken down to `self`); the
  check's own answer is shown only when the memory has none. A check that found a target closed (`address_closed`,
  `allowlist`, `exhausted`, `no_address`) writes nothing: its answer is shown unless the memory's result is newer, or
  the ladder has opened the target since (a tie goes to the check). The ladder is heard only when a result is new or it ran a ladder, so a win that changes nothing is not seen: the answer
  of a check can then stay until the memory's time moves, an hour at most. `stalls` writes nothing either, and stands until a check has
  another result for the target, whatever the memory and the ladder say: the ladder calls a connection open at its first bytes, which come here too.
  Like every answer of a check it is gone when the network changes, also when the same one comes back (a sleep of 120 seconds or more, a lost connection), and when the bypass is
  turned off; the memory may then say `self` for the same target. The time of a result from the memory moves once an
  hour at most, and is to the day once the service has been restarted. With neither, `unchecked`.
  `checking` is `true` for a target of the check under way that is not ready yet; its `outcome` is still the previous one.
- The event `bypass` is sent at most twice a second: changes make one event, half a second after the first of them,
  and one more says `active: false` when the bypass ends. The hub drops a connection whose queue is full, so
  nothing may send more. The window reads `bypass.get` again when the rules change.
- A check looks at the visible `tls` parts of the services that are on and have a check address, and at the first 16 own
  sites. It does not look at a part the set hides: the ladder learns those. What a check finds open (`self`, `bypass`) is
  kept in the memory of the ladder (`bypass-memory.json`, per network, see PRIVACY.md) as a hint for the next connection;
  what it finds closed is kept in RAM until the network changes, and nothing else is written.
- A check starts by itself in two cases, and only for a network that is not known (`network.known` is `false`):
  when the bypass is turned on, when the network changes, and from time to time while it stays unchecked (a check that was cut
  short by a change of network, or by turning the bypass off, is made again once the 10 minutes below have passed). A network is checked by itself at most once in 10 minutes,
  however often it comes back, and a known one is not checked unless the person asks. A check ends when the network changes
  (the new network gets its own, if it needs one), when the bypass is turned off and when the service stops; what it
  still reported after that is not in the state.
- Limits of a check: 4 connections at a time, two targets worked on at once (the services that are on before the person's
  sites), 4 seconds for a connection to answer and up to 18 more for its page, 90 seconds for the whole check; a target not done by then has no result, and
  those that freeze are worked on last. A page counts as open when 64 KiB of it, or all of a shorter one, has come, or when it is still coming after 12 seconds;
  6 seconds without a byte are a freeze.
  A check usually reads about 2 MB in all, and a little over 3 MB when many targets need a strategy: whole pages (up to 64 KiB) until about 1 MB has come, and after that only their start (`short`). In a network that Windows counts
  as metered it reads only the start of each page. A look at the start alone does not say `stalls`, and does not take an earlier `stalls` away. `stalls` is said only when another target or one of
  three public pages (`www.wikipedia.org`, `publicsuffix.org`, `curl.se`, asked only when something froze) brought its 64 KiB on the
  same line; without that the target has no result. The
  names are looked up as the Go resolver does on Windows, the hosts file first and then the chain of resolvers the bypass
  answers with (not the system's resolver), the connections leave
  by the physical interface and not by the adapter, and the certificates are checked against the roots of the system.
- The service log never has a name of a site or a service, an address, the network key or its kind; of the network it
  says only that it changed, to a known one or a new one; of a check, only counts and that it was cancelled (`check started
  (N parts, M sites)`, `check done: K of N open`, `check canceled`).

The fake engine runs the checks with no network (below).
`mistgate-clientd run -fake` takes the bypass mode too: with `MG_FAKE_BYPASS` set in the environment its checks end as
`allowlist`, `closed` (`address_closed`), `exhausted` or `stalls`; unset, `yt` is `bypass` with strategy 6 and the rest `self`. Each
target takes 600 ms.

## Pause

`pause` takes the VPN down, opens the network and brings the VPN back by itself: in 15 minutes (`15m`), in an hour
(`1h`), or at 6:00 (`tomorrow`: the nearest 6:00 by the clock of the PC, or the one after it when that is an hour away
or less). It works in `connected`, `connecting` and `reconnecting`, and in `paused`, where the time begins anew;
elsewhere (`off`, `error`, `blocked`, `sign_in`: the VPN is not on) and in the bypass it answers `not_on`, and only
there. The answer comes when the VPN is down and the network is open; a refusal is told to the caller alone, not as an
event. When the promise cannot be written down it answers `pause_not_saved` and the VPN stays as it was.

With the kill switch `always` the network is not open without the VPN, so there `pause` needs `confirmed: true`, the
person's yes to this one pause; without it the answer is `needs_confirm` and nothing changes. The setting stays
`always`. Turned to `always` during a pause that was not confirmed, it ends the pause at once.

The status carries `pause` during a pause, and after it until the VPN is up again:

```json
{"state": "paused", "server": "auto", "pause": {"state": "on", "until_unix": 1766760000, "open": true}}
```

- `state`: `on`, or `ended`: the time is over and the VPN is not up yet. Gone when it is up, and when the person
  connects or disconnects.
- `until_unix`: when it ends, or ended.
- `open`: the network is open, without the VPN; also where the firewall refused to close it (`cannot_close`).
- `failed`: `true` when it has `ended` and the VPN did not come back: the session ended, or it is not up after 30
  seconds (counted from the wake-up when the PC slept meanwhile). It comes as a `status` event at that moment and stays
  until the VPN is up, so a window needs no count of its own and one that was opened later sees it as well; a service
  that starts again counts anew. This is the moment to tell the person; attempts go on all the same where the state is
  `reconnecting`.

At the end the service connects to what the person had chosen. With `off` and `while` the network stays open until the
VPN is up, as in a first `connect`, also when the server does not answer (and as there, a change of `dns`, `mtu` or the
route mode holds it for the attempt that follows); with `always` it is closed at the end. Attempts go on as in
`reconnecting`, also in `always` while no server answers; only a refusal ends them (`auth_rejected`, `no_subscription`,
`unsupported_os`), in `error`, or in `blocked` with `always` and where the attempt held the network.

The VPN was on before the pause, so these attempts go on with that session and are no first `connect`: `on_server_down`
and `whitelist_auto` count as in `reconnecting`, with every kill switch, also when the service or the PC started
meanwhile, and the network stays as open as above. They begin with the server the person chose, not with the one the
service had moved to, and the count of failures begins anew. An attempt without a network (`offline`) is no failure of a
server here: a PC that wakes up may have none yet. With the defaults (`reconnect`, `false`) the attempts stay with the
chosen server. A pause that began in `connecting` or `reconnecting` ends in the same way, also when the VPN had not been
up yet: the person wanted it on, and the service has promised to bring it back.

`connect`, with any server, and `pause.end` end the pause and connect; `disconnect` ends it and leaves the VPN off (in
`always`: the network closed). `connect` and `pause.end` are the person's own and work as any first `connect`: the
person looks at the window, sees at once when it failed, and can pick another server. So with `off` and `while` a
failure ends in `error`, `on_server_down` does not count, and the service owes nothing any more; also when `connect`
comes after the end, while the service still tries. Name the server there: without `server` it is `auto`. Changed
settings take effect when the pause ends. `pause.end` does nothing where no pause is `on`: after the end the attempts go
on by themselves. A subscription is refreshed directly meanwhile, as in `off`. A pause is no move in `history.get`, nor
is a VPN that comes back on the path it was on. When the chosen server failed and another one came up after the pause,
that is a move, from the one that failed first, by the service.

The pause is in `pause.json` in the data directory, so it outlives a restart, an update and a reboot, in `always` too.
If its time ran out meanwhile, the service connects when it starts, whatever `autoconnect` and `restore` say; not after
too many crashes in a row: then the service does what "After a crash of the service" says, and with `while` that may
close the network. A pause whose file cannot be read is over: the VPN comes back at once.

A pause ends when the clock reaches its end or when its whole length has passed, whichever is first, sleep included: a
PC that wakes up after the end connects at once. So a clock set back does not make it longer; `until_unix` then moves
with the clock. After a reboot nothing tells how long the PC was off but its clock. When that is more than a minute
before the beginning of the pause as the service starts, after a reboot or not, the pause is over: rather too early than
too late. Set back by less than has passed, it adds at most that, and what is left is never more than was left when the
service last counted it. A new time zone does not move the end, nor does the change to summer time or back, so in those
two nights of the year `tomorrow` ends an hour off.

## A network that asks to sign in

Hotels, trains and cafes let a device out only after a page of theirs. With the network held by the kill switch the person
never sees that page, and neither does Windows: its own look gets no answer. So the service looks itself.

**The look.** After an attempt that ended with `no_server_answers`, `server_not_found`, `verify_failed` or `cert_rejected` it asks
beside the VPN for `http://www.msftconnecttest.com/connecttest.txt`, the file Windows itself asks for (IPv4, the name asked of the
network's own resolver, no redirect followed, 5 seconds, 1 KiB). The file as it is: the internet is there. A redirect, a 511
or a 200 with another text: the network wants a sign-in. Anything else says nothing. Not more often than every 30 seconds, and every
5 minutes in a network that has let a look through; once more after a sign-in. Never while the VPN is up, in the bypass, or after `offline`.

**The clock.** The same answer has the time in its header. Only the file itself counts, not a page in its place or an answer out of a cache.
When this PC's clock is an hour or more off, the status has `clock_off_s`: the seconds it is ahead (behind: negative). Servers may refuse a connection
because of that, and their codes (`cert_rejected` most often) do not name it, so the window says the clock in place of the reason. It is there in `reconnecting`,
`blocked` and `error` only, with no other reason named (`offline`, `auth_rejected`, `kill_switch`), and goes when the VPN is up, on `disconnect` and in the bypass.
Setting the clock changes it without another look: an event tells it in about a second. The answer is not encrypted and may be
forged, so it is a hint: nothing is decided by it, and the service never sets the clock.

`portal` is in the status only while there is something to say:

```json
"portal": {"state": "found", "held": true, "found_unix": 1766620000}
```

| `state` | Status `state` | Meaning |
|---|---|---|
| `found` | `reconnecting`, `blocked`, `error` | A sign-in is wanted. `held`: the kill switch keeps the network closed, so the page needs `portal.open`; without it (with `cannot_close` too) a browser reaches the page as things are |
| `open` | `sign_in` | The network is open, no attempts are made. `until_unix`: when it closes by itself |
| `closed` | `reconnecting`, `blocked`, `error` | Closed again without a sign-in, or signed in and the page is there again. `portal.open` works again while `held` |
| `passed` | `reconnecting` | Closed again after the sign-in, connecting |

`found_unix` stays the same for as long as it is the same network, so the window can tell a finding the person has put aside.
`portal` goes when the network is another one or none, and when an attempt fails for a reason of its own (`offline`,
`auth_rejected`, `no_subscription`): that is what there is to say then.

**`portal.open`** lets everything out beside the VPN for 5 minutes. Only this call does: no look, no change of the network or
the settings and no start of the service opens it, whatever `kill_switch` is; the setting itself is not changed. In another network than the page was found in the answer is `no_portal`. A second call
while it is open does not make the time longer. While it is open the service looks every 2 seconds. It closes the network:

- when a look gets through, on `portal.close` with `signed_in: true` and on `connect`: then it connects at once, by the
  person's own choice. If that fails and the page is there again, `portal` is `closed`; the network is not opened again;
- after the 5 minutes, on `portal.close`, when `kill_switch` becomes `always`, when the PC has slept, and when the connection that called
  `portal.open` ends (the window is gone): the session goes on as before;
- when the network is another one (looked at every 2 seconds and whenever Windows tells of a change): `portal` goes, and the
  attempts go on there.

`disconnect` ends it as it ends any session; with `always` only when the network is closed, and until then only `connect` changes that. With `kill_switch` set to `off`, or in the bypass, the count ends and the network stays open by that setting.
When the firewall refuses to close, the status stays `sign_in` with `error: "cannot_close"` and the service tries every 2 seconds.
The addresses of the servers learnt before the sign-in are forgotten: the network may have given its own for them.

Limits: a network that lets Microsoft's address through before the sign-in, and one with IPv6 only, are not found. Networks are
told apart by their kind and the gateway's address: a move between two that share both is not seen as one. If the second has the
internet, the next look gets through and closes it, as after a sign-in; if it wants a sign-in too, or answers no look, it stays open
to the end of the 5 minutes. A service that
crashes while the network is open leaves it open until it runs again.

## Link guard, sleep, and adapter DNS

While connected, the service probes the tunnel every 10 seconds. After a failed probe it tries again 5 seconds after
that probe ends, continuing at that interval until a probe succeeds or the link is declared dead. A failed streak
starts with its first failed probe; the service reconnects after 20 seconds only if fewer than 1 KiB arrived through
the tunnel since that failure. Receiving at least 1 KiB means the server is alive and restarts the failure streak.
A successful probe also ends the streak. "Arrived through the tunnel" is the adapter's receive counter with AmneziaWG
in `all`, and the bytes read from the VPN side of the forwarder otherwise (the adapter there also carries the answers
of direct flows). The probe's own address always goes through the VPN, whatever the routes say.

When the service process dies, the runtime's last output (the panic and the goroutine stacks) is kept in `crash.log`
in the data directory; the file is started again once it is over 256 KiB.

A default-route or IPv4-gateway interface change triggers a probe immediately. Interface notifications are collapsed
into one change after 1 second without another notification. For 30 seconds after a network change or wake-up, two
consecutive failed probes are enough to reconnect. On resume, the service waits 5 seconds for Windows networking.
If sleep lasted at least 120 seconds, or its duration is unknown, the service reconnects immediately (the network is
held as the kill switch setting says); a shorter sleep uses the network-change probe behavior.

The tunnel adapter's DNS suffix search list is set to `.`. Windows DNS registration, adapter-name registration,
LLMNR, and adapter-name queries are disabled on that adapter. A failure to apply these DNS behaviors is logged once
and does not fail the connection; each new tunnel session reapplies them.

## Network check

`diag.run {"sub": "<id>"}` checks every profile in that subscription; omit `sub` or pass an empty string to use the
first subscription. A second run while one is active returns the current state. `diag.cancel` stops the active run.
`diag.get` reads the current state and the last successful result. Failed and cancelled runs leave that result in
memory for the next read.

The State shape is:

```json
{"state":"running","step":2,"pct":40,"error":"","result":null}
```

`state` is `idle`, `running`, `done`, or `failed`. While running, `step` is 0 (`servers`) through 4 (`foreign`);
step 1 (`route`) is skipped in this slice. `pct` advances through the check. A failed state has `error` `offline`,
`no_subscription`, or `cancelled`. `other_network` (absent when false) is `true` when `result` was made on another network than the
one this machine is on now, and with `error` `offline` when there is a network now. Only the answer of `diag.get` has it, and no
event tells of the change: ask again while the state is on the screen.

`crashes` is there, in the answer of `diag.get` only, when the service has been started again after a crash in the last 7 days,
whatever the check found: `{"unix":[1800518400,1800000000],"often":true}`, the newest first, 100 at most. A service that was
killed counts too; one that a person, an update or a shutdown stopped does not, nor does a loss of power. `often` (absent when
false): less than a day ago there were more than 3 in 10 minutes. The times are kept in `service-crashes.json` in the
data directory. With the part `system` the debug bundle says how many there were and when the last 10 were (UTC), nothing of
`crash.log`.

A completed `result` has this shape:

```json
{
  "at_unix": 0,
  "sub": "subscription id",
  "network": {"kind": "wifi"},
  "servers": [{"id":"server id","name":"server name","protocol":"hysteria2","verdict":"ok","reason":"","rtt_ms":0}],
  "udp": {"verdict":"ok"},
  "nat": {"verdict":"open"},
  "dns": {"verdict":"ok","checked":11,"replaced":0},
  "foreign": {"verdict":"ok","total":10,"open":10},
  "path_mtu": {"verdict":"ok","mtu":1492,"need":1340,"reason":""},
  "freeze": {"verdict":"ok","targets":[{"name":"cloudflare","bytes":131072,"verdict":"ok"}]},
  "speed": {"verdict":"ok","down_mbps":42.5,"up_mbps":18.3,"first_mbps":44.1,"last_mbps":41.0,"server":"server name"},
  "neighbours": [{"kind":"process","name":"zapret"},{"kind":"driver","name":"WinDivert"},{"kind":"adapter","name":"WireGuard","up":true}],
  "clock_off_s": -172800
}
```

The physical network kind is `wifi`, `ethernet`, `mobile`, or `other`. `servers` contains one entry per profile in
the selected subscription. Server verdicts are `ok`, `blocked`, `down`, `config`, or `app`; reasons are
`udp_no_answer`, `no_answer`, `not_found`, `auth_rejected`, `bad_config`, and `engine_error`. `rtt_ms` is populated
for successful handshakes. For VLESS (all TCP) `rtt_ms` is the time of one TCP connect to the server's port, and "ok" means
a whole handshake through the server succeeded (the transport's security, the user, and the server's way out to a public
TLS server), made with the same Xray as the tunnel, on the physical interface. A server that answers TCP but fails that
handshake is `blocked` with `no_answer`, never `udp_no_answer`; `auth_rejected` is a user or REALITY key the server does
not know (VLESS gives no reason, so a server whose own way out is shut looks the same).

`udp.verdict` is `ok` when STUN or a UDP server answered, `blocked` when neither answered but a TCP check or a server
host check succeeded, and `unknown` otherwise. `nat.verdict` is `open` when both STUN servers report the same mapped
port, `limited` when their ports differ, and `unknown` when fewer than two answer. `dns.verdict` is `ok`, `replaced`,
or `unknown`; `checked` counts names compared with a trusted DoH answer and a local DNS response, and `replaced`
counts names where DoH returns addresses but local DNS gives NXDOMAIN, no A answer, a listed bogon, or the same
single address as another name. Ordinary address differences such as CDN answers do not count as replacement.
`dns.spoofed` (absent when false) is true when plain UDP/53 from the physical adapter to a public resolver, `8.8.8.8`
or `1.1.1.1`, answers a name NXDOMAIN while DoH gave an address, and the NXDOMAIN carries a sign of the national resolver
that national networks redirect this traffic to. `dns.spoofed_domains` (absent when empty) lists these names, sorted:
`{"name":"www.youtube.com","signs":["nxdomain_vs_doh","aa","nsid_ix_ru"]}`. The signs are codes: `nxdomain_vs_doh` (always
present), `aa` (the NXDOMAIN has the authoritative-answer flag) and `nsid_ix_ru` (the EDNS NSID, asked for in the query,
ends in `.ix.ru`; the real Google answers `gpdns-*`). A name is listed only with `aa` or `nsid_ix_ru`. The names checked
include `youtube.com`, `www.youtube.com`, `whatsapp.com` and `web.whatsapp.com`. `dns.verdict` is not changed by these
fields. Like `dns.verdict`, they are cleared when none of the foreign TLS checks opens. The network-check part of the
debug bundle carries the same on its `network dns` line: `reason` the distinct sign codes joined by `,`, `count` the number
of names (the names themselves are not sent).
`vpn` (absent when false) is `true` when the VPN was up as the check began.
`firewall_down` is `true` only when the VPN is up and its firewall rules (the kill switch and the DNS rules) could not be
set the last time they were applied: Windows may then ask other adapters' DNS servers past the tunnel. It is absent
otherwise.

`foreign.verdict` is `ok` when at most one TLS check fails, `cut` when at least two
fail and one opens, and `unknown` when none opens. If none of the foreign TLS checks opens, `udp` and `dns` are also
reported as `unknown`.

`freeze` is a download test: the first 131072 bytes of a file from each foreign host in `targets` (`name` is a short
label, never an address; `bytes` is how many arrived), next to the same download from a control host that no network
is expected to throttle. Per-target verdicts: `ok` (the whole download arrived), `freeze` (it stalled for 6 s after
1 to 65535 bytes: a device on the way lets the connection start and then stops delivering it, which a reachability
check does not see), `blocked` (nothing arrived and the host never replied: connect, handshake or request refused or
timed out), `unknown` (anything else). The top-level `verdict` is `freeze` if any target froze, else `blocked` if any
was blocked, else `ok` if any completed, else `unknown`. If the control download does not complete, every verdict is
`unknown`: a slow or broken network is not a freeze. The test runs in step 4 beside the foreign check and takes at
most 15 s.

`speed` is the speed of the connection the user actually has, measured through the tunnel with ordinary sockets, so
it runs only while the VPN is up; with the VPN down `verdict` is `skipped` and the numbers are 0. It uses the user's
traffic: a download of up to 8 MiB (stops at 6 s or 8 MiB) and an upload of up to 4 MiB of zeros (stops at 3 s or
4 MiB), about 12 MiB at most, and the stage takes at most 12 s. It runs in step 4, after the freeze test has finished, so
the two do not share the link. `down_mbps` is the download's average in Mbit/s without its first 500 ms (ramp-up),
`first_mbps` and `last_mbps` are the averages of its first and last 2 s, `up_mbps` is the upload's (0 if the host
refused it or the download failed, which skips the upload). All are rounded to one decimal. `server` is what the session
status calls the connected server (the profile's name, or its id when it has no name); empty if unknown. Verdicts:
`ok`; `throttled` (at least 4 s were measured, `first_mbps` is 2 or more and `last_mbps` fell below 0.4 times
`first_mbps`: the speed drops after the first megabytes, as a shaper does it); `failed` (under 64 KiB arrived);
`skipped`. A download that ends early at 8 MiB on a fast link is `ok`: there is nothing to compare. The log line holds
the verdict and the five numbers only.

`neighbours` lists other software on this machine that competes with a VPN client for the same traffic: `kind`
`process` (a known DPI-bypass tool, VPN or proxy core is running), `driver` (the WinDivert packet-interception driver
is running) or `adapter` (another VPN's tunnel adapter, such as WireGuard, Wintun or TAP, is up). `name` is the
product's name as a user knows it; a product appears once, at most 10 entries, the list is empty when nothing is
found and on non-Windows builds. `up` (absent when false) is `true` for a VPN whose tunnel adapter is up now; a program that
only runs has none. An adapter of a driver that many VPNs share (Wintun, TAP) counts for the one VPN that runs; when several run,
`up` is in the driver's own entry, and when none that is known does, nowhere. Neither has it an adapter that nobody can name, nor
Tailscale, which lives beside another VPN. It carries no paths, process ids or command lines. It is read when the run starts.

`clock_off_s` is how many seconds this machine's clock is ahead (behind: negative) of the time that the freeze test's hosts
tell in their answers. It is absent under an hour, or when no host told it; `clock` tells these apart: `ok`, `off` (with the seconds)
or `unknown`. A service before this field sends none. When none of the downloads told a time (most often they all failed), two of the hosts are
asked once more by a client that checks the certificate's name and chain but not its dates: with a clock that is years off
every certificate looks out of date. With this value present, `foreign` without an open host does not mean that there is no internet.

“Outside the tunnel” means each diagnostic socket selects the physical IPv4 default-route interface, even while a
VPN tunnel is active. AmneziaWG handshake sockets and the sockets of a VLESS check use the same interface. The check does not add tunnel routes; the
service's existing kill-switch allowance for its own sockets lets these probes leave beside the tunnel.

Diagnostic results and logs contain verdicts, counters, and timings only. They do not include authentication values,
keys, subscription links, profile configs, or the machine's public address; the STUN address is discarded after its
mapped port is read. The freeze test counts bytes only; the speed test measures through the tunnel only; no check here measures Wi-Fi quality. The neighbour list holds
product names only.

## Speed

"Measure the speed": how fast the connection is, on a number that moves while it is measured. It is separate from the
`speed` of the network check, which stays as it is. A measurement starts on `speed.run` only, never by itself.
`speed.run` while one is running returns the current state. `speed.cancel` stops it at once: every connection is closed
and no new one is made. So does the closing of the IPC connection whose `speed.run` began the measurement: its state is
then `cancelled`.

The State shape is:

```json
{"state":"done","error":"","direct":false,"stage":"","now_mbps":0,
 "via":{"verdict":"ok","down_mbps":312.4,"up_mbps":41.8,"first_mbps":305.0,"last_mbps":318.2,"server":"server name"},
 "direct_result":null,"limit_mb":260}
```

`state` is `idle`, `running`, `done`, or `failed`. While running, `stage` is `down` or `up` and `now_mbps` is the mean of
the last second (with `up`, of what the host confirmed in it); otherwise `stage` is empty and `now_mbps` is 0. `direct`
says which of the two the run is, or the last one was. `limit_mb` is the most one measurement may take of the person's
traffic, for the window to say before it starts.

A failed state has `error`:

- `cancelled`;
- `no_answer`: the test host did not answer, or refused (429, 403 and any other answer that is not 2xx) before there was
  anything to tell a speed from; every connection broke off; under 64 KiB came and a connection was refused or broke off,
  or so little that `down_mbps` would be 0. On the upload: every connection broke off; or the host refused, and had
  either refused them all within 2 s or confirmed under 64 KiB;
- `vpn_down`: the VPN was not up at the start, or in the middle it went away, was paused, reconnected or moved to another
  server (a session that only bypasses has no tunnel, so it counts as down); without `direct`, also when the network
  changed. A measurement with `direct` stops this way too: it is only there to compare;
- `blocked`: with `direct`, the protection has the internet closed or will not let anything go beside the VPN: the kill
  switch `always`, the status `blocked`, `perhaps_closed`, or a connect or reconnect with the kill switch not `off`;
- `offline`: with `direct`, there is no physical network, or it changed in the middle.

A run that was cancelled or broken gives no number: only `error`.

`via` is the last finished measurement through the VPN, `direct_result` the last one beside it (no `server`), `null`
while there is none. `speed.run {"direct": true}` is for comparing, so it needs a `via` that this answer would give;
otherwise it is the error `no_vpn_result`. A finished measurement through the VPN clears `direct_result`; a failed or
cancelled run leaves both as they were. Results of another server or network are not given: while the id of the connected server or the network is
not the one `via` was made with (names repeat; `server` is only the name to show), both are `null`, also when the VPN is
off.
They come back with that server and network. No event tells of such a change: ask again while the state is on the screen.
The results are kept in memory only.

`verdict` is `ok`, `throttled` or `short`. `throttled` is by the rules of the network check's `speed` (`first_mbps` is 2
or more and `last_mbps` fell below 0.4 times it). `short`: a fall was not looked for, because under 4 s were judged
(mostly a fast line that used the volume up), connections were lost too early, or the line is so slow that under 64 KiB
came. A connection that the host refuses or that breaks off is not used again, and it takes its share of the speed with
it, the share of the bytes it had brought: the speed is `throttled` then only when it fell below what the others carried.
Otherwise the time when all four ran is judged and told, when that was at least 2 s, and else the whole download, as
`short`. When the host refuses every connection, there are numbers only if at least 2 s had passed.

`down_mbps` is the average without the first 500 ms (all of it, when the run took under a second). `up_mbps` counts what
the host has confirmed: for each connection, its pieces after the first second (the first third of a shorter upload) up
to its last confirmation, added up; on a line too slow for that, or with a connection gone, everything confirmed up to the
last confirmation. A piece still on the way when the time is up bounds the number: it is no more than if all of that
piece had gone out, so a line that fell or stalled is not told at its speed from before. It is 0 when the upload's time
ran out before anything was confirmed. All numbers are rounded to one decimal.

`up_mbps` reads low for a fast or far line, because the wait for each answer is lost and the 60 MB are gone while the
pieces still grow. Measured, and it differs by a tenth from run to run, more on a busy computer: 100 Mbit/s at 200 ms reads
about 90 to 95; 300 Mbit/s about 270 at 100 ms and 200 to 220 at 200 ms; 1000 Mbit/s about 780 at 20 ms, 400 at 100 ms and
215 at 200 ms. After a line fell in the middle the number is rough and may also be well below the real average: in one run
at 200 ms it read 11 for 29.

The host is `speed.cloudflare.com` (`/__down`, `/__up`), over HTTPS with HTTP/1.1, four connections side by side that
are kept and used again. The download takes 8 s and 200 MB at most, the upload 4 s and 60 MB, in pieces of 8 MiB
down; up, a connection starts with 32 KiB and doubles it while a piece is confirmed in under 0.5 s, to 8 MiB at most. The
volume is reserved before it is asked for, so it is never exceeded. When it is used up the stage ends at once: the last
pieces, which come over fewer connections, are not counted. The other three upload connections start when the first piece
is answered for, so that a slow line still confirms something.

Without `direct` every connection is made through the tunnel (the engine's way out for the local proxy), whatever the
route rules say, and the host's name is resolved on the tunnel's side; there is no other way when that one fails. With
`direct` every connection is made on the physical interface, and the name is asked of that adapter's DNS servers; the
kill switch is looked at again before each connection. The reasons to stop are looked at every 100 ms. No filter or setting is changed. The log holds the verdict, the
numbers and the error code, no addresses and no names.

## Running it by hand

For a real connection, run `mistgate-clientd run -data "%ProgramData%\Mistgate"` from an elevated console. Put
`wintun.dll` version 0.14.1 from [wintun.net](https://www.wintun.net/) beside `mistgate-clientd.exe`. The data
directory defaults to `%ProgramData%\Mistgate`. `-verify host:port` overrides the tunnel verification target for
development and the test stand; normally the service tries `1.1.1.1:443` and then `8.8.8.8:443`.

Add a panel URL, pasted links, or an AmneziaWG config through the trusted pipe, for example:

```json
{"id": 1, "method": "subs.add", "params": {"text": "https://panel.example/subscription/<token>"}}
```

The response contains the subscription id and its server ids. Use those ids in `connect`; `sub` can restrict `auto`
selection to one subscription.

The window only talks to a `mistgate-clientd.exe` that sits in its own directory, so for a development run copy the
service beside the window binary (`ui/src-tauri/target/debug/`). `run -fake -data <directory>` uses the fake engine
and does not need `wintun.dll`. With `MG_FAKE_BYPASS` in the environment (`allowlist`, `closed`, `exhausted` or `stalls`) the checks of its bypass end that way (see "Bypass state").

## The kill switch and the Windows service

`mistgate-clientd install [run flags]` (elevated) registers the binary as the LocalSystem service `MistgateClient`
with an unrestricted service SID and starts it; `mistgate-clientd uninstall` stops and removes it.

With `while` or `always`, the firewall (WFP, a dynamic session) lets through only the tunnel adapter, loopback, DHCP
and NDP, optionally the local network (private and link-local ranges; not its DNS), the service's own sockets, and
DNS to the tunnel's resolvers. With `off`, a connected tunnel keeps only its DNS rules. The rules name the service
SID, so a console run cannot install them. The dynamic session ends with the process, so a service crash opens the
network until Windows has started the service again: it is told to do that after 1 second (the first two crashes of a
day) and after 5 seconds (every later one), and the service holds the network and reconnects as soon as it is up.
Measured on a test machine: 1.2 to 1.4 seconds of open network, 5.3 on the third crash.
Windows does the same when the service ends by itself with an error (its pipe failed, a file of its own cannot be
opened). An error in the first 30 seconds is one that is likely to come back, so the service waits 10 seconds before it
ends, and the network is open for that time too. A service that was told to stop ends with code 0 and is not started again.

Choosing another server while connected (a `connect` in the `connected` state, or while an attempt has its tunnel
up) keeps the network held for the new attempt when the kill switch is not `off`: the old tunnel goes, the filters
stay. The new server's name is then asked for by the service's own sockets, since Windows' resolver is behind the
filters. Before 0.1.6 this opened the network until the new tunnel was up. If the new attempt fails, the network stays
closed and the status is `blocked` with the attempt's code; `disconnect` opens it.

While the network is held, an attempt takes a server's address from memory. After one that the server did not answer, or
answered and then carried nothing, the next asks for the name again, since the server may have moved. An address where the server has answered is kept
until it answers at another one: with no answer from any resolver, or a wrong one, the attempts go back to it.

The pipe takes at most eight connections at once. A caller that is not trusted gets one answer (`status`) and is
closed; one place is always kept for a trusted caller. The caller's file is read only from a local fixed drive (and,
in an unsigned build, only from the service's own directory): a caller started from a network path is simply not
trusted.

## The local proxy

`settings.set {"proxy": true}` starts a SOCKS5 proxy (`proxy_socks_port`, 1080) and an HTTP proxy (`proxy_http_port`, 8080) in the service. Programs
on this PC (or, with `proxy_lan: true`, devices of the home network: a TV, a set-top box, another PC) set them as their
proxy and their TCP traffic goes through the VPN tunnel that is up. `settings.set` answers after the listeners have been
changed, so a `proxy.get` right after it shows the result; the service also follows the settings itself.

`proxy.get`, `proxy.password` and `proxy.free_port` answer with the same object (trusted callers only; the password is in it, so it is
never logged and never in a `settings` event):

```json
{"on": true, "lan": false, "local_login": false, "host": "192.168.1.5", "socks_port": 1080, "http_port": 8080, "user": "mistgate",
 "password": "<16 characters>", "socks_error": "", "http_error": "", "clients": 3}
```

`on` and `lan` are the settings in force (`lan` is `proxy_lan` and `proxy`); `local_login` is `proxy_local_login`. `host` is this machine's IPv4 address on the
interface the internet is reached through outside the tunnel, when it is a private one (empty otherwise): what to type
into the TV. `password` is empty until the proxy has been switched on once. `socks_error` and `http_error` say why that
proxy does not listen though it should: `port_busy`, another program listens on its port, or `port_reserved`, Windows
keeps the port for itself (`netsh interface ipv4 show excludedportrange protocol=tcp`). Each of the two starts, moves and
fails alone: the other one works on and keeps its connections. One that failed is tried again when a setting
changes and at the service's start. A program that listens on every address has the port too, though Windows would let the service listen
on `127.0.0.1` beside it. `proxy.free_port {"port": "socks"}` (or `"http"`) moves a proxy that failed to the next port up
that is free (its own, if that is free by now), saves that port alone in the settings and answers with the same object;
one that works stays where it is. If another program takes the port before the proxy listens on it, the search goes on
from there, five ports in all; after that the answer has the error of the last one.
`clients` is the number of open connections. `proxy.password` makes a
new 16-character password (no `0`, `O`, `1`, `l`, `I`) and closes every connection that needed the old one: those from
other machines, and with `proxy_local_login` all of them.

Who may connect. By default only `127.0.0.1`. With `proxy_lan` the listeners are on every IPv4 address of the machine,
and a connection is served only from loopback or from a private or link-local address (10/8, 172.16/12, 192.168/16,
169.254/16); any other source is closed at once, without an answer. From this machine no login is needed, but one that
is sent is checked and refused if wrong. With `proxy_local_login` it is needed there too, and switching that on closes every
open connection that has not logged in with the password of now by that moment, one that was about to among them; switching it off closes none. From any other address a login is required: user `mistgate` and the password,
as SOCKS5 username/password (RFC 1929) or HTTP `Proxy-Authorization: Basic` (answer 407). A wrong login is answered after
a second; five wrong logins in a minute from one address close its connections without an answer for the rest of
the minute. The password is kept in `<data directory>\proxy.json` (`{"password": "..."}`), next to the settings and in
the directory that only SYSTEM and administrators may open; it is not in `settings.json`. While another
program holds that file at the start, `password` is empty and nobody can log in (what needs no login goes on); no other password is made, and it is
read again at every change, question and login. At most 512 connections in all,
64 from one address (256 from this machine), 10 s for the handshake, 15 s to reach the target, and a tunnel with no
data in either direction for 5 minutes is closed; for 15 seconds, once the target has ended its side, or once the client has and
the path closes only both ways (Hysteria2, VLESS). Data that waits for a slow reader is not silence for up to 5 minutes.

Where the traffic goes. Only through the tunnel that is up: with no VPN (not connected, still connecting, held) a
request is refused (SOCKS5 reply `0x03`, HTTP `503`), and nothing is ever sent directly. A connection ends with its
tunnel. Names are resolved on the tunnel's side, never by this machine's DNS. Destinations that are loopback,
unspecified, multicast, link-local, private, carrier-grade NAT (100.64/10) or other reserved addresses are refused
(SOCKS5 `0x02`, HTTP `403`), and so is a name that cannot be a public one (no dot, `.local`, `.lan`, `.internal`, a
numeric spelling of an address and the like). A name's addresses are checked after it resolves for AmneziaWG; over
Hysteria2 and VLESS the server resolves it and the check is the name's shape only.

What it does. SOCKS5: the CONNECT command with IPv4, IPv6 and name addresses; UDP ASSOCIATE and BIND are answered
"command not supported". HTTP: `CONNECT host:port` (a tunnel) and requests with an absolute `http://` URL, forwarded
with the hop-by-hop headers and `Proxy-Authorization` removed; any other request (to the proxy as a web server) gets
`400`. What it does not do: UDP (no console games, no QUIC; browsers fall back to TCP), and the route rules: the smart
and selected modes and the blocked names do not apply to the proxy, everything goes through the VPN.

The Windows Firewall blocks inbound connections by default, so while `proxy` and `proxy_lan` are both on the service adds
the rule `MistgateLocalProxy` (inbound TCP at the ports where the proxy listens and no others, this program only, private
and domain profiles, local subnet only; `netsh advfirewall firewall`). The rule follows a change of the ports, and is
removed when either is switched off, when the service stops and in `uninstall`. When Windows does not answer in 8 s the
service tries again after 1 minute, then 2, 4, up to 32 minutes apart; `uninstall` tries twice and then says that the rule may
still be there. The kill switch's own filters let the home network in through the `lan` setting (see above); with `lan:
false` and the kill switch active the devices of the home network cannot reach the proxy.

## The path MTU step of the network check

`result.path_mtu` is `{verdict, mtu, need, reason}`. `mtu` is the largest IPv4 packet that reaches a server from this
machine without being split, in bytes; `need` is what the tunnel to that server wants. `verdict`: `ok` (`mtu >= need`),
`warn` (the path carries less than the tunnel needs: "connects, but sites hang"), `unknown` (`reason` says why:
`no_server` no server answered the check, `ipv6` the server has only an IPv6 address, `no_reply` the server does not
answer ICMP even with a small packet, `timeout` the 15 s of the step ran out, `error` also when the line went silent
during the search, `unsupported` not on Windows). `mtu` and `need` are 0 when they are not known.

The probe is an ICMP echo with the Don't Fragment flag, sent through the system's ICMP interface from the address of
the physical interface (so it measures the provider's path, not the tunnel, also while the VPN is up) to the first
server whose path check passed. A binary search over payloads from 548 to 1472 bytes (`mtu` = payload + 28), 15 s
for the step. A router's "fragmentation needed" answer ends a size at once. After silence the smallest echo is sent: if it
is answered, the size counts as too big (a path that drops big packets without a word), else the size is asked again. A
limit found by silence is asked three times more before it is reported. The first size that seems too big by silence is
asked twice more at once; when it passes, the server answers irregularly, and every size is asked twice from then on. An
echo is waited for 1 s, once one has come back for four round trips (0.5 to 1 s), and for 1 s again after two silences in
a row. `need` is a rough constant:
AmneziaWG: the profile's MTU (1280 by default) + 60; every other protocol: 1280. The step runs after the server checks
(step 0).

## The route step of the network check

`result.route` is `{verdict: ok|blocked|unknown, hop, total}`: `blocked` means packets to addresses that are certainly
blocked (Russia's references, as in the panel's TSPU probe) die behind hop `hop - 1` while a control address passes
on; `ok` means a blocked reference reached its end in `total` hops; `unknown` when the method does not apply or the
VPN is up (the step is skipped then). The probes are ICMP echoes with a TTL, sent through the system's ICMP
interface.

## Auto-connect

`settings.set {"autoconnect": true}`: when the service starts it connects to the target of the last `connect` call
(the service keeps it as `last_server` / `last_sub` in the settings). The window's half of "connect when Windows
starts" is its own: it puts itself into the user's Run key.

`settings.set {"restore": true}`: when the service starts it connects to the same target if the VPN was on when it
stopped, that is, the last call to `connect` was not followed by `disconnect` (`last_on`). A connect that
the service begins at its start sets it too. A service stop, a crash or a shutdown does not clear `last_on`. After a crash other rules hold ("After a crash of the service", below). At start the service connects when `autoconnect`, or `restore` with `last_on`,
and there is a `last_server`. This connect, begun by the service itself, is retried while the failure is only that the
network is not there yet (`offline`, `server_not_found`, `no_server_answers`): the status is `reconnecting` with the
code, the attempts follow the usual backoff and start at once on a network change, and the network is not held. It goes
on until a `disconnect` or a `connect` call; a `connect` call is an ordinary first connect and is not retried.
With the kill switch `while` or `always` that is not the whole rule: when `last_up` is set (and there is a
`last_server`) the service holds the network at once and reconnects, whatever `autoconnect` and `restore` say, so a
crash, an update or a reboot with the VPN on does not leave an open network with no VPN once the service is up (until then
the network is open); the "service start" column of the kill switch table is for the case where `last_up` is not set. The
reconnect is the one of a tunnel that died: the status is `reconnecting` (never `connecting`), the retries and
`on_server_down` are the usual ones, and `disconnect`
ends it and opens the network (`always` keeps it held and reports `blocked` with `kill_switch`). A failed attempt ends
as for any session that was up: `reconnecting` with the retries going on (in `always` too; only `auth_rejected`,
`unsupported_os` and `no_subscription` end in `blocked`). When `last_server` no longer exists in the subscriptions the service does not
resume (and clears `last_up`): there is nothing to connect to, and holding the network would be for nothing. With the kill switch `off` nothing is held and
`autoconnect` and `restore` decide as above. `last_up` is the service's own: set when a session becomes `connected`, cleared by `disconnect`
(before the tunnel goes down, like `last_on`), when a session ends in `error` (the network is open then) and by a service start that
brings nothing back or finds `last_server` gone; kept through `blocked`, a service stop and a crash. So a
restart after a first `connect` that never came up holds nothing.

### After a crash of the service

A service that crashed, was killed or ended by an error of its own brings back what was up (`last_up`), with any kill switch, `off` included, and whatever
`autoconnect` and `restore` say. It is the resume described above: `reconnecting`, with the usual retries; with the kill
switch `off` the network stays open meanwhile. The target is `last_server` and `last_sub`. The bypass comes back only if the
bypass was up: a service that dies on its way from the VPN to the bypass (`mode` was changed) brings nothing back. Nothing
comes back when

- the person had disconnected, also when the service died while the tunnel was going down; `autoconnect` does not connect
  then either (it does at an ordinary start);
- `last_server` is in no subscription any more, as when the panel removed or blocked the device (with `autoconnect` or
  `restore` the service begins the connect of an ordinary start, which ends at once with `no_subscription`);
- the service has crashed more than 3 times within 10 minutes: it starts without the VPN, whatever `autoconnect` and
  `restore` say, and a person can connect. With the kill switch on and `last_up` set there is no such limit: the network is held at
  every start, as it would be open otherwise. A stop of the service starts the count again.

A crash is told from every other end by a mark that the service sets when it starts and takes away as soon as it is told to
stop: by a person, by an update or removal of the app (the installer stops the service), or by Windows shutting down. A start
that finds the mark follows a crash. The mark is in a volatile key of the registry (`HKLM\SOFTWARE\MistgateClientRun`),
which Windows itself drops when it restarts, so a power cut or a crash of Windows is an ordinary start too. A program run
from a console (development) sets no mark.
