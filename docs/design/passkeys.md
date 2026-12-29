# Sign in with a passkey (#699)

**Status: built, for v2.12.0.** It continues [the second factor](second-factor.md). For users: [the guide](../passkeys.md).

**In short.** *Account → Sign-in* gets a list of passkeys, and the sign-in page a second button. A passkey takes the
place of the password and the code. Password, codes and recovery codes stay as they are.

## What a person sees

The pictures are of the real web UI, with a simulated authenticator.

| Picture | Shows |
|---|---|
| Sign-in: [wide](passkeys/1-sign-in-1440.webp), [narrow](passkeys/1-sign-in-390.webp) | The button below the password. It is there only if a passkey exists for the name in the address |
| Settings: [wide](passkeys/2-settings-1440.webp), [narrow](passkeys/2-settings-390.webp) | Name, added, last used; rename and remove |
| Adding: [wide](passkeys/3-add-1440.webp), [narrow](passkeys/3-add-390.webp) | The name, prefilled with the system. Then the usual question for password and code, then the browser's own dialog |
| IP address: [wide](passkeys/4-ip-address-1440.webp), [narrow](passkeys/4-ip-address-390.webp) | Why it is not offered, and a link to the guide |
| Certificate: [wide](passkeys/5-certificate-1440.webp), [narrow](passkeys/5-certificate-390.webp) | The same, with the certificate that the server made itself |
| Confirming: [wide](passkeys/6-confirm-1440.webp), [narrow](passkeys/6-confirm-390.webp) | The question for the password, with the passkey as another answer |
| Password alone: [wide](passkeys/7-password-is-not-enough-1440.webp), [narrow](passkeys/7-password-is-not-enough-390.webp) | A second factor is required, and the user has a passkey but no app |
| Removing the last: [wide](passkeys/8-remove-the-last-1440.webp), [narrow](passkeys/8-remove-the-last-390.webp) | What follows where a second factor is required |
| Administrator: [wide](passkeys/9-administrator-1440.webp), [narrow](passkeys/9-administrator-390.webp) | Removing all passkeys of a user |
| Resetting a password: [wide](passkeys/10-reset-password-1440.webp), [narrow](passkeys/10-reset-password-390.webp) | The passkeys of the user can go with it |

A user has at most 20. One that was made for another name is in the list too, with that name.

## Library

[`go-webauthn/webauthn`](https://github.com/go-webauthn/webauthn) v0.18.2, BSD-3-Clause. It adds 7 modules to the
server (BSD, MIT, Apache-2.0) and 2.1 MB to 92.7 MB. It takes a challenge of ours and needs no store of its own.

| Instead | Why not |
|---|---|
| Own code on the standard library, about 200 lines | No dependency, but a mistake there lets somebody in, and only we would read it |
| `duo-labs/webauthn`, `fxamacker/webauthn` | Last changed in 2022 and 2020 |
| `egregors/passkey`, `pomerium/webauthn` | The first is built on the same library; the second has no released version |

The web UI needs no package: the browser API and about 1 kB of code.

## Which name a passkey belongs to

The relying party ID is **the host name in the address bar**, without the port. Each passkey keeps it (`rp_id`).

- The origin that the browser signs must be `https://` and an address that the server knows, with its port:
  `--web-url`, `--external-addr` or an entry of [`server.addresses`](server-addresses.md). The same rule holds for adding
  and signing in. `Host` and `X-Forwarded-*` decide nothing, so a reverse proxy needs only the right `--web-url`.
- **Several addresses**: a passkey for each name. A shared parent domain would let its other hosts ask for them, and
  related origins need the old name to go on answering.
- Not offered: an IP address, a quick tunnel (its name changes), an address the server does not know, and the
  certificate that the server made itself. For any other certificate that the browser refuses, its error is shown.
- `localhost` works with `--dev` only, for the tests.

## What it counts for

- **User verification is required** and checked by the server, so a passkey is something one has and a fingerprint, face or
  PIN. It counts as password and second factor.
- **Requiring a second factor** is met by the session: one from a passkey is not asked for more. *Who has none* counts
  users with neither app nor passkey. Where it is required, a user with a passkey but no app who types the password is
  asked for the passkey (`second_factor_required`, method `passkey`), not sent to the setup page.
- Where it is not required, the password works as today. Whoever wants a code after it sets up the app too.
- **Resident keys are required**, so nobody types a user name. The user handle is the random user ID. Attestation is not
  asked for: every kind of authenticator is welcome. Synced passkeys are too.
- If an authenticator has a counter and it does not grow, the sign-in is refused.

## Adding and removing

- Both ask for password and code again, as [changing the app](second-factor.md#sessions-tokens-and-other-ways-in) does. A
  passkey answers that question too, here and everywhere it is asked. Renaming does not ask.
- Only a browser session can do it, no access token. Somebody who must set up a second factor first gets the page with the app, as today.
- Removing one ends the sessions made with it, except the present one, and every [sign-in for terminals](terminal-cli.md) that they gave, also after they ended. A new password ends sessions, as today; passkeys
  stay, and the page lists them.
- **Administrator**: *Admin → Users → Remove passkeys*, with the rules and the reminder of *Remove second factor*. It removes all of a user and ends their
  sessions. For the last administrator: `platypus-server user remove-passkeys NAME`. Deleting a user deletes them.

## Server

```sql
CREATE TABLE user_passkeys (
    id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    rp_id TEXT NOT NULL, name TEXT NOT NULL, credential TEXT NOT NULL, -- public key, flags, counter: no secret
    created_at_ms BIGINT NOT NULL, last_used_at_ms BIGINT NOT NULL DEFAULT 0
);
CREATE TABLE used_challenges (hash TEXT PRIMARY KEY, expires_at_ms BIGINT NOT NULL);
```

`passkey_sessions` says which session came from which passkey.

- **Several replicas.** A challenge is 16 random bytes, its end after 5 minutes and a MAC over these, the purpose, the name and,
  except at sign-in, the session. The key comes from the KEK, so any replica can check one that another made, and asking
  for one writes nothing. A used one is stored with the new session, passkey or confirmation in one transaction, so it works once.
- **Rolling upgrade.** None can be added until every replica knows them (`FormatPasskeys`).
- **Limits.** Failures count in the 60 a minute of an address. They lock no user name, and the locks of passwords and codes do not
  stop a passkey.
- **Activity log.** `user.login` with method `passkey` and its name; `user.login_failed` with `unknown_passkey` or `wrong_passkey`;
  `user.passkey_add`, `_rename`, `_remove`; `user.passkeys_remove` by an administrator or the command.
- **After a restore** passkeys are those of the backup: newer ones have to be added again, removed ones removed again.
- **A new domain** ends them, and going back to the old name brings them back. Before the change everybody needs a working
  password; afterwards they add new ones. The guide says so, and so does *Server settings → Addresses* before the first name changes.

## Web UI and desktop app

- **First load**: unchanged. It is 279.1 kB with and without passkeys, as sign-in and account are pages of their own; the
  limit in the repository is now 295 kB. The code of the ceremony is loaded with the first click.
- **Desktop app**: not offered. Its page comes from `wails://`, which is no name of the server. The same goes for a web UI on another host.
  The [other origin](desktop-origin.md) would allow it only where the window itself supports passkeys. The CLI signs in through the browser, so it works there.

## Checked and assumed

| Checked | How |
|---|---|
| IP address and foreign relying party ID are refused, no API over plain HTTP, `localhost` works | Chromium 159, virtual authenticator |
| Size, modules and licences of the library | Two builds of the server |
| Size of the first load; pictures | Two builds of the web UI; a running server |

| Assumed | Until |
|---|---|
| Chromium refuses a certificate that was clicked away. It has a message for that, but a headless run neither showed it nor worked, and with a virtual authenticator it was accepted | Tried by hand |
| Firefox and Safari behave alike; Windows Hello, iCloud and Android work | Tried on devices |
| WebKitGTK has no finished support (its bug 205350 is open), WebView2 has, WKWebView needs an entitlement of Apple | Only if the desktop app changes its origin |

Tests: the server with an authenticator in Go, on both databases: wrong origin, name, challenge used twice or on two replicas, no user
verification, a removed passkey. One browser test adds one and signs in.
