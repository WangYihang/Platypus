# Contributing

Thanks for looking. This file covers the parts that aren't obvious from
reading the tree: which checks gate a change, how the repo is laid out,
and what a reviewable pull request looks like here.

Setup and build instructions live in the [README](./README.md#build-from-source).
Builds, tests and checks run through [Task](https://taskfile.dev) and
`Taskfile.yml`: `scripts/task --list` lists every task. `scripts/task`
runs the pinned Task version (an installed `task` of that version, or
one it builds once with `go install`); `go run
github.com/go-task/task/v3/cmd/task@v3.55.0 <args>` works too, and
`go install github.com/go-task/task/v3/cmd/task@v3.55.0` gives you a
plain `task`. The commands below write `task` for either.

The verbs — `build`, `dev`, `test`, `lint`, `fmt`, `check`, `gen`,
`plugins`, `image`, `release`, `clean` — each cover Go, the frontend,
the website and the plugins. Arguments after `--` narrow any of them
to some scopes, e.g. `task test -- go`, `task lint -- ts docs`;
`task --summary <verb>` lists a verb's scopes.

## Before you open a pull request

Install the git hooks once:

```bash
pip install pre-commit   # or: pipx install pre-commit
task hooks:install
```

They run `gofmt`, `goimports`, `go mod tidy`, `golangci-lint`,
`oxlint` on the frontend, and the complexity ratchet. `task hooks:run`
runs them against the whole tree instead of just your staged files.

`task check` runs everything below (plus a vulnerability scan) and is
the gate to run before pushing. Or, for whichever part you touched:

| You changed | Run |
| --- | --- |
| Go (server / agent / CLI) | `task test -- go` — race detector on |
| Go lint | `task lint -- go` |
| Go for one system or processor, a dependency, `.goreleaser.yaml` | `task build:targets` — compiles for every platform of a release |
| Function complexity (Go, TS, Rust) | `task complexity:check` |
| Desktop Go | `task test -- desktop` |
| Frontend | `task test -- ts` and `task lint -- ts` |
| Plugins (Rust) | `task test -- rust` and `task lint -- rust` |
| Website, `docs/` | `task lint -- docs` |
| Python client | `task lint -- python` and `task test -- python` (need Python 3.11 and Java 11) |
| Anything user-visible | `task e2e:run` |
| A page shown in `docs/screenshots` | `task e2e:screenshots`, look at the images and commit them |
| Release packaging | `task desktop:package-test` |
| Protobuf | `task gen -- proto`, and commit the regenerated files |
| Swagger annotations | `task gen -- swagger`, and commit `docs/swagger.{yaml,json}`; then the Python client's checks |
| Config options | `task gen -- config`, and commit `docs/configuration.md` |

CI runs the same things. Nothing here needs credentials or a network
service — the e2e suite spins up its own servers and agents.

## What the linters are set to catch

Both linters are deliberately tuned to "real bugs, not style nits", and
both configs say why in comments. Read them before adding a suppression.

**Go** — `.golangci.yml`. `govet`, `staticcheck`, `ineffassign`,
`unconvert`, `unused`, `errcheck`, `misspell`, `gosec`. Three gosec
rules are off repo-wide with reasons in the config; everything else it
reports is either fixed or carries a `//nolint:gosec` naming the rule
and the justification. If you need a new suppression, write the reason
— `//nolint` with no explanation will be asked about in review.

**Frontend** — `desktop/frontend/.oxlintrc.json`. oxlint, not ESLint:
typescript-eslint does not load against TypeScript 7, which this project
is on. `pnpm run lint` runs it with `--type-aware`, which adds the rules
that need the whole program — `no-floating-promises`,
`no-base-to-string` and friends — via oxlint-tsgolint. Everything it
reports is an error and blocks.

That pass needs to build the program, so it takes seconds rather than
milliseconds. Bare `pnpm exec oxlint` gives you the fast parser-only
subset while editing; CI and pre-commit run the type-aware one.

There is no warning backlog: `pnpm run lint:strict`, which treats
warnings as errors, passes too. If you need to silence something,
`oxlint-disable-next-line <rule>` with a comment saying why — a bare
suppression will be asked about in review, same as `//nolint` on the
Go side. Note the comment has to sit on the line the rule reports,
which for a hook dependency complaint is the `}, [deps]);` line rather
than the `useEffect(` line.

**Texts** — the web UI is in English and Chinese, and a test fails on text
written in the code. How to add one, and the Chinese words to use:
[docs/contributing/translations.md](docs/contributing/translations.md).

**Complexity** — `scripts/complexity_ratchet`, usage at the top of its
`main.go`. A function over complexity 15 may not be added, and one
already listed in `complexity-baseline.json` may not get worse. If you
simplify a listed function, run `task complexity:baseline` and commit
the smaller baseline; it refuses to grow unless `ALLOW_GROW=1`.

## Layout

```
cmd/            server, agent, and CLI entrypoints
internal/       the actual implementation — see below
pkg/            code intended to be importable from outside
proto/          .proto sources; generated Go lands in pkg/proto
desktop/        Wails app; its own go.mod, frontend/ is the React app
e2e/            Playwright suite, runs against a real server + agent
examples/       sample plugins
sdk/python/     Python client, generated from docs/swagger.json
docs/           guides (also shown on the website) + generated swagger
website/        the official website, see docs/design/website.md
scripts/        build-time staging tools, not shipped — including
                package-desktop.sh, which turns a wails build into the
                release artifact for one platform and has its own
                .test.sh so all three OS branches can be exercised
                without pushing a tag
```

Inside `internal/`, the pieces you're most likely to want:
`agent/` (agent-side, including the WASM plugin host and its capability
sandbox), `core/` (server-side session and link handling), `api/` (HTTP
handlers), `storage/` (sqlite repos), `mesh/` (peer-to-peer links),
`link/` (the yamux framing both ends share), `operations/` (the
operation layer that REST and MCP both call; see
[docs/contributing/operations.md](docs/contributing/operations.md)
before adding an endpoint or tool), `authz/` (authorization).

## Commits and pull requests

Commit subjects follow [Conventional Commits](https://www.conventionalcommits.org/):
`feat(recordings):`, `fix(agent):`, `build(deps):`, `docs:`, `test(api):`.
The scope is optional but helps.

For the body, prefer explaining *why* over restating the diff. A reader
six months out can see what changed; what they can't recover is what
went wrong, what you ruled out, and what you decided not to do.

Keep a pull request to one concern. If you find an unrelated bug while
you're in there, that's a second PR — it makes both easier to review and
to revert.

## Tests

New behaviour needs a test. Bug fixes need one that fails without the
fix; if you can't write one, say so in the PR and explain why.

Go tests live next to the code. Frontend tests are Vitest +
Testing Library, also next to the component. The e2e suite is for flows
that cross the server/agent/UI boundary — it's slower and more brittle,
so prefer a unit test when one will do.

The e2e suite runs in four workers, each with its own server, data and
agent, so tests in different files never see each other's data; the tests
of one file run in order. With the binaries built, run one file from
`e2e/`:

```sh
pnpm run e2e 67-navigation --workers=1             # add --headed or --trace on
```

A failed test leaves a screenshot, the page as text and a light trace in
`e2e/test-results/`; `--trace on` records the pages too, which makes a run
half as long again. Tests use a bundle of the web UI built at the start of
the run; `devURL` in `e2e/fixtures/env.ts` is vite's dev server, for tests
that need it. `loginAsAdmin` goes through the login form once per worker
and then reuses the session; tests about signing in call `loginWithForm`.

In a test binary that imports `internal/storage/storagetest`, `storage.Open`
fills an empty database with a copy of a migrated one; only the tests of
migrations run them all.

## Security

Don't open a public issue for a vulnerability. [SECURITY.md](./SECURITY.md)
explains what's in scope and how to report privately.

Worth knowing before you change agent- or plugin-side code: the plugin
sandbox's filesystem allowlist (`internal/agent/plugin/host_fs.go`,
`host_fs_write.go`) is a real security boundary, and so is enrollment
and the agent link handshake between agent and server. Changes there get read
closely, and they need tests.
