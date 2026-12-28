# How Platypus differs from other tools

Platypus is a server and an agent for each host, for looking after a group of hosts in the browser.

**It fits** if you

- have hosts behind NAT or a firewall and do not want to open ports to them,
- want terminals, files, remote desktops, inventory and alerts in one place, on a server of your own,
- share the hosts with a few people who should not all have the same rights.

**It does not fit** if you

- want to describe the state of many hosts in files and roll it out: take Ansible,
- may not install a program on the hosts that usually runs as root,
- need single sign-on, certificates for each person, or access to databases and Kubernetes that is checked and recorded,
- need a product with a long record or paid support.

What this page says about other products comes from their own documentation and repositories, read on
27 and 28 December 2026. The [addresses](#sources) are at the end. Platypus is described as of version 2.9.0.

## At a glance

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| On the host | Agent | SSH service | Python | Agent or OpenSSH | Usually an agent | No agent |
| Made for | Looking after hosts | Signing in | Setting hosts up | Access control | Remote control | Audited access |

## What each can do

Of Teleport and JumpServer this shows the free Community Edition. Of Ansible it shows the command-line tool,
without AWX and Red Hat's platform, which add a web interface.

- **✓ Yes**: supported.
- **◐ Partly**: supported in part, or with work of your own. The notes below each table say how.
- **◇ Paid**: only in a paid edition.
- **– No**: the tool is not made for this, or its documentation does not describe it.

### Reaching hosts

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| No inbound port on the host | ✓ Yes | – No | ◐ Partly | ✓ Yes | ✓ Yes | – No |
| Through other hosts | ✓ Yes | ◐ Partly | ◐ Partly | ◐ Partly | ◐ Partly | ◐ Partly |
| Power on without the operating system | – No | – No | ◐ Partly | – No | ✓ Yes | – No |

- **No inbound port.** This holds for Teleport and MeshCentral with their agent; both can also reach hosts without one. With Ansible, `ansible-pull` lets each host fetch its playbooks itself. JumpServer, or a gateway of it, has to reach the host.
- **Through other hosts.** A Platypus host that has no way to the server [finds one through others](hosts-behind-hosts.md) and changes it by itself when one fails; this is off by default. SSH and Ansible take a jump host, and JumpServer a gateway, that you configure. Teleport takes a further cluster in that network, and MeshCentral an agent that you choose as relay.
- **Power on.** MeshCentral does this with Intel AMT, and Ansible has a module for IPMI.

### Working on hosts

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| Terminal in the browser | ✓ Yes | – No | – No | ✓ Yes | ✓ Yes | ✓ Yes |
| Your own `ssh` client | ✓ Yes | ✓ Yes | – No | ✓ Yes | ◐ Partly | ✓ Yes |
| Remote desktop | ✓ Yes | ◐ Partly | – No | ✓ Yes | ✓ Yes | ✓ Yes |
| File transfer | ✓ Yes | ✓ Yes | ✓ Yes | ✓ Yes | ✓ Yes | ✓ Yes |
| One command on many hosts | ✓ Yes | – No | ✓ Yes | ✓ Yes | ✓ Yes | ✓ Yes |
| AI clients over MCP | ✓ Yes | – No | ◐ Partly | ◐ Partly | – No | ◐ Partly |

- **Your own `ssh`.** [With Platypus](ssh-tools.md) the host needs no SSH service. MeshCentral Router forwards a port to the one of the host.
- **Remote desktop.** [In Platypus](remote-desktop.md) it is off by default, and the host must have RDP or VNC already. SSH shows single windows with X11 forwarding.
- **MCP.** [Platypus](mcp.md) offers hosts, files, inventory and, if allowed, commands. The MCP server of the Ansible development tools runs playbooks and is a technical preview. Teleport passes on MCP servers, databases and Kubernetes. JumpServer has a separate MCP server for its API.

### Knowing the state

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| Software, services and containers | ✓ Yes | – No | ◐ Partly | – No | ◐ Partly | ◐ Partly |
| Check for known vulnerabilities | ✓ Yes | – No | – No | – No | – No | – No |
| Alerts: host offline, disk filling up | ✓ Yes | – No | – No | – No | ◐ Partly | – No |
| Search the logs of many hosts | ✓ Yes | – No | – No | – No | – No | – No |

- **Inventory.** Ansible has modules that read packages, services and Docker containers during a run, and keeps no list. MeshCentral shows hardware and installed programs of one device. JumpServer reads hardware and system.
- **Vulnerabilities.** Platypus compares the packages of [some Linux distributions](inventory/software.md#known-vulnerabilities) with their data; off by default.
- **Alerts.** Platypus [estimates when a disk will be full](hosts.md#when-a-disk-will-be-full); the [rule](alerts.md#rules) for offline hosts is off by default. MeshCentral can report that a device connected or disconnected.
- **Logs.** Platypus [searches up to 100 Linux hosts](hosts.md#search-logs) at once and stores no logs. It replaces no log platform.

### Control and audit

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| Recordings of terminals and desktops | ✓ Yes | – No | – No | ✓ Yes | ✓ Yes | ✓ Yes |
| Access to only some hosts | ✓ Yes | ◐ Partly | – No | ✓ Yes | ✓ Yes | ✓ Yes |
| Roles of your own | ✓ Yes | – No | – No | ✓ Yes | ◐ Partly | ◇ Paid |
| Single sign-on | – No | ◐ Partly | – No | ◐ Partly | ✓ Yes | ◐ Partly |
| Access to databases and Kubernetes | ◐ Partly | ◐ Partly | – No | ✓ Yes | ◐ Partly | ✓ Yes |
| Desired state | – No | – No | ✓ Yes | – No | – No | ◐ Partly |

- **Recordings.** Platypus records [terminals](terminal.md#recordings), also of your own `ssh`, and [desktops](remote-desktop.md#the-recording), but not `scp`, VS Code or [commands without a terminal](ssh-tools.md#what-is-recorded-and-what-is-not).
- **Only some hosts.** [Platypus](permissions.md#only-some-hosts-of-a-project) and Teleport go by tags or labels, MeshCentral by device groups, JumpServer by assets and nodes. With SSH, the accounts and keys on each host decide.
- **Roles.** MeshCentral gives single rights to a user or group. In JumpServer, roles of your own need the Enterprise Edition.
- **Single sign-on.** SSH can use Kerberos. The Community Edition of Teleport takes GitHub, and that of JumpServer LDAP and CAS; further methods, such as OIDC and SAML, need a paid edition. Platypus has passwords with a [second factor](hardening.md#a-second-factor).
- **Databases and Kubernetes.** Teleport and JumpServer control and record the access itself. Platypus, SSH and MeshCentral only [forward ports](port-forwarding.md).
- **Desired state.** JumpServer can run Ansible playbooks as jobs.

## Licences and editions

| | Licence | Kept by | Limits of the free edition |
|---|---|---|---|
| Platypus | LGPL-3.0 | One maintainer; version 2 since December 2026 | No paid edition |
| SSH (OpenSSH) | BSD-style | The OpenBSD project, since 1999 | No paid edition |
| Ansible | GPL-3.0 | Sponsored by Red Hat; version 1.0 from 2013 | None for the command line; Red Hat sells a platform around it. The web interface AWX has paused its releases |
| Teleport | Source AGPL-3.0; ready-made programs commercial | A company; open source since 2015 | The ready-made Community Edition is free only for companies with fewer than 100 employees and less than 10 million dollars of revenue a year |
| MeshCentral | Apache-2.0 | A community; on npm since 2017 | No paid edition |
| JumpServer | GPL-3.0 | FIT2CLOUD; since 2014 | Up to 5,000 assets; some functions need the Enterprise Edition |

## Performance

There is no comparison of speed here, because we have not measured the other products. These numbers are of Platypus only,
from [our own measurements](performance.md):

- **5,000 hosts on one server**, with PostgreSQL. The hosts were simulated and shared a machine with 4 cores with the server and the
  database; measured once, without a year of data. The server used [2.3 GB of memory](performance.md#5000-hosts) at most.
- **One command on 500 hosts: 3.3 s**, in the same measurement.
- **One agent: 32 to 33 MB of memory** normally, and [99 MB at most](performance.md#one-agent), on a busy host.

## Plain SSH

With keys, `tmux` and a few scripts, SSH needs no further server, and nothing new that has to be protected.

- **Use SSH when** you have a few hosts that you can reach, and few people sign in.
- **Use Platypus when** hosts cannot be reached from outside, or when you want to see what is on them, who did
  what, and what changed. Your own `ssh`, `scp` and VS Code [work with these hosts too](ssh-tools.md).
- **Both together:** keep SSH as a second way in, for when the server or an agent does not run. Platypus shows
  [the keys and settings of SSH](inventory/access.md#ssh-audit) on each host.

## Ansible

A playbook describes the state that a host should have, and running it again changes nothing that is right already. It
can go through the hosts in batches and stop when too many fail. Platypus has [scripts](scripts.md) and
[bulk commands](hosts.md#bulk-actions): they run, and you see the output of each host, but they know no desired state.

- **Use Ansible when** hosts are to be set up alike, again and again, or a new version is rolled out. It does this better.
- **Use Platypus when** you want to look into a host, find a fault, open a terminal or be told that something is wrong.
- **Both together:** Ansible sets the hosts up, and Platypus shows their state and [what changed](inventory/changes.md).

## Teleport

Teleport gives each person certificates that expire soon, and checks and records access to SSH, Kubernetes, databases,
web applications and desktops. Platypus has passwords with a [second factor](hardening.md#a-second-factor) and no
single sign-on. It [records terminals and desktops](terminal.md#recordings), but of a database it only [forwards](port-forwarding.md) the port,
and does not record the queries.

- **Use Teleport when** access itself is the task: identities, short-lived rights, audits, many protocols.
- **Use Platypus when** the hosts are the task: what runs on them, what fails, what is out of date.
- **Both together:** people sign in to hosts through Teleport. In Platypus they get a
  [role](permissions.md#built-in-roles) that sees inventory and alerts and opens no terminals.

## MeshCentral

MeshCentral also has an agent that connects to your own server. It is made for remote control of computers, and can switch
machines with Intel AMT on and off without their operating system. Platypus shows the [desktop of a host](remote-desktop.md) too, and
[a colleague can join](remote-desktop.md#sharing-a-desktop), but it does not install one and needs an RDP or VNC service on the host.

- **Use MeshCentral when** you help people at their Windows, macOS or Linux computers.
- **Use Platypus when** most hosts are Linux servers, and inventory, security checks and alerts count more than the desktop.
- **Both together:** MeshCentral for the workplaces, Platypus for the servers.

## JumpServer

JumpServer is a bastion host: people reach hosts, network devices, databases and Kubernetes through it, and it records the
sessions. It keeps the accounts of these systems and can reject commands. Platypus does neither. It records terminals and desktops,
and can limit a person to [the hosts with certain tags](permissions.md#only-some-hosts-of-a-project).

- **Use JumpServer when** all access has to go through one controlled place with audits, or you have many network devices and databases.
- **Use Platypus when** the server cannot reach the hosts, or you want to know more about them than who signed in.
- **Both together:** as with Teleport, access through JumpServer, and inventory and alerts in Platypus.

## Monitoring

Prometheus with Grafana, and Zabbix, collect values of many kinds of systems, also of your own applications, and have rules
for alerts on any of them. Log platforms collect and keep the logs of all systems. Platypus records CPU, memory, disks and network of its hosts, with [fixed kinds of alert rules](alerts.md#rules). It
[searches logs](hosts.md#search-logs) where they are, on the hosts, and keeps none. It does not replace either of them. It does not make backups either: it only [checks that they are there](inventory/health.md#backups).

## What to know about Platypus

- **It is young.** Version 2 came out in December 2026 and is a new program. One maintainer looks after it.
  [Only the latest minor release](../SECURITY.md#supported-versions) gets fixes.
- **Its server can run commands on every host.** Whoever controls it controls the hosts. Protect it like a jump host:
  [hardening](hardening.md).
- **Without the server there is no access** through Platypus. Keep a second way to important hosts.
- **Most of the inventory is for Linux only.** [Compatibility](https://platypus.overflow.host/platforms/) shows what works on Windows and macOS.
- **Some functions are off at first**: remote desktop, port forwarding, connections through other hosts and the check for
  vulnerabilities. An admin turns them on.
- **Not everything is recorded**: files that somebody copies with `scp`, work in VS Code, and the output of commands without a terminal
  [are not](ssh-tools.md#what-is-recorded-and-what-is-not).
- **More than 5,000 hosts** have [not been measured](performance.md). 5,000 were measured only once, with simulated hosts on PostgreSQL.
  From 500 hosts on we advise [PostgreSQL](performance.md#sqlite-or-postgresql).

## Sources

- SSH: [ssh(1)](https://man.openbsd.org/ssh.1), [OpenSSH](https://www.openssh.org/), [its history](https://www.openssh.org/history.html),
  [ssh_config(5)](https://man.openbsd.org/ssh_config.5)
- Ansible: [introduction](https://docs.ansible.com/projects/ansible/latest/getting_started/introduction.html),
  [requirements](https://docs.ansible.com/projects/ansible/latest/installation_guide/intro_installation.html),
  [batches](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_strategies.html),
  [repository](https://github.com/ansible/ansible), [AWX](https://github.com/ansible/awx),
  [Red Hat's platform](https://www.redhat.com/en/technologies/management/ansible/pricing), [versions](https://pypi.org/project/ansible/#history),
  [`ansible-pull`](https://docs.ansible.com/projects/ansible/latest/cli/ansible-pull.html), [jump hosts](https://docs.ansible.com/projects/ansible/latest/reference_appendices/faq.html), [ad hoc commands](https://docs.ansible.com/projects/ansible/latest/command_guide/intro_adhoc.html), [copying](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/copy_module.html), [and fetching files](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/fetch_module.html), [packages](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/package_facts_module.html), [services](https://docs.ansible.com/projects/ansible/latest/collections/ansible/builtin/service_facts_module.html), [containers](https://docs.ansible.com/projects/ansible/latest/collections/community/docker/docker_host_info_module.html), [IPMI](https://docs.ansible.com/projects/ansible/latest/collections/community/general/ipmi_power_module.html), [MCP](https://docs.ansible.com/projects/vscode-ansible/mcp/)
- Teleport: [features by edition](https://goteleport.com/docs/feature-matrix/), [agents](https://goteleport.com/docs/reference/architecture/agents/),
  [without an agent](https://goteleport.com/docs/enroll-resources/server-access/openssh/openssh-agentless/),
  [recordings](https://goteleport.com/docs/reference/architecture/session-recording/), [desktops](https://goteleport.com/docs/enroll-resources/desktop-access/),
  [licence](https://goteleport.com/blog/teleport-community-license/), [repository](https://github.com/gravitational/teleport),
  [trusted clusters](https://goteleport.com/docs/reference/architecture/trustedclusters/), [web interface](https://goteleport.com/docs/connect-your-client/teleport-clients/web-ui/), [`tsh`](https://goteleport.com/docs/connect-your-client/teleport-clients/tsh/), [own SSH client](https://goteleport.com/docs/connect-your-client/third-party/vscode/), [access by label](https://goteleport.com/docs/enroll-resources/server-access/rbac/), [recordings of desktops](https://goteleport.com/docs/enroll-resources/desktop-access/reference/sessions/), [MCP](https://goteleport.com/docs/enroll-resources/mcp-access/)
- MeshCentral: [documentation](https://docs.meshcentral.com/), [guide](https://docs.meshcentral.com/meshcentral/), [design](https://docs.meshcentral.com/design/),
  [settings](https://github.com/Ylianst/MeshCentral/blob/master/meshcentral-config-schema.json), [versions](https://www.npmjs.com/package/meshcentral),
  [tabs of a device](https://docs.meshcentral.com/meshcentral/devicetabs/), [MeshCentral Router](https://docs.meshcentral.com/meshrouter/), [MeshCtrl](https://docs.meshcentral.com/meshctrl/), [Intel AMT](https://docs.meshcentral.com/intelamt/), [commands on several devices](https://github.com/Ylianst/MeshCentral/blob/master/meshuser.js), [installed programs](https://github.com/Ylianst/MeshCentral/blob/master/agents/meshcore.js)
- JumpServer: [repository](https://github.com/jumpserver/jumpserver), [architecture](https://www.jumpserver.com/docs/operations/architecture),
  [zones and gateways](https://www.jumpserver.com/docs/features/console/assets/zones), [connections](https://www.jumpserver.com/docs/features/workbench/web-terminal/asset-connection), [roles](https://www.jumpserver.com/docs/features/system-settings/general/roles),
  [accounts](https://www.jumpserver.com/docs/features/console/accounts), [command filter](https://www.jumpserver.com/docs/features/console/policies/acls/command-filter),
  [editions](https://www.jumpserver.com/docs/reference/compare-editions),
  [sessions and recordings](https://www.jumpserver.com/docs/features/audits/sessions/asset-sessions), [authorizations](https://www.jumpserver.com/docs/features/console/policies/authorizations), [commands on many assets](https://www.jumpserver.com/docs/features/workbench/job-center/adhoc), [playbooks](https://www.jumpserver.com/docs/features/workbench/job-center/jobs), [platforms](https://www.jumpserver.com/docs/features/system-settings/general/platforms), [MCP server](https://github.com/jumpserver/mcp)
- Monitoring: [Prometheus](https://prometheus.io/docs/introduction/overview/), [with Grafana](https://prometheus.io/docs/visualization/grafana/),
  [Zabbix](https://www.zabbix.com/documentation/current/en/manual/introduction/about)
