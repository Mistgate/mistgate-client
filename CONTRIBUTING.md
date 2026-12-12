# Contributing

Thanks for wanting to help. This is a VPN client: part of it runs with system rights and all of it sits between a
person and a network that may be hostile, so changes are reviewed slowly and in small pieces.

## Before you start

For anything larger than a fix, open an issue first and say what you want to change. It saves you from writing
something that cannot be taken in.

Security problems do not go into public issues: use "Report a vulnerability" on the repository's Security tab.

Never put real subscription links, server addresses, domains, keys or logs with them into issues, pull requests,
commits or tests. Use `example.com`, `192.0.2.0/24`, `2001:db8::/32`.

## Pull requests

- **Small, one topic each.** A rough limit is 500 changed lines of code, tests aside. A large piece of work comes as a
  series of pull requests that each build and pass on their own.
- **No refactoring mixed with behaviour.** Moving or renaming code is one pull request, changing what it does is
  another.
- **Windows behaviour stays as it is** unless the change is the point of the pull request and its description says so.
  Code shared between platforms counts: say what changes for Windows, even if the answer is "nothing".
- **Tests.** New behaviour and fixed bugs come with tests. `go vet ./...` and `go test ./...` in `core/`,
  `pnpm exec tsc --noEmit` in `ui/`, `cargo check --locked` in `ui/src-tauri/` must pass; CI runs them on Windows and
  the service's packages on macOS as well.
- **Say how it was checked** on a real machine: system and version, which protocols, what you looked at. "Works for
  me" without that is not enough for anything that touches the network.
- **No tool leftovers**: editor and agent folders, code indexes, plans written for an assistant, local notes, build
  output.
- **New dependencies** are discussed first: what for, its licence, what the alternative is.
- **Based on the current `main`**, commit messages in English, one line saying what changed, in the style of
  `git log --oneline`.

## Parts that need the maintainer

`.github/CODEOWNERS` lists them: the service and its IPC (who may give it commands), the kill switch, the network
layer and tunnel engines, updates and signing, CI. Changes there are welcome but get a separate, stricter review;
keep them apart from everything else.

These stay with the maintainers and are not accepted in pull requests: code signing and notarization, the release
builds and their publication, the update signing key and the public key in `ui/src-tauri/tauri.windows.conf.json`, CI secrets.

## Licence and sign-off

The project is under AGPL-3.0 (`LICENSE`); your contribution is taken under the same licence. Every commit carries a
sign-off line (`git commit -s`), by which you state the
[Developer Certificate of Origin 1.1](https://developercertificate.org/): you wrote the change or otherwise have the
right to submit it under this licence. If you write code as part of your job, make sure your employer lets you
contribute it.

Before your first pull request is merged, sign the [Contributor License Agreement](CLA.md): you keep the copyright in
your work and give the project a licence to use it, including under other licences later. A bot comments on your pull
request with the link; you sign by replying with the sentence it gives, once for all your contributions to this
repository.

- The required status is `cla`. It covers whoever opened the pull request, the author of every commit and its committer
  (GitHub's own web-flow account as committer is not counted). A commit whose author or committer email is not linked
  to a GitHub account cannot be signed for: add the email to your account or commit with a linked one, then push again.
- To sign, reply on the pull request with exactly `I have read the CLA Document and I hereby sign the CLA` and nothing
  else. It is recorded by GitHub account id in `signatures/cla.json` on the `cla-signatures` branch.
- Reply `recheck` to run the check again. A first-time contributor's check waits for a maintainer to approve the
  workflow run; `recheck` starts it without that.
- The maintainers and bots who need not sign are the logins in the repository variable `CLA_ALLOWLIST`.
- The code is `tools/cla` (Go, standard library only); the workflows are `cla-request.yml` and `cla.yml`. The check runs
  from the default branch, never checks out the pull request and does not use `pull_request_target`.

Code copied or adapted from another project is named in the pull request, with its licence, and keeps its notices.

## Code written with AI tools

Allowed, and it must be said: note in the pull request which parts an assistant wrote. You answer for such code as
for your own - you have read it, you understand it, you tested it, and the sign-off covers it.
