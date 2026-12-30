# Come back to a terminal from the command line (#701)

**Status: built** in v2.13.0. It adds a client to [the shell that goes on](terminal-stays.md): the shell, its screen, its limits and its recording stay as they are.

## The commands

```console
$ platypus-cli terminal list
ID        HOST   CONTAINER  SHELL      TITLE         SINCE             ON A DEVICE
b71e90aa  db-2              /bin/bash  psql          2026-12-28 17:40  no, since 2026-12-28 18:05
8f3c21d0  web-1             /bin/bash  make release  2026-12-29 09:12  yes
c02d55f1  web-1  shop-web   bash       top           2026-12-29 10:01  yes

$ platypus-cli terminal attach 8f3c
Terminal 8f3c21d0, web-1. To leave it and let it go on, press Ctrl+] three times.
   … the screen as it is now, and the shell …
You left the terminal, and it goes on. To come back: platypus-cli terminal attach 8f3c21d0

$ platypus-cli terminal web-1 --keep
Terminal 41d7be02 on web-1. It goes on without you. To leave it, press Ctrl+] three times.

$ platypus-cli terminal end 8f3c
Ended terminal 8f3c21d0, web-1.
```

- **`terminal HOST` without `--keep` is as today**: the access token, no key to leave, and the shell ends with its connection. So a script that crashes leaves nothing behind.
- **An ID** may be cut short, as long as it fits one terminal. A host named `list`, `attach` or `end` is opened by its ID.
- `list` covers all projects, as the panel of the web UI does. `--json` gives the objects of the API. With none: *No open terminals.*
- **The texts above** go to stderr, before the terminal becomes raw and after it is as before.

| What ends `attach` or `--keep` | Said | Exit code |
|---|---|---|
| `exit` | nothing | that of the shell |
| Ctrl+] three times | as above | 0 |
| Another device takes it | *Another device has the terminal now, and it goes on. To take it back: …* It does not try again by itself. | 7 |
| The connection breaks, also after a sleep of the computer | *The connection broke, and the terminal goes on. To come back: …* | 6 |
| Ended elsewhere, or the access is gone | the reason, as today | as today |

A closed window, or a computer that is switched off, leaves the shell running too, and needs no key.

**The key.** The first two Ctrl+] are passed on at once, and a third within a second leaves. So nothing is held back and no key is lost for a program: vim and telnet use Ctrl+], tmux and screen Ctrl+B and Ctrl+A, bash Ctrl+P. `machinectl` does the same. A program may have asked for keys in the newer form (`CSI 93;5u`), which counts too.
When it leaves, the CLI also turns off what a program turned on in the user's terminal: the second screen, the mouse, the pasting marks, a hidden cursor.

**The other device.** The CLI attaches with `take=true` and a random `page`, as a second browser does. The browser then shows *This terminal is open on another device* with **Continue here**, and that takes it back. The web UI needs no change for it.

## How the CLI proves that a person signed in

`platypus-cli login` makes an access token, and those stay shut out. Instead a person signs in **for terminals**, the first time one of these commands needs it:

```console
$ platypus-cli terminal list
Your open terminals need a sign-in of their own.
Opening https://platypus.example.com/account/cli?for=terminals&name=platypus-cli+on+laptop
Code from the web UI of https://platypus.example.com: …
ID        HOST   CONTAINER  SHELL      TITLE         SINCE             ON A DEVICE
8f3c21d0  web-1             /bin/bash  make release  2026-12-29 09:12  yes
```

1. **The proof is the browser session.** Only it gets a code, never an access token. Password, second factor and single sign-on have happened there. Since v2.13.0 the page also [asks again who the user is](confirm-identity.md) before it gets a code, unless they just signed in. The code is the one of `login`: one use, 60 seconds, for this server only. Two operations of their own give and take it, so a code for a token is none for terminals, nor the other way.
2. **The CLI gets a terminal sign-in**, a third credential beside session and access token, with a prefix of its own. It opens these and nothing else: list, attach, end, open with `keep=true`, and its own sign-out. Every other route refuses it by default: the check of a token does not know the prefix, and only a route that says so (`ForTerminals`) asks another one. An operation has to say so as well. A shell that is opened with it needs `hosts:exec` as always.
3. **It ends like a browser session**: 24 hours after the last use, 30 days after the sign-in, and with everything that ends the sessions of a user, such as a new password or a closed account. *Account → Command line* lists these sign-ins, such as `platypus-cli on laptop`, each with **End**.
4. `logout` ends it with the access token. As between browsers, **a shell that was last used with it ends too**. If there are any, `logout` names them and asks first; not with `--yes`, nor without a terminal.
5. The CLI keeps it where the access token is: the key store, or else the file that only the user can read.

The sign-in must be of the same user as the profile, or the CLI refuses it. Without a person, as in a script or with `PLATYPUS_TOKEN`, these commands end with exit code 3 and say to sign in.

Not chosen: a scope for access tokens, which live for months and are made for programs; a full browser session in the CLI, which could change the account; a code each time, as three commands a minute would mean three codes; the password typed into the terminal, which passes by single sign-on.

## What changes

- **Server**: a sign-in for terminals is a session in `auth_tokens` whose ID has the prefix `ptm_`, so that all that ends sessions ends it too. A server before this version does not know the prefix and refuses it. A caller with it keeps terminals, as a session does; the rule for access tokens is not touched.
- **The list** gets `host`, the name, and `mine`, whether this sign-in had it last, and `title`, what the program set as the title of the window (one migration, 000163). The server's emulator can tell it; it is stored at most every 5 seconds, without control characters and at most 200 long. Only the user sees it, it is in no log, and it goes with the shell. Without one the column is empty.
- **SDK for Go**: `AttachTerminal` and `Keep` for a client that has a terminal sign-in. The CLI is built on it. The other SDKs do not get it: they are for programs.
- **Web UI**: the page `/account/cli` with `for=terminals` shows what the code is for, and has no choice of permissions. The same page gets the list of these sign-ins, as the web UI shows none of sessions today; the API has it (`GET /auth/sessions`).
- **The same as today**: 16 for each user (a 17th answers 409, and the CLI names `terminal end`), 24 hours without a device, one recording from start to end, `shell.attach` in the activity log when another sign-in takes it, and `sz` and `rz` cancelled in the CLI.
- **Guide**: `command-line.md`, `terminal.md` and their Chinese versions.
- **Tests**: the terminal sign-in at every route of the API (all but these refuse it), an access token at these (refused, as now), its end after each thing that ends sessions; browser → CLI → browser on one shell with one recording; the key, also split over reads; an old connection that breaks.
