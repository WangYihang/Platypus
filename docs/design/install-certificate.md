# The install command checks the server (#709)

**Status: proposed.** Nothing is built. The pictures are of the real web UI with made-up data and a throwaway change.

**In short.** The install command carries the certificate that the server is checked with. With another certificate nothing is
downloaded and nothing runs, and the one-time link does not reach the wrong server. *Skip TLS verification* starts off for everybody.

## Today

A server with a public certificate is checked. A server that made its own certificate is not: the page suggests `-k`, as a new host
cannot know that certificate ([how it is chosen](../agent-link.md)). The script holds the SHA-256 of the program, and the key of the server.
So all depends on the first download, of the script. Commands that go through another host carry the CA already and never skip the check.
**This design does the same for all commands.**

## What a person sees

| Picture | Shows |
|---|---|
| Command: [wide](install-certificate/1-command-1440.webp), [narrow](install-certificate/1-command-390.webp) | What the command has with it, and the fingerprint, to compare with that in the browser or in the log of the server. The switch is folded away |
| Check would fail: [wide](install-certificate/2-expired-1440.webp), [narrow](install-certificate/2-expired-390.webp) | The certificate has expired: what to do first, and when skipping is needed |

With a public certificate the command stays as short as it is, and the page as it is. The command is long otherwise: 1.0 kB with the CA that the server makes.
The box scrolls; the button copies all of it.

On the host, if the certificate is another one:

```
curl: (60) SSL certificate problem: unable to get local issuer certificate
platypus: this is not the certificate that the command was made for. Nothing was run.
```

The final text adds what to do: make a new command if the certificate was changed; if not, somebody may be in between.

## The certificate, not its fingerprint

| Way | For | Against |
|---|---|---|
| **The CA in the command** (`--cacert`) | Works with the oldest tools. No `-k` anywhere. Stays valid when the server renews its certificate. Built and tested for commands through hosts | Longer: 0.6 kB, or about 2 kB for a CA with an RSA key |
| Fingerprint of the key (`curl -k --pinnedpubkey`) | Short | curl 7.39 and newer: not CentOS 7. Knows only the key of the certificate itself, which is new at each renewal, so commands break. `-k` stays in the command |
| Fingerprint of the CA: fetch the CA without a check, compare, then go on | Short, any tool | Two downloads, needs `sha256sum` or the like, `-k` in the command. A mistake in the comparison is not noticed |

The fingerprint of the issue is on the page, for people. The command has the whole certificate, for the tools.

### Tried

In containers, against a server with a certificate as Platypus makes it, an impostor with a CA of the same name, and a server whose certificate
was renewed. "Ran" means that the script ran.

| Tool | Right | Impostor | Renewed |
|---|---|---|---|
| curl 7.19 (CentOS 6), 7.29 (CentOS 7), 8.5 | ran | refused | ran |
| GNU wget 1.21 | ran | refused | ran |
| PHP 8, Ruby 3.3 | ran | refused | ran |
| curl 8.5 with `--pinnedpubkey` | ran | refused | **refused** |
| wget of BusyBox 1.36, also in Alpine 3.20 | refused | refused | refused |

The impostor never saw a request, so not the link either.
The wget of BusyBox has no option for a CA and stops. The page says so beside *wget*, and names curl.

Not tried yet, first thing when building:

| | Expected |
|---|---|
| curl of macOS | It cannot read some certificates that sign themselves, as the code notes. The script tries further tools; the command has to do so too, with Python if it is there |
| Python 3 | The option exists (`cafile`) and the install script uses it. My test certificate lacked a field that Python 3.13 wants; those of Platypus have it |
| `fetch` of FreeBSD, `ftp` of OpenBSD and NetBSD | The script uses their options for a CA already |
| Windows PowerShell 5.1 | See below. `task` has a Windows machine for it |

### Windows

PowerShell 5.1 has no option for a CA. The install script has a small compiled class that accepts a certificate only if the system or the given CA
vouches for it, and only for the right name. The command gets the same class and the CA. It has to stay without `$` and `"`, so that it can be
pasted into `cmd.exe`, and below the 8191 characters of `cmd.exe`; I expect 2 to 3 kB. PowerShell 7 does not use that class: it gets
`-SkipCertificateCheck` today, and needs a way of its own, or the page offers only 5.1, which every Windows has. **I recommend the latter.**

## Before the first byte runs

1. The tool compares the certificate and the name. If that fails, it sends nothing.
2. The script goes into a file, and starts only when it is complete. Today it goes straight into `sh`, which also runs half of it.
3. The script downloads the program, with the same certificate, and compares its SHA-256 before it runs it. As today.
4. The agent connects and checks the key of the server from the script. As today.

## Which certificate the command gets

The server connects to the address in the command, as today, and looks at what it is shown.

| What is there | Command |
|---|---|
| Public certificate | As today: no certificate in it, the system checks |
| Made by the server | The CA of the project, valid for ten years. The certificate is renewed below it without a new command |
| From a private CA, on the server or on a proxy in front | That CA: the last certificate shown, or the one the system of the server found. Today a private CA that only the server knows counts as trusted, and the command fails on hosts that do not know it. The built-in list of public authorities decides instead |
| The server does not reach that address | Its own CA, or that of the system: the command tries both, both with the check |
| Expired, or for another name | The command would fail. The page says what is wrong. **Skipping is for these**, and for a proxy whose CA the server cannot get |

A public certificate on a proxy can change its authority at any time without a new command, as nothing of it is in the command.

If the CA changes, unused commands stop working, with the message above. The one-time link is not used up by that.

## Join keys, and installing through another host

- **Through another host**: as it is. It gets the same message for a wrong certificate, and the script as a file.
- **Join keys**: nothing to do. They hold the key of the server, and the agent has to be on the host already.
- **Offline bundle**: the same certificate in the command. The key of the server is in it already.

## What stays

- **After an upgrade everything works as before.** Commands that were given out keep working. The API keeps `install_commands` and
  `install_commands_strict`; the second one gets the certificate. `skip_tls_verify` is always `false`, so what uses it gets the checked command.
- Installed agents are not touched.

## What it does not protect from

- A server that was taken over. It makes the command.
- A web UI that is itself opened without a check: who is in between there can change the command. Compare the fingerprint with
  `ingress_tls_cert_fingerprint` in the log of the server. That line gets the fingerprint of the CA too.
- Copying the command through a place that others can change, or read: the link in it works once.

## Tests

- The table above, as a test with containers: every tool, with the right, the wrong, the renewed and the expired certificate. The wrong server must
  get no request.
- PowerShell 5.1 on Windows, also pasted into `cmd.exe`. macOS by hand, if there is no machine for it.
- The page: the switch is off in every case.

## Size

| Part | Days |
|---|---|
| Commands for all tools, message, script as a file | 2 |
| Windows | 1 |
| Finding the CA: proxy, private CA, address out of reach | 1 |
| Web UI, guide in both languages, tests | 2 |

## Questions for the owner

| | Recommendation |
|---|---|
| 1. The whole certificate in the command, or a fingerprint | The certificate: old tools, and renewal |
| 2. *Skip TLS verification*: remove it, or keep it folded away | Keep it, off, with the cases it is for |
| 3. PowerShell 7 as a choice of its own | Drop it from the page. 5.1 is on every Windows |
