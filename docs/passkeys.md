# Passkeys

Sign in with a fingerprint, your face or the PIN of the device. It takes the place of the
password and of the [code](hardening.md#a-second-factor); both stay as they are.

[中文](zh/passkeys.md)

## Add one

1. Open **Account → Sign-in** and choose *Add passkey*. Give it a name.
2. Enter the password of your account, and a code if you have an app for that.
3. Follow the browser. It asks where to save the passkey: on this device, in a password
   manager, on a phone nearby or on a security key.

The sign-in page then has *Sign in with a passkey*. Nobody types a user name there. Where the
server asks [once more who you are](permissions.md), as before a new access token, it asks for the passkey first.
The password works there too.

- **Add a second one** on another device, or keep the password at hand. You can have 20.
- Remove it on the page and on the device. The sessions made with it end, and so do
  [terminals of the command line](command-line.md#leave-a-terminal-and-come-back) that were signed in from them.

## What it needs

| | |
|---|---|
| A domain name | not an IP address, and no Cloudflare quick tunnel, whose name changes |
| HTTPS with a certificate that the browser trusts | not the one that the server makes itself. [Two ways to have one](hardening.md#tls) |
| An address that the server knows | that of `--external-addr` or `--web-url`, or one under *Admin → Server settings → Addresses of the server*, with the port if it is not 443 |
| A browser | the desktop app has no passkeys. `platypus-cli` signs in through the browser, so there it works |

Behind a reverse proxy, set [`--web-url`](configuration.md) to the address that people open.

## Another domain

A passkey belongs to the domain name in the address bar. The browser offers it nowhere else, so
a false sign-in page gets nothing. It also means:

- **With several names**, add one for each. The list shows which passkey is for which name.
- **When the name changes**, the old passkeys stop working. Before the change, make sure that
  everybody knows their password. Then remove the old name from the
  [addresses of the server](agent-link.md#the-server-gets-a-new-address): as long as it is there and a second factor
  is required, a user without an app is still asked for a passkey there.

## With a required second factor

A passkey counts as one: it is something you have, and your fingerprint, face or PIN.

- Somebody with a passkey and no app cannot sign in with the password alone. The page asks for the
  passkey.
- After the last passkey is removed, the next sign-in starts with the setup of an app.
- Where no second factor is required, the password alone works as before. To have a
  code after it, set up the app too.

## Somebody lost the device

- With another passkey or the password, sign in and remove the lost one.
- Otherwise an administrator chooses *Remove passkeys* under **Admin → Users**. It removes all of that
  user and ends their sessions. Make sure who is asking, for example by calling them.
- For the last administrator, run `platypus-server user remove-passkeys NAME` on the server, with
  its configuration and account, for example after `docker compose exec platypus-server`.

## Somebody else had the account

A new password does not remove passkeys, and one of them may be from the other person.

- When you change your own password, look through the list of passkeys as well.
- An administrator who resets the password under **Admin → Users** can tick *Also remove the
  passkeys*. With a link, they work until the user sets the new password; to remove them at
  once, choose *Set a password myself*. The user can then add new ones.
- On the server: `platypus-server user set-password NAME --remove-passkeys`.

## Good to know

- The server keeps only the public key, so nobody can sign in with what is in its database or a backup.
- After [restoring a backup](backup.md), passkeys are those of the backup.
- With several replicas none can be added until all of them have v2.12.0.
- Adding, renaming, removing and signing in are in the [activity log](permissions.md).
