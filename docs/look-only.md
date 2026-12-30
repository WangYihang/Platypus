# Look-only hosts

On a host that is set to look only, the agent shows the server what is there and
refuses everything else. The agent checks this itself, so neither a user with all
permissions nor a server that somebody took over can change it. It is meant for hosts
that you want to watch, but never operate through Platypus.

[中文](zh/look-only.md)

- [Turn it on](#turn-it-on)
- [Turn it off](#turn-it-off)
- [What is allowed and refused](#what-is-allowed-and-refused)
- [Passwords can still show](#passwords-can-still-show)
- [In a container, or as a service of your own](#in-a-container-or-as-a-service-of-your-own)
- [On Windows](#on-windows)

## Turn it on

**On a new host**, switch on *Look only* beside the install command, and run the
command on the host. If the agent cannot save the setting, the installation stops,
and the host does not join.

**On a host that has an agent**, run this on the host, as root:

```sh
~root/.platypus/agent/bin/platypus-agent look-only on
```

If the agent runs as another user, run `~/.platypus/agent/bin/platypus-agent look-only on`
as that user. The agent restarts, which closes the terminals, commands and forwarded
ports that are open on the host.

The host then has the mark *Look only* in the list and on its page. A click on it on the page
shows what the host allows and refuses.

## Turn it off

This works on the host only. The page of the host shows the command; as root it is:

```sh
~root/.platypus/agent/bin/platypus-agent look-only off
```

Installing the agent again does not turn it off.

## What is allowed and refused

| Allowed | Refused |
|---|---|
| System information and usage | Terminals, remote desktops, commands and scripts |
| Processes, services, scheduled tasks, containers and packages | Starting and stopping services and containers, installing package updates |
| Users, logins, network connections and firewall rules | Forwarded ports, connection checks, SSH tools |
| Security problems and vulnerabilities | Reading the contents of files; uploading, changing and deleting files |
| System logs | Environment variables, command history and container logs |
| Names, sizes and owners of files | *File integrity*, as it reads the contents of files |
| Upgrading the agent, only to a newer version signed by Platypus | Stopping or removing the agent, changing plugins |

Pages that need something refused say so. Tasks on several hosts leave these
hosts out, and so do scripts and log searches: the page says how many before you
start. The result of a task or a script lists them as *Look only*.

What was collected before the mode was turned on is kept. Where it can still be
seen, the page and the report say that it is no longer updated.

To remove such a host, archive it on its page and delete the agent
[on the host](agent-link.md#stopping-an-agent-or-removing-a-host).

## Passwords can still show

System logs and the full command lines of processes, scheduled tasks, autostart
entries and containers can still be read. They may contain passwords, tokens and
other secrets. Whoever may see the host in Platypus with the
[permissions](permissions.md) for these pages sees them.

In tests, passwords in Git addresses, in the configuration of web servers and SSH,
in shell files, package sources and credential files did not show.

## In a container, or as a service of your own

Set the environment variable `PLATYPUS_LOOK_ONLY=1` where the container or the
service is defined. The agent then turns the mode on each time it starts.

To turn it off, remove the variable, restart the container or the service, and
then run `platypus-agent look-only off`. While the variable is set, `off` changes
nothing and says so.

## On Windows

Such a host shows only its system information and usage for now. Processes, services, packages,
logs and the other pages are not available there yet. Everything in the column *Refused* is refused.

To turn it off, run this in a PowerShell started as administrator:

```powershell
& "$env:ProgramFiles\Platypus\platypus-agent.exe" look-only off; Restart-Service platypus-agent
```
