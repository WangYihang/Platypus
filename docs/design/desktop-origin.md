# Terminals in the desktop app: where its page comes from

Status: for the owner to decide. Nothing here is built.

## The problem

The desktop app (`desktop/`) has the web UI inside and shows it at
`wails://wails` (Linux, macOS) or `http://wails.localhost` (Windows). The server
takes a WebSocket only from a page it served itself
(`internal/api/ws_origin.go`), so the app has no terminal and no live updates.
Requests other than WebSockets work. A standalone web UI on another host has
the same limit.

The check is a second lock. The first is the sign-in token, which a page of
another origin cannot read. The check matters if a token is ever sent without
the page having it, or leaks to a page.

## The choices

| | (a) Two origins built in | (b) A setting | (c) The window shows the server's own UI |
|---|---|---|---|
| Change in the server | One line and a test, on every server | A setting (list of origins, empty by default), its docs and tests | None |
| Change in the app | None | None | A start page with the servers, a menu to go back to it; the UI inside goes away |
| Terminal works | With every updated server | Only where an administrator set it | With every server, old ones too |
| Standalone UI on another host | No | Yes | No, and not needed: the server has one |
| App and server of different versions | Can disagree | Can disagree | Cannot: the UI is the server's |
| Self-signed certificate | Refused | Refused | Refused by the window; works through a proxy in the app, see below |

What could go wrong:

- **(a)** Every server trusts two more origins that nobody at that server chose.
  A web site cannot take `wails://wails`. `http://wails.localhost` is the user's
  own computer: a program that runs there could serve a page at it. Any other
  Wails app has the same two origins.
- **(b)** The app is broken until somebody finds the setting, and a list that is
  too wide (`*`) takes the check away. An administrator has to choose that.
- **(c)** The app shows whatever the server sends, as a browser does. The page
  must not reach anything on the computer. That is so today: the app gives the
  page no functions of its own. The UI needs a server that has it built in;
  released servers do.

## Does (c) work with Wails?

Tried with Wails v2.17.3 in a real window on Linux (WebKitGTK), with a small app
of about 60 lines. Windows and macOS were read, not run.

| Question | Result |
|---|---|
| Go from a start page in the app to the server's UI | Works |
| WebSocket from there | Accepted; from the app's own page the same server refused it |
| The sign-in is kept | `localStorage` of the server's address stays from one start of the app to the next, one for each server |
| Go back to choose another server | Works, from the Go side (a menu entry), whatever page is shown |
| Links that open a browser | Do nothing by default: Wails does not take messages from another origin. Work when the app allows them (`BindingsAllowedOrigins`); the UI must send the message itself, as Wails' own script is not on that page |
| Self-signed certificate | WebKitGTK shows "Unacceptable TLS certificate" and no way past it. Wails has no option for it |

A certificate the system does not trust needs one more part: the app listens on
`127.0.0.1`, passes everything on to the server, and compares the certificate
with the one the user accepted the first time. Tried too: page and WebSocket
work against a self-signed server, and the server needs no change, because page
and WebSocket have the same address. It costs about 30 lines, a port that stays
the same for each server (the sign-in is kept by address), and a question to the
user when the certificate is new or changed. It can come later; without it,
(c) is no worse than today.

Not known until somebody runs it: whether macOS shows an `http://` server on
another computer (App Transport Security may need an entry in `Info.plist`), and
downloads there. Both are the same question for (a) and (b).

## Recommendation

(c), without the proxy at first. It leaves the check in every server as it is,
ends the differences between the versions of app and server, and takes the UI
out of the app. What is left of the app is a window, a list of servers and a
menu entry.

(b) only if a standalone UI on another host is wanted with terminals. (a) is the
least work, but it is the one that changes every server for the sake of one
client.

With (c), `desktop/internal/page`, `src/platform/desktop.ts` (its message to
open links moves into the shared UI) and the desktop build of the frontend go
away.
