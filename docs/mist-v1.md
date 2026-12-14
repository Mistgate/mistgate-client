# Mist v1 on Windows

Only a Windows service built with `-tags mistv1` advertises `mist=1` in `X-Mistgate-Caps`.
A managed subscription can then return a path with protocol `mist`. Select
that path in the server list or use `connect` with its server ID. The client
also considers it in automatic mode. The protocol preference appears when
the service offers a managed Mist path or when Mist is already selected.
A plain subscription has no Mist import.

## Path settings

This example uses documentation addresses and a dummy credential.

```json
{
  "urls": [
    "https://192.0.2.1:443/mist/v1",
    "https://[2001:db8::1]:8443/mist/v1"
  ],
  "server_name": "exit.example.com",
  "credential": "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
}
```

* Each of the 1–8 distinct HTTPS URLs includes a port and the exact path
  `/mist/v1`. Use a DNS name, IPv4 address or bracketed IPv6 address.
  User info, query strings and fragments are forbidden. The settings limit
  is 8192 bytes and the URL limit is 512 bytes.
* `server_name` is optional. When present it must be a DNS name. It selects
  the TLS identity for all entries, including IP addresses. Otherwise each
  entry uses its own URL hostname for verification. The service verifies
  certificates with the system roots and requires TLS 1.3 and HTTP/2.
* The credential is a per-device bearer secret of 64 lowercase hex characters.
  Every entry must lead to the same trusted exit. A relay must pass TLS through.
  Keep the settings out of logs, diagnostics and public server metadata.

The service resolves entry names before bringing up the tunnel and dials
the resolved addresses over the physical interface. If an entry cannot be
resolved it skips that entry for the current connection. Diagnostics
authenticate one pipe to the first entry. The latency display uses a TCP
connect to that entry. An active session can already have switched to another
entry.

The service shares one Mist session across the adapter's TCP flows, UDP
flows and built-in TCP proxy. UDP payloads above 2048 bytes are rejected.
Datagrams in flight may be lost at a path change. A successful resume keeps
the exit's existing TCP sockets. A lost exit socket or expired session still
requires the application to reconnect. The Mist outbound never sends a
failed flow directly. The existing split-routing policy still applies.

## Local checks

Before a private module version is available, put the `mist` checkout beside
the client checkout. From the client root, create a local workspace once.
Keep `go.work` and `go.work.sum` out of commits.

```sh
go work init ./core ../mist
cd core
go test -tags mistv1 -run TestMist ./internal/profile ./internal/subs ./internal/engine
go build -tags mistv1 ./...
```

The default build has no dependency on the private Mist module. Set
`GOWORK=off` and run `go build ./...` in `core` to check it separately.
It skips any cached Mist paths. A saved preference for Mist reverts to
automatic selection on that build, keeping the other settings intact.

The Windows tests use two loopback HTTPS servers with one in-memory exit.
They disconnect each path, check TCP and UDP echoes and count origin dials.
Separate cases reject wrong certificate identities and invalid credentials.
These checks do not install the service or change routes, DNS or firewall
rules. Real adapter traffic, physical link changes and public service
deployment require separate testing.
