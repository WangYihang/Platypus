# Contributing

Thanks for looking. This file covers the parts that aren't obvious from
reading the tree: which checks gate a change, how the repo is laid out,
and what a reviewable pull request looks like here.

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

## Branches

- **`dev`** is where work goes: branch from it, and open the pull request against it.
- **`main`** is what is released, and what the website shows. At a release, `dev`
  goes into `main` ([checklist](docs/release-checklist.md)).
- **A fix for the released version** goes to `main`; then merge `main` into `dev`.

## Build from source

You need Go 1.27+, Node with pnpm (web UI) and Rust with the
`wasm32-unknown-unknown` target (plugins); `protoc` only to regenerate
protobuf code.

```bash
git clone https://github.com/WangYihang/Platypus
cd Platypus
scripts/task build           # → ./build/platypus-{server,agent,cli}, web UI, plugins
scripts/task build -- go     # Go binaries only (fast iteration)
scripts/task dev             # run the server + the web UI with hot reload
```

`task release:snapshot` builds for every platform, `task image` the Docker
images; the desktop app has [its own guide](desktop/README.md#build).

To run your checkout in containers, with dev-signed agents and the example
plugins:

```bash
docker compose -f docker-compose.dev.yml up -d
docker compose -f docker-compose.dev.yml cp platypus-server:/app/data/bootstrap.secret - | tar -xO
```

Open `https://localhost:9443` and create the first admin with the secret that
the second command prints.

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
| The Go module `pkg/ssh` | `task test -- ssh`; on Windows `go test ./...` in its folder |
| Desktop Go | `task test -- desktop` |
| Frontend | `task test -- ts` and `task lint -- ts` |
| Plugins (Rust) | `task test -- rust` and `task lint -- rust` |
| Website, `docs/` | `task lint -- docs` |
| Python client | `task lint -- python` and `task test -- python` (need Python 3.11, Java 11 and Node 22.18) |
| TypeScript client | `task lint -- sdk-ts` and `task test -- sdk-ts`; with a server: `task test -- python` |
| The guide to clients in other languages, `examples/clients`, `examples/ansible` | `task test -- other-languages` (needs PHP, Composer, Ruby and jq too) runs PHP, Ruby and the inventory; try the other languages by hand |
| Anything user-visible | `task e2e:run` |
| A page shown in `docs/screenshots` | `task e2e:screenshots`, look at the images, English and Chinese (`docs/zh/screenshots`), and commit them. `website-hero.webp`, in the README, is of the website: `cd website && node scripts/hero.ts` |
| Release packaging | `task desktop:package-test` |
| Protobuf | `task gen -- proto`, and commit the regenerated files |
| The types of the REST API, and swagger annotations | `task gen -- swagger`, and commit `docs/`, `desktop/frontend/src/lib/api/schema.gen.ts` and the `*.gen.*` files in `sdk/`; then the Python client's checks. See [Types of the REST API](#types-of-the-rest-api) |
| Config options | `task gen -- config`, and commit `docs/configuration.md` |

CI runs the same things. Nothing here needs credentials or a network
service — the e2e suite spins up its own servers and agents.

## Types of the REST API

They are written once, in Go. `task gen -- swagger` makes `docs/swagger.json`
from them, and from that the TypeScript types of the web UI and the Go and
TypeScript clients; the Python client is built from it too. So the Go type has to say everything:

* **Names and sizes**: `scripts/api_spec` shortens the names of the types. Do not
  name one like a class of a language, such as `Array` or `System`.
* **Always there or not**: a field without `omitempty` is always in an answer.
  A field that a request may leave out has `omitempty`.
* **null**: a pointer without `omitempty`, or a slice that can be nil, has
  `extensions:"x-nullable"`.
* **One of a few words**: list them, `enums:"open,resolved"`. On a slice they
  are the values of its items.

The [API reference](https://platypus.overflow.host/docs/api-reference/) is made
from the same file. `scripts/api_spec` adds what the annotations do not say, and
fails when something is missing:

* **Permission and token**: from the list in `internal/server/access/rules.go`,
  which a test holds every route against.
* **Example**: `example:"…"` on a field, `example(…)` in a `@Param`, or `@x-example
  {…}` on the handler for the whole body. A test sends each to a real server.
* **Code**: from `sdk/*/examples/reference*` and `internal/cmd/cli/testdata/reference.sh`,
  for operations that have a call there.
* **Group**: `@Tags`, with its title in `internal/cmd/server/main.go`.

The tests of `internal/api` hold each answer they get against the description
and fail with `docs/swagger.json is not true`. The files in
`desktop/frontend/src/lib/api` give the types the names the UI uses; do not
write one by hand there.

## What the linters are set to catch

Both linters are deliberately tuned to "real bugs, not style nits", and
both configs say why in comments. Read them before adding a suppression.

**Go** — `.golangci.yml`. `govet`, `staticcheck`, `ineffassign`,
`unconvert`, `unused`, `errcheck`, `misspell`, `gosec`, `depguard`. Three gosec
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

Warnings block too. If you need to silence something,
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

**Length** — a source file has 600 lines at most; `go test ./scripts/repo_checks`
says which one is longer. Split it by subject, within its package. The longer ones from
before this rule are in `scripts/repo_checks/long_files.txt`, which only gets shorter.

## Layout

To change

- **what the server does**: the three files of one area, for hosts
  `internal/operations/ops_hosts.go` (the rule), `internal/storage/hosts.go`
  (the data) and `internal/api/handler_hosts_v1.go` (the route);
  `internal/server/engine.go` mounts the routes. See
  [Adding an operation](docs/contributing/operations.md).
- **a page**: `desktop/frontend/src/pages`, the web UI of the server as well
  as of the desktop app.
- **what happens on a host**: `internal/agent`, or a plugin in
  `plugins/system`.
- **what both ends share**: `internal/link`, `internal/joinkey` (new hosts with a join key), `proto`.

At the top:

- `cmd`: a short `main.go` for each program, the server, the agent and the
  command line; a test refuses a second file
- `internal`: nearly all of the Go code, see below
- `pkg`: Go code others may import; `pkg/proto` is generated from `proto`
- `pkg/ssh`: a Go module of its own, under Apache-2.0: an SSH server on a stream
  (`sshserve`), the SSH configuration of a user (`sshconfig`), terminals
  (`ptyproc`). It may not import the rest of Platypus; a test checks that. What only
  Platypus needs is in `internal/agent/sshserve`
- `desktop`: the desktop app, a Go module of its own, and the web UI
- `plugins`: the plugins the product ships (`system`), those one can install
  (`optional`), and the crates they share
- `examples`: two plugins to learn from, clients in other languages, an Ansible inventory
- `sdk/python`, `sdk/go`, `sdk/typescript`: the clients, generated from
  `docs/swagger.json`; `sdk/cases.json` says what each does with an answer,
  `sdk/calls.json` what each call sends and returns,
  `sdk/terminals.json` what goes through a terminal
- `docs`: the guides and the API description
- `website`: the official website, see [its design](docs/design/website.md)
- `deploy`: Docker Compose, Helm, dashboards
- `e2e`: browser tests against a real server and agent
- `scripts`: tools to build, check and release

In `internal`, besides `agent`:

- the whole server: `server` puts it together, `server/access` tests who may
  do what on it
- the programs: `cmd/server`, `cmd/agent` and `cmd/cli` have the flags, the
  subcommands and the start, everything that a `main.go` calls
- a request: `api`, `mcpserver`, `operations`, `storage`, `objstore`, `webui`
- who may do what: `authn`, `authz`, `user`, `optoken`, `secondfactor`, `passkey`, `confirmation`, `signin` (hooks of another edition),
  `enrollment`, `accessdoc` (a role or a token as JSON)
- keys and certificates: `pki`, `linkkey`, `cryptobox`, `ingress`
- connections: `link`, `relay` (hosts that carry others), `direct` (a computer and a host without the server between), `joinkey` (a new host and the hosts of its project recognise each other), `core`, `cluster`, `drain`,
  `share` (who looks on at a terminal and may type), `screen` (what a terminal shows), `forward` (port forwarding),
  `vpn` (the network card of `platypus-cli forward --vpn`),
  `ipranges` (address lists for checks)
- facts about a host: `inventory` collects them, `hostaudit` judges them;
  `autostart`, `containers`, `credentialfiles`, `devtools`, `fileintegrity`,
  `gitrepos`, `hardware`, `hostbackups`, `hostservices`, `neighbours`,
  `networksecurity`, `packageaudit`, `sshaudit` in `hostfacts` hold one kind each;
  `hardwareid` tells whether two hosts are one machine, `vulnerabilities` which
  packages have a known vulnerability
- watch and tell: `changes`, `hostmetrics`, `inspections`, `schedule` (when something runs by itself), `readyscripts` (scripts to copy), `alerts`, `sentence` (texts by code), `translate` (their Chinese), `notify`,
  `hostreport`, `weeklyreport`, `pdfbook` (the layout of their PDFs), `activity`
- plugins and shipped files: `pluginbundle` (manifest, signature and
  permissions, for both sides; `internal/agent/plugin` runs it),
  `server/sysplugins`, `plugincompat`, `pluginindex`, `resumable`, `releases`, `bundled`
- logs and metrics: `log`, `logfwd`, `logingest`, `metrics`, `telemetry`, `ops`, `checks` (whether the server is well)
- the rest: `settings`, `backup` (of the server), `datadisk` and `diskfree` (its own disks), `utils`, `apierror`, `httpgzip`,
  `hostuser` (names of users of a host), `llm`, `shellquote`, `stun` (codec, client and server), `ipinfo`, `geoplace`, `recording`, `desktoprec` (recordings of desktops),
  `rfb` and `rdp` (the protocols of VNC and RDP), `zmodem`, `website` (its address)

`.golangci.yml` says which of these may not import each other. Only the agent
imports `internal/agent`; the server does so in tests, to run a real one.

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

### Which tests run when

This table is the one place that says it. Each tier is one command, so any
machine can run it. The workflows run at least the same: tier 2 for a pull
request, `nightly.yaml` for tier 3.

| Tier | Command | What it runs |
| --- | --- | --- |
| 1. While you work: under 2 minutes for most changes | `task test:quick` | what changed since `dev`, committed or not (`-- <commit>`: since that one): Go packages the change reaches, on SQLite and without the race detector; the web tests it reaches; the plugins, if one changed |
| 2. Before a merge: under 10 minutes on each of two machines with 4 cores | `task test:merge -- server` | linters and complexity of Go and Rust, one build for each kind of system, the plugins' own tests, the Python, Go and TypeScript clients, generated clients in PHP and Ruby, the website with the guides and its links, all Go tests of the server, the agent and the desktop app with the race detector, on SQLite, PostgreSQL and S3 |
| | `task test:merge -- web` | types and linter of the web UI, all Vitest tests, all of `e2e` in a real browser |
| 3. Every night and before a release: about half an hour, longer with empty caches | `task test:nightly` | folders of 100,000 files, two tests that collect all there is on this machine, the language choice of the website, system plugins on real Linux systems, every platform of a release, 160 simulated hosts that connect at once, fuzzing, known vulnerabilities |

A test belongs in tier 2, unless it is slow because of the amount of data or
depends on the machine or the network. The Go tests that wait for the night are
named in `_go:merge` in `Taskfile.yml`. If your change is about one of them, or
about something else in tier 3, run that before the merge. Someone has to read
the result of the night: a failure there blocks the next release.

Go keeps the results of packages that a change does not reach, so do not add
`-count=1` to tier 1. It says at the end what it did not run. Speed (`task perf`,
`task perf:web`, `task bench:inventory`), the installation with Docker Compose
and Kubernetes (`task compose:smoke`, `task k8s:smoke`) and the packaging of the
desktop app are in no tier: run them when you change them, and before a release.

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

Tests of the storage and of several replicas need Docker, for PostgreSQL and
S3 (MinIO), or services of your own: `PLATYPUS_TEST_POSTGRES_URL` and
`PLATYPUS_TEST_S3_URL=http://key:secret@host:9000/bucket`. Without them they
fail, so that a difference between the backends is not missed.
`PLATYPUS_SKIP_POSTGRES=1` and `PLATYPUS_SKIP_S3=1` skip them with a warning;
don't use them for a change to storage or the cluster.
`scripts/task test -- postgres` and `-- s3` run only those. More in the
[design of the PostgreSQL support](docs/design/postgres.md#7-tests).

It runs in Chromium. For another engine, install it once with
`pnpm exec playwright install --with-deps firefox` and set `E2E_BROWSER=firefox`,
or the same with `webkit`, which is close to Safari. `92-chinese-pages` also
checks every page with axe, for the keyboard and screen readers.

In a test binary that imports `internal/storage/storagetest`, `storage.Open`
fills an empty database with a copy of a migrated one; only the tests of
migrations run them all.

## Security

Don't open a public issue for a vulnerability. [SECURITY.md](./SECURITY.md)
explains what's in scope and how to report privately.

Worth knowing before you change agent- or plugin-side code: the plugin
sandbox's filesystem allowlist (`internal/agent/plugin/host_fs.go`,
`host_fs_write.go`) is a real security boundary, and so are the check of a
plugin's signature (`internal/pluginbundle`), enrollment
and the agent link handshake between agent and server. Changes there get read
closely, and they need tests.
