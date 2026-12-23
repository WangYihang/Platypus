# 环境变量和命令历史

## 环境变量

*环境变量* 显示 agent 能读取的每个进程的变量，以及系统和用户的文件里设置的变量。选择一个进程或文件，就能看到它的变量。
搜索的范围包括变量名、值、命令行和路径。

![一台主机的环境变量视图：快照概要、进程列表，以及展开的一个进程和它的变量](../../screenshots/host-environment.png)

下面这些文件只当作文本读取，从不执行；值里的 `$NAME` 保持原样：

- `/etc/environment`、`/etc/environment.d/*.conf`、`/etc/profile`、`/etc/profile.d/*.sh`、`/etc/bash.bashrc`，
  以及 `/etc` 和 `/etc/zsh` 里的 zsh 文件；
- `/home` 下的主目录和 `/root` 里的 `.profile`、`.bash_profile`、`.bash_login`、`.bashrc`、`.zshenv`、`.zprofile`、`.zshrc`、
  `.zlogin`、`.pam_environment` 和 `.config/environment.d/*.conf`。

读不到变量的进程也会列出来，并附上错误。服务端只保存最近一次采集；变了什么，见[变化](changes.md#变化)。

## 命令历史

*命令历史* 列出命令，最新的在前，并显示用户、shell、时间和文件。搜索的范围包括命令、路径和用户。

![一台主机的命令历史视图：命令，以及用户、shell、时间和来源文件](../../screenshots/host-history.png)

它读取 `/etc/passwd` 里每个账号（包括服务账号）的主目录、`/root` 和 `/home` 下每个目录里的这些文件：

- shell：`.bash_history`、`.zsh_history`、`.zhistory`、`.sh_history`、`.ksh_history`、`.csh_history`、`.tcsh_history`、
  `.history`，以及 `.local/share/fish` 或 `.config/fish` 里的 `fish_history`；
- 其他程序：`.python_history`、`.mysql_history`、`.psql_history`、`.rediscli_history`、`.redis_history`、`.node_repl_history`、
  `.sqlite_history`、`.irb_history`、`.php_history`、`.scala_history` 和 `.ghci_history`；
- 在 `/root` 和 `/home` 下的主目录里，还有名称含有 `history` 的其他文件，以及 `.zsh_sessions/*history*`。

需要知道的：

- 只有文件里有**时间**时才显示：设置了 `HISTTIMEFORMAT` 的 bash、使用扩展历史格式的 zsh，以及 fish。
- shell 从文件里删掉的命令，仍然留在服务端，直到达到[限制](../host-inventory.md#存储和清理)。bash 使用 `erasedups` 时，
  重新输入的、没有时间的命令，无法和之前那条区分。
- 无法读取的文件列在 *未采集到* 下面，指向 `/dev/null` 的链接也是。

## macOS 和 Windows

同样的两个视图，采集程序需要你自己安装：这类主机的视图里会提示。

> 这些采集程序**还没有在真实主机上试过**，只用 zsh、bash、fish 和 PowerShell 写出的文件测试过。

| | macOS | Windows |
|---|---|---|
| 进程 | 所有进程，包括参数和环境变量 | 只有 agent 自己，包括环境变量 |
| 变量的来源 | `/etc/paths`、`/etc/paths.d`；`/etc/profile`、`/etc/zshrc` 等；`/Library` 和 `~/Library/LaunchAgents` 里的 launchd 任务；root 和 `/Users` 里每个主目录的启动文件 | 注册表：整台机器、已登录的用户、服务使用的账号；*Documents* 里的 PowerShell 配置文件，也包括 OneDrive 里的 |
| 命令历史 | zsh（包括 `~/.zsh_sessions`）、bash 和 Linux 上的其他文件、PowerShell | PowerShell（PSReadLine），每个有提示符的程序一个文件 |
| 运行的程序 | `/bin/ps`，每页三次 | `powershell.exe`，一个固定的只读脚本，每页一次；采集命令历史时不运行任何程序 |

内容会比 Linux 上少：

- **macOS** 不显示受保护程序的变量。含有空格的值，可能在错误的位置截断。使用二进制格式的 launchd 任务只列出名称，不读取内容。
  用 `launchctl setenv` 设置的变量不在任何文件里。
- **Windows** 不显示其他进程的变量，也不显示没有登录的用户的变量。PowerShell 不保存时间，也不记录含有 `password`、`asplaintext`、
  `token`、`apikey` 或 `secret` 的行。`cmd.exe` 不保存历史。不读取 `C:\Users` 以外的配置文件。
- agent 不是以 root、SYSTEM 或管理员运行时，只能看到自己用户的内容。
