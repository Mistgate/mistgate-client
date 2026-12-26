# Privacy

Mistgate for Windows has no analytics, no telemetry and no account of its own. It talks to the network only for the
things below. It does not report the sites you open or the programs you run to anyone. Finding the address of a site
takes a DNS question; who gets it is in the table.

## What the app connects to, and when

| What | When | What goes out |
|:--|:--|:--|
| Your subscription's address (the VPN owner's panel) | When you add the subscription, when you press Update, before connecting, after the servers have refused the connection or have not answered, when you open the window, and on the refresh interval the VPN owner has set, or every 12 hours if none is set | The link you pasted, the app's name and version, and an identifier of this installation made for that VPN owner (so that they can count devices). On a Mistgate panel the app enrols the PC with a device key it generates. When the address of a Mistgate panel does not answer, the app sends the same request through the panel's mirrors: servers of the VPN owner whose addresses the app gets from the panel itself. The request is encrypted for the panel: a mirror sees your IP address and the time of the request but can read neither the request nor the answer. |
| Your VPN servers | While you are connected, when you measure latency, and during a network check | The VPN traffic itself and the handshakes of the protocols |
| This project's GitHub releases | A little after the app starts and four times a day, while "Install updates automatically" is on; and when you press "Check for updates" | A request for `latest.json`, and the installer when there is a newer one. Switch the automatic check off in Settings > Updates |
| Rule lists (the `meta-rules-dat` lists, from GitHub or jsDelivr, and lists whose links you add yourself) | When the lists are updated | A plain download of the list files |
| A public STUN server (`stun.l.google.com`) | Each time you connect in the Smart route mode or in the Bypass mode with the region set to automatic; and during a network check | One small request, sent outside the tunnel, that returns your public address. The app uses it to tell which country you are in (to choose the list of sites that go direct, or the strategies of the bypass) and keeps it in memory only: it is not written anywhere and not sent on. Set the region by hand in Routes to switch this off |
| Microsoft's connection test page (`www.msftconnecttest.com`, the address Windows itself uses) | After an attempt to connect finds no working server, at most every 30 seconds (every 5 minutes once the network has let it through), and once more if the VPN does not connect after you signed in; and every 2 seconds, for 5 minutes at most, while you have opened the network to sign in. During those minutes every program on the PC goes to the internet without the VPN. Not while the VPN or the Bypass is on | A request for a small text file, sent outside the tunnel, and the DNS question for its name to your network's own resolver. It tells whether the network wants you to sign in on its page first. Microsoft sees your address and the time; your network sees that too, and the name of the page. The request says nothing about the app, the VPN or the sites you open. When you press "Open sign-in page", your browser opens a page at the same address |
| The DNS resolver your PC's network connection is set to use (usually your network's own), or the one the VPN owner has set | In the Smart and Only selected route modes in Russia, Belarus and China, while you are connected, for each name that goes direct by your routes; elsewhere only when the VPN owner has set such a resolver | The DNS question, that is the name of the site, as plain DNS outside the tunnel. The resolver and your network see the name and your address. When the answer is missing, or your network's own resolver gives one that looks false, the question goes through the VPN |
| `1.1.1.1` and `8.8.8.8`, port 443 | While you are connected, every 10 seconds | An empty connection **through the tunnel**, to see that the tunnel still carries traffic. Those servers see the VPN server's address, not yours |
| Bypass mode: DNS resolvers (`1.1.1.1`, `8.8.8.8`, `9.9.9.9` and the resolvers of your network) | While the Bypass mode is on, for each name your programs look up | The DNS question, that is the name, sent from your address: first over HTTPS to `1.1.1.1` and `8.8.8.8`; when those do not answer, as plain DNS (UDP) to `8.8.8.8`, `1.1.1.1` and `9.9.9.9`, and last to your network's own resolvers. They answer in place of Windows, which is told to ask the app. Nothing of it is stored or logged |
| Bypass mode: the check | When you turn the Bypass on in a network the app has not met, when your network changes to one it has not met, and when you press Check | Ordinary HTTPS requests, sent outside the tunnel from your address, to the addresses the bypass set lists for the services you chose in the Bypass (a page or a small test address of each), to your own sites there (up to 16) and, when all of those fail, to a few control sites the set names. It reads up to 64 KB of a page, to see whether the download goes on: usually about 2 MB in all, and a little over 3 MB when many sites need the bypass; in a network that Windows counts as metered it reads only the start of each page. When a download freezes, it may also ask up to three public pages, to learn whether your network carries a large answer at all: www.wikipedia.org, publicsuffix.org and curl.se. The names are first looked up through the DNS resolvers above. The first message of a connection may be cut in pieces the way the strategy being tried says. A network the app has met before is not checked unless you press Check, and no network is checked by itself more than once in 10 minutes. At most 4 connections at a time, 4 seconds for one to answer and up to 18 more for its page, 90 seconds for the whole check; the check stops when your network changes or the Bypass is turned off. The log says only how many were checked and how many opened, never a name or an address |
| Public DNS resolvers, a few well-known sites and speed-test files | Only when you run the network check or the speed test | Ordinary requests that tell what is reachable from your network and whether your PC's clock is right. The result stays on the PC |
| Your Mistgate panel, block reports | Only with "Help find blocks" switched on for that subscription (off by default), after a network check, and only if the panel's owner takes such reports | Which of **your own** servers answered and which did not: protocol, the server's address and port, a verdict, the handshake time. No site names, no address of yours, no keys |
| Your Mistgate panel, debug bundle | Only when you press send, after the app has shown you every line | Version, Windows build, the last network check and the app's log, with addresses, links and names removed |

## What stays on the PC

- Device keys, server credentials and subscription links: in a store that Windows encrypts for the service's own
  account.
- The app's log: no keys, links, server addresses, names of sites or of programs. You can clear it in Settings > Privacy.
- Your routes, lists and settings.
- The history of server changes for 7 days (`server-history.json`): the time, the names of the servers, the protocol and the reason. It is not sent anywhere.
- What the Bypass mode learnt (`bypass-memory.json`): a hash of the network, which strategy opened each part of a service on it and when, and your own sites under a salted hash (this hides them from a glance, it is not a lock: a name that can be guessed can be checked against it). A check writes there what it found open; what it found closed stays in memory until the network changes. A network not seen for 30 days is forgotten. It is not sent anywhere.

## Third parties

The app is built from open-source parts ([THIRD_PARTY.md](THIRD_PARTY.md)); none of them is given a way to report
anything. Whoever runs your VPN server sees what any VPN server sees: that you are connected, and the traffic that
leaves through it. That is their service, not this app; ask them for their own policy.

This program will not transfer any information to other networked systems unless specifically requested by the user
or the person installing or operating it, except for the update check, the list downloads, the sign-in check and the region and
tunnel checks described above. The update check can be switched off; the lists are downloaded for the Smart and Only
selected route modes and when you press Update in Routes (they have no switch of their own); the
region request goes away with a region set by hand; the tunnel check runs only while you are connected;
the sign-in check runs only after a failed connection and has no switch of its own.
