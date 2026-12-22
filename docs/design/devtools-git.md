# Developer tools (#452) and Git repositories (#448)

Two more Linux collectors in the shape of
[autostart and containers](autostart-containers.md), stored like the
credential files of #478: a wasm plugin that pages bounded JSON
over the `collector` crate, an inventory kind with a policy switch, rules in
Go, a host view, one operation each behind REST and MCP. Only what differs is
written here.

| | Developer tools | Git repositories |
|---|---|---|
| Plugin | `com.platypus.sys-devtools-linux` | `com.platypus.sys-git-repos-linux` |
| Kind | `developer_tools` | `git_repositories` |
| Method | `collect_devtools` | `collect_git_repos` |
| Capabilities | `fs.read`, `exec` (`/usr/bin/rpm`) | `fs.read` |
| Answers | Which runtimes and tools are here, in which versions, whose, and which is used? | Which repositories are here, whose, on which branch, from which remote? |

The issues propose a second method per item (`collect_devtools_versions`,
`repo_status`). Neither is needed: one list has everything.

## Developer tools

### No tool is started

The issue proposes `<tool> --version`. The agent is often root, and a tool can
be a user's file, a shim that picks a project's version, or read settings that
load code. Versions are in files anyway, so **no tool is ever run**:

| Source | Tools | Version from |
|---|---|---|
| Packages | all from the distribution or a vendor's repository | `/var/lib/dpkg/status`, `/lib/apk/db/installed`, the names in `/var/lib/pacman/local`; with RPM `/usr/bin/rpm -qa --queryformat … <fixed names>`, 10 s, 256 KB, no variables of the agent |
| Own directories | Go, Java, .NET | `VERSION` in `/usr/local/go` and `/usr/lib/go*`, `/usr/lib/jvm/*/release`, `/opt/java/*/release`, the names in `dotnet/sdk` and `dotnet/shared/Microsoft.NETCore.App` |
| Headers beside a program in `/usr/local/bin` | Node.js, Python | `include/node/node_version.h`, `include/python3.*/patchlevel.h` |
| Version managers | pyenv, rbenv, goenv, nvm, fnm, Volta, rustup, SDKMAN, asdf, mise, uv | the names of the installed versions; rustup's from the toolchain's manifest |

Tools: Python, Node.js, Go, Rust, Java, .NET, Ruby, PHP, Perl; git, docker,
podman, kubectl, helm, terraform, gcc, clang, make, cmake, ninja.

A program that none of this explains (a `kubectl` copied to `/usr/local/bin`)
is listed with its path and **no version**; the view says *Unknown*.

### Which one is used

`default` is true for what a plain name leads to: for the system the first hit
in `/usr/local/sbin`, `/usr/local/bin`, `/usr/sbin`, `/usr/bin`, with links
followed; for a user what the manager's own setting names (`.pyenv/version`,
nvm's `alias/default`, `settings.toml` of rustup, SDKMAN's `current`,
`.tool-versions`; those of mise and uv are not read). A user's shell can still
change `PATH`; the view says so.

### Scope

Names in `/usr/bin` and its three siblings, and links there; the files of the
table by name; `/**/.pyenv/version`, `/**/.pyenv/versions` and so on in homes,
and the same under `/opt` and `/usr/local`. No home as a whole, no shell
profile, no environment, no project directory.

### Item

`tool`, `version`, `path`, `source` (`package`, `directory`, `program` when
neither explains it, or a manager),
`package`, `package_version`, `arch`, `user` (empty for the system), `default`.
At most 200 versions for each manager of a home. No findings: see decision 2.

## Git repositories

### Git is never run

In a repository of somebody else, `git status` can start what that person
wrote: `core.fsmonitor`, filters, hooks. So the plugin reads the files.
Three things are then **not known, and said**: whether files are changed,
how many commits a branch is ahead, and the author of the last commit.

### Finding them

Roots: every home, `/root`, `/srv`, `/opt`, `/var/www`. A walk goes 6
directories deep and at most into 3,000 directories for each directory in a
root; what is over is a warning. It does not go into

- links, and file systems of the network or of FUSE (from `/proc/*/mountinfo`),
- hidden directories (except `.config` and `.dotfiles`) and `node_modules`,
  `vendor`, `venv`, `target`, `__pycache__`, `site-packages`,
- a repository, except a home or root that is one: submodules are a flag, not
  a row.

Homes outside these roots are not searched; each is named in a warning.

A repository is a directory with `.git`, or a bare one: `HEAD`, `objects` and
`refs`. A worktree has a `.git` file; it is believed only if the directory it
names lies in a root and names the worktree back.

### What is read

| File | Taken from it |
|---|---|
| `HEAD` | branch, or the hash when detached |
| `refs/…`, `packed-refs` (1 MiB) | the hash of the branch and of its upstream |
| `config` (1 MiB; `include` is not followed) | remotes, the branch's upstream; whether `hooksPath`, `fsmonitor`, `sshCommand` or a filter is set, not to what |
| names in `.git` and `.git/hooks` | merge or rebase under way, shallow, active hooks |
| times of `logs/HEAD` and `FETCH_HEAD` | last change of `HEAD`, last fetch |

None is opened when it is a link or empty (a FIFO would block). What does not
look like a reference or a hash is dropped, so no other file's text gets out.
The agent opens files by path only, so an owner who swaps one for a link just
after the check can still lead a read elsewhere: never out of the scope, which
the agent checks on what it opens, and never past the same filter.
Commits, authors, messages, stashes, the index and files are not read.

**Remote URLs** lose the user and password of `http(s)`, the password of
`ssh`, every query and fragment. A helper such as `ext::` keeps its name only.
`credential: true` says that something was removed that looks like a secret; it
is also set for a configured `http.extraHeader`.

### Scope

`/home`, `/root`, `/srv`, `/opt`, `/var/www`, `/etc/passwd`,
`/proc/*/mountinfo`. **This is wide:** the agent cannot allow listing without
reading. A test fails if the collector opens a file that is not in the table.

### Item

`path`, `type` (`normal`, `bare`, `worktree`), `main` (of a worktree), `user`,
`owner`, `uid`, `mode`, `branch`, `commit`, `upstream`, `in_sync` (absent when
not known), `state`, `remotes` (`name`, `url`, `credential`; 20 at most),
`flags` (`shallow`, `submodules`, `hooks`, `runs_programs`,
`credential_header`, `writable_by_others`; the server keeps the first four as
`traits`, and as `flags` the rules that apply), `changed_unix`, `fetched_unix`. At most 500 repositories for each user.

### Rules (`git_repositories.<rule>`)

| Rule | Severity |
|---|---|
| `credential_in_config`: a remote or header holds one | high |
| `writable_by_others`: all can write to `.git` or its `config` and get there, so choose what git runs | high |
| `in_web_root`: under `/var/www`; is `/.git` served? | medium |

No finding is made twice: #478 has `~/.git-credentials` by its mode, and
`sys-config-audit` does not enter `.git`.

## Shared

- **Crate.** Paging, reading with warnings, path patterns: the modules of #478,
  the same files. New: `tree.rs`, the bounded walk, used by the repositories;
  the developer tools list only known directories and need none.
- **Storage.** The generic `host_audits` and `host_audit_items` of #478. One
  migration adds `collect_developer_tools` and `collect_git_repositories`.
- **Permissions.** `inventory:read` and `inventory:refresh`.
- **Pages.** Two host views under *System*: *Developer tools* (tool, version,
  default, user, source, path; copy as text) and *Repositories* (path, branch,
  remote, last change, user; findings on top).

## Decisions for the owner

1. **Home directories.** Git needs all of the roots readable. *Recommended:
   on, as for the other kinds, with the switch in the policy.*
2. **End of support.** Marking old versions needs a table of dates that ages.
   *Recommended: not now.*
3. **Author and time of the last commit.** Possible for loose objects only,
   and it is personal data. *Recommended: leave out.*
4. **Unknown versions** of `kubectl`, `helm`, `terraform`. Running them when
   root alone can change them would tell. *Recommended: leave unknown.*
