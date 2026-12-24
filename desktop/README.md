# Platypus Desktop + standalone Web UI

`frontend/` is the one React app of Platypus. It is built three ways, with
the same code in each:

- **In the server**: `platypus-server` serves it at its own address. This is
  the complete one.
- **Desktop** (Wails v2): a native window with the UI inside,
  `desktop/build/bin/<name>` after `task desktop:build`.
- **Standalone**: a static bundle (`desktop/frontend/dist-web/`) for any
  static host.

## What the desktop app and a standalone UI cannot do

- **Terminals and live updates.** The server takes WebSockets only from pages
  it served itself, unless it runs with `--dev`. A terminal says so and names
  the address to open in a browser. Lists still refresh, by asking again.
  Ways to change this: [`docs/design/desktop-origin.md`](../docs/design/desktop-origin.md).
- **A self-signed certificate** (desktop app). A browser lets you accept it;
  the window does not, so signing in fails. Give the server a certificate the
  system trusts.
- **Downloads on macOS** (desktop app) are not expected to work; nobody has
  tried yet. On Linux the app asks where to save.
- **Updates** (desktop app). There is no updater: install the new release.

An `https://` page cannot call an `http://` server, so a standalone UI and its
servers must both use HTTPS, or both HTTP.

The sign-in is kept in the `localStorage` of the browser or window, not in the
keychain of the system.

## Layout

```
desktop/
├── main.go            # opens the window with frontend/dist inside
├── internal/page/     # answers every page address with index.html
├── frontend/
│   ├── src/pages/     # one folder per page
│   ├── src/platform/  # calls to the server, and the few desktop-only lines
│   └── package.json
└── wails.json
```

The Go side does nothing but show the window: the UI talks to the server by
`fetch` and WebSocket, as in a browser.

## Develop

Run these from the repo root. `task` is [Task](https://taskfile.dev):
`scripts/task` runs the pinned version (see CONTRIBUTING.md).

Desktop (Wails):

```bash
task desktop:deps         # one-time: install Wails CLI + pnpm packages
task desktop:dev          # hot-reload dev mode
```

Web UI:

```bash
task build -- ts          # builds desktop/frontend/dist-web/
task web-ui:serve         # serves dist-web/ at http://localhost:7777
```

On Linux, install the WebKit/GTK dev libs first:

```bash
sudo apt-get install -y libwebkit2gtk-4.1-dev libgtk-3-dev pkg-config build-essential
```

`task desktop:build` passes `-tags webkit2_41` so Wails uses the webkit2gtk-4.1 bindings
(the only version shipped on Ubuntu 22.04+ / Fedora 37+ / Debian 12+). Override
via `task desktop:build WAILS_TAGS=""` if you're on an older distro that still
ships webkit2gtk-4.0. macOS / Windows ignore the tag.

## Test

```bash
task test -- desktop ts   # Go and frontend unit tests
task check                # also builds the frontend for the desktop app
```

## Build

You need Node 22+, what `wails doctor` asks for, and the WebView of the system:
webkit2gtk-4.1 on Linux, WebView2 on Windows, WKWebView on macOS.

```bash
task desktop:deps         # one-time: install Wails CLI + pnpm packages
task desktop:build        # wails build -clean → desktop/build/bin/<name>
```

`wails build` produces a single ~10 MB native binary for the current
platform. Cross-platform builds need the appropriate toolchains; for
release-ready installers (DMG, MSI, AppImage) use `wails build` flags
documented at https://wails.io/docs/reference/cli.

## Connect to a server

Start the app, enter the address of the server, and sign in with your user
name and password. More servers can be added on the **Servers** page.
