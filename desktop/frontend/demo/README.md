# The demo in the browser

The web UI as it is, on made-up hosts, without a server. `pnpm run build:demo`
writes static files to `dist-demo/`, for any folder of any website.

- `world/`: the engine: hosts with their files, disks, processes and services.
  All answers and all output of the terminal are computed from here. It knows no
  name and no event. `live.ts` has what goes on while the page is open, and
  `systems/` what differs between Linux, Windows and macOS, `distributions/`
  what differs between those of Linux, and `parts/` what worlds share: a
  database, a file server with its backup, an online shop with a release.
- `worlds/`: the data, a folder for each world. `world/contract.ts` says what a
  world has. English opens `shop`, Chinese opens `group`, and only the one that
  is chosen is loaded. Another language starts the demo again, after a question.
- `api/`: the answers of the server, typed by the generated API schema. A
  request without an answer is refused, and noted in `window.unanswered`.
- `shell/`: the shells in the terminal: bash and zsh, and a small PowerShell.
- `install/`: what takes the place of `fetch`, `WebSocket` and the storage.
- `ui/`: the demo's bar and router, and the modules that `vite.demo.config.ts`
  puts in place of the product's.

The people, hosts and events, and which highlight is shown where, are in
`docs/design/browser-demo.md`.

To add a page: answer its requests in `api/`, and add it to `PAGES` in
`e2e/browser-demo/demo.spec.ts`. `task e2e:browser-demo` builds the files and
tests them.

`world/distributions/vulnerabilities/` has the real known vulnerabilities of the
package versions in the lists beside it. `make/make.py` writes it with the
comparison of the server; run it after a change to the lists of Debian, Ubuntu
or Rocky Linux.

`worlds/*/files-01.pdf` is the report on that host as the server makes it.
`node demo/make/pdf.mjs` writes both again. `api/catalog/plugins.json` has the plugins
of the server; `node demo/make/plugins.mjs` writes it.

`api/catalog/` has the permissions, roles and settings of the server, as its
migrations and `internal/settings` have them.

A frame with `sandbox="allow-scripts"` alone has no origin and may not load
modules from a server without CORS headers. For that,
`pnpm run build:demo --mode one-file` writes all code into one plain script,
about 3 MB compressed; pages are then not loaded one by one.
