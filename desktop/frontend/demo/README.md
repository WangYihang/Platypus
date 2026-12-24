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

To add a page: answer its requests in `api/`, name it in `ui/router.tsx` or
`ui/hostViews.tsx`, and add it to `PAGES` in `e2e/browser-demo/demo.spec.ts`.
In `e2e/`, `pnpm run browser-demo` tests the built files.

A frame with `sandbox="allow-scripts"` alone has no origin: the web server must
then send `Access-Control-Allow-Origin: *` for the scripts and fonts.
