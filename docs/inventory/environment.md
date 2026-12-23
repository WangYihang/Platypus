# Environment and command history

## Environment

*Environment* shows the variables of every process that the agent can read, and
those set in system and user files. Pick a process or a file to see its
variables. The search looks at names, values, command lines and paths.

![Environment view of a host: the snapshot summary, the list of processes, and one of them open with its variables](../screenshots/host-environment.webp)

These files are read as text and never run; `$NAME` in a value stays as it is:

- `/etc/environment`, `/etc/environment.d/*.conf`, `/etc/profile`,
  `/etc/profile.d/*.sh`, `/etc/bash.bashrc` and the zsh files in `/etc` and
  `/etc/zsh`;
- in the homes in `/home` and `/root`: `.profile`, `.bash_profile`,
  `.bash_login`, `.bashrc`, `.zshenv`, `.zprofile`, `.zshrc`, `.zlogin`,
  `.pam_environment` and `.config/environment.d/*.conf`.

A process whose variables cannot be read is listed with the error. The server
keeps the last collection only; [changes](changes.md#changes) has what is different.

## Command history

*Command history* lists commands, newest first, with user, shell, time and
file. The search looks at commands, paths and users.

![Command history view of a host: commands with user, shell, time and source file](../screenshots/host-history.webp)

It reads these files in the home of every account in `/etc/passwd`, service
accounts too, in `/root` and in every directory in `/home`:

- shells: `.bash_history`, `.zsh_history`, `.zhistory`, `.sh_history`,
  `.ksh_history`, `.csh_history`, `.tcsh_history`, `.history`, and
  `fish_history` in `.local/share/fish` or `.config/fish`;
- other programs: `.python_history`, `.mysql_history`, `.psql_history`,
  `.rediscli_history`, `.redis_history`, `.node_repl_history`,
  `.sqlite_history`, `.irb_history`, `.php_history`, `.scala_history` and
  `.ghci_history`;
- in `/root` and the homes in `/home` also other files with `history` in their
  name, and `.zsh_sessions/*history*`.

Good to know:

- **Times** are there only when the file has them: bash with
  `HISTTIMEFORMAT`, zsh with extended history, and fish.
- A command that the shell drops from its file stays on the server, up to the
  [limits](../host-inventory.md#storage-lifecycle). With `erasedups` of bash, a command without a time
  that is typed again cannot be told from the one before.
- A file that cannot be read is listed under *Not collected*, also one that is
  a link to `/dev/null`.

## macOS and Windows

The same two views, with collectors that you install: the views of such a host
offer it.

> These collectors were **not tried on a real host** yet, only with files that
> zsh, bash, fish and PowerShell wrote.

| | macOS | Windows |
|---|---|---|
| Processes | All, with arguments and environment | Only the agent, with its environment |
| Variables from | `/etc/paths`, `/etc/paths.d`; `/etc/profile`, `/etc/zshrc` and the like; launchd jobs in `/Library` and `~/Library/LaunchAgents`; startup files of root and of each home in `/Users` | The registry: the machine, users who are logged in, accounts of services; PowerShell profiles in *Documents*, also in OneDrive |
| History of | zsh with `~/.zsh_sessions`, bash and the other files of Linux, PowerShell | PowerShell (PSReadLine), one file per program with a prompt |
| Runs | `/bin/ps`, three times per page | `powershell.exe`, one fixed script that only reads, once per page; nothing for the history |

Expect less than on Linux:

- **macOS** hides the variables of the programs it protects. A value with
  spaces can be cut at the wrong place. A launchd job in the binary format is
  named and not read. What `launchctl setenv` set is in no file.
- **Windows** does not show the variables of other processes, nor of users who
  are not logged in. PowerShell stores no times and leaves out lines with
  `password`, `asplaintext`, `token`, `apikey` or `secret`. `cmd.exe` keeps no
  history. Profiles outside `C:\Users` are not read.
- An agent that is not root, SYSTEM or an administrator sees only its own user.
