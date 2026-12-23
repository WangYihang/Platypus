# Notifications with the browser closed (web push, #442)

**Status: proposed.** Today a browser tells of hosts that come online only
while a Platypus tab is open. Web push also does when none is. A channel
belongs to a project; this belongs to a person and a browser.

| How the UI is reached | Web push |
|---|---|
| `https://` with a certificate the browser trusts (Caddy profile, own CA) | yes |
| `https://` with the server's self-signed certificate, warning clicked away | **no**: Chromium refuses the service worker (tried). Firefox and Safari: expected, not tried |
| `http://` | no, except `http://localhost` |
| iPhone, iPad | from 16.4, after "Add to Home Screen"; needs a manifest and icons, which we lack |
| Desktop app; server without internet | no |

**So a fresh installation, with its self-signed certificate, cannot use it.**
The switch is then disabled and says why, with a link to the reverse proxy
docs. Notifications with an open tab stay as they are.

**What is told.** Under Preferences, Notifications, per browser: hosts
online, hosts offline, new alerts from a severity on. All off at first, for
every project the person may read. Permissions are checked **when sending**,
with the check of the lists: project, `hosts:read`, and the permission of the
alert's kind. Losing access stops the next message.

**What a push contains.** It is encrypted for the browser (RFC 8291), so
Google, Mozilla, Apple or Microsoft cannot read it. They see the server's
address, the subscription, the time and the length; all are padded to one
size. But it shows on a **locked screen**. Hence only kind, count, rule,
severity, host and project name, and the path to open. No IP addresses,
accounts, locations or alert titles, which contain them (decision 2).

**The key (VAPID).** One P-256 pair per installation, in a table with one
row, made when the first browser subscribes and read by all servers. The
private key is encrypted with the CA KEK. Subscriptions are tied to it: if
the KEK is lost, a new pair is made, the old subscriptions are deleted, and
each browser subscribes again when the UI is next opened there. Its contact
(`sub`) is the origin of `--web-url`, never a person's address.

**Subscriptions.** Table `push_subscriptions`: user, login session, endpoint
and its two keys (encrypted), a hash of the endpoint (unique), choices, last
success and error. `GET`, `PUT`, `DELETE /api/v1/me/push_subscription` and a
test: only for oneself, from a browser session and not an access token, at
most 10 per person, in the activity log without the endpoint. Another person
who signs in to the same browser replaces it. It ends with logout, a revoked
session, a disabled user, the switch, or 404 or 410 from the push service.

**Sending**
- The browser names the endpoint, so a user could make the server post
  anywhere. Only the push services of Chrome, Edge, Firefox and Safari are
  accepted (host names to be confirmed with real browsers), over https and
  the address checks of channels. `--alert-channel-proxy` applies (`webpush`).
- Notices are written in the transactions of the channel notices and claimed
  the same way, so one server sends each.
- At most one push per browser in 30 seconds; what came together is one text
  ("12 hosts offline"). After an hour a notice is given up, by us and by the
  push service (`TTL`). 429 waits for `Retry-After`.
- Encryption with Go's standard library, about 150 lines, tested with the
  example of RFC 8291. No new module.
- `/sw.js` only shows the message and opens its path on the same origin. It
  caches nothing. An open tab leaves showing to it, so nothing shows twice.

## Decisions

1. **How long after the UI was last used?** A session ends after 24 hours
   without use, so over a weekend push would too. Recommended: until the
   session's hard end (30 days), logout or revocation. Push gives no access,
   but its texts go on for that time.
2. **Contents.** The issue asks for user, IP and location, as in the open
   tab. Recommended: without them, as above.
3. **Alerts too,** or only hosts coming online, as in the issue?
   Recommended: online, offline and alerts.
4. **iPhone:** manifest and icons now or later? Recommended: now, it is small.
5. **Worth it?** ntfy, Gotify, Bark and Telegram channels already push to
   phones, also from a self-signed server. This adds the browser without
   another app, only with a trusted certificate. Recommended: yes, at low
   priority.

Tests use a fake push service; real ones need a person with a browser.
