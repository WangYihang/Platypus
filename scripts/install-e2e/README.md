# install-e2e

A self-contained end-to-end for the **agent install path**: it stands up a trial
server on the machine it runs on, runs the *real* install command the server
hands out, and checks the whole chain the server-side tests cannot — the agent is
downloaded over TLS, its sha256 is verified against the signed manifest, its
`--help` is checked to advertise `PLATYPUS_LOOK_ONLY`, it detaches, enrolls, and
the server then shows it **online and look-only**; a wrong server address installs
nothing; and teardown removes the agent (and the Linux `@reboot` job) while never
touching `~/.platypus/keys`.

This complements `scripts/lookonly-e2e/` (run.py), which drives plugin *methods*
directly over the link: that proves the read-vs-refuse enforcement, this proves
the install and teardown around it. Keep both.

## Run it on the machine you are on

```sh
scripts/install-e2e/build-artifacts.sh      # builds server + this host's signed agent tree (needs go + goreleaser)
scripts/install-e2e/run-posix.sh            # macOS / Linux
```

On Windows, build once (bash is fine on the runner), then run elevated — as
administrator the install registers the service `platypus-agent`, which is the
path the Windows check exercises:

```powershell
scripts/install-e2e/run-windows.ps1         # Windows PowerShell 5.1 or pwsh 7, elevated
```

Useful env vars: `OUTDIR` (artifact dir, default `build/install-e2e`), `PORT`.

## Scripts

- `build-artifacts.sh` — mints a throwaway signing key, builds `platypus-server`
  for this host and this host's agent (goreleaser `--single-target`), and stages a
  signed release tree the server serves from. Fast: only this host's platform.
- `run-posix.sh` — the macOS/Linux end-to-end (cases above).
- `teardown-posix.sh` — removes this trial's agent + Linux `@reboot` job; never
  `~/.platypus/keys`; leaves a non-trial agent untouched.
- `run-windows.ps1` — the Windows end-to-end, including `Restart-Service
  platypus-agent` (comes back, still look-only) and `--service remove` teardown
  (deletes the service and `C:\ProgramData\Platypus\agent`).
- `e2e.yml` — a GitHub Actions workflow that only calls the scripts.
  **Inert on purpose:** it is here, not under `.github/workflows/`, so GitHub never
  runs it. Move it to `.github/workflows/install-e2e.yml` to enable it — only once
  Actions billing is settled.

## What has actually run

The POSIX path (build → run) has been run green on Linux (linux/amd64). The
Windows script is written against the service code (`install_script_ps1.go:140`,
`service_windows.go`, `ending/service_windows.go`) and has not yet run on real
Windows — that is what enabling `e2e.yml` on a billed account would do.
