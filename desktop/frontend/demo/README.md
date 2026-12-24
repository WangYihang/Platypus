# The demo in the browser

The web UI as it is, on made-up hosts, without a server. `pnpm run build:demo`
writes static files to `dist-demo/`, for any folder of any website.

- `world/`: the hosts, with their files, disks, processes and services. All
  answers and all output of the terminal are computed from here.
- `api/`: the answers of the server, typed by the generated API schema. A
  request without an answer is refused, and noted in `window.unanswered`.
- `shell/`: the shell in the terminal.
- `install/`: what takes the place of `fetch`, `WebSocket` and the storage.
- `ui/`: the demo's bar and router, and the modules that `vite.demo.config.ts`
  puts in place of the product's.

The people, hosts and events, and which highlight is shown where, are in
`docs/design/browser-demo.md`.

To add a page: answer its requests in `api/`, name it in `ui/router.tsx` or
`ui/hostViews.tsx`, and add it to `PAGES` in `e2e/browser-demo/demo.spec.ts`.
In `e2e/`, `pnpm run browser-demo` tests the built files.

A frame with `sandbox="allow-scripts"` alone has no origin and may not load
modules from a server without CORS headers. For that,
`pnpm run build:demo --mode one-file` writes all code into one plain script,
about 2.5 MB compressed; pages are then not loaded one by one.
