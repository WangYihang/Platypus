# How Platypus differs from other tools

Platypus is a server and an agent for each host, for looking after a group of hosts in the browser.

**It fits** if you

- have hosts behind NAT or a firewall and do not want to open ports to them,
- want terminals, files, inventory and alerts in one place, on a server of your own,
- share the hosts with a few people who should not all have the same rights.

**It does not fit** if you

- want to describe the state of many hosts in files and roll it out: take Ansible,
- may not install a program on the hosts that usually runs as root,
- need single sign-on, certificates for each person, or access to databases and Kubernetes that is checked and recorded,
- need a product with a long record or paid support.

What this page says about other products comes from their own documentation, read on
27 December 2026. The [addresses](#sources) are at the end. Platypus is described as of version 2.2.0.

## At a glance

| | Platypus | SSH | Ansible | Teleport | MeshCentral | JumpServer |
|---|---|---|---|---|---|---|
| Incoming connection to the host | Not needed: the agent connects to the server | Needed, also through a jump host | Needed, usually SSH | Not needed: its agent connects to the proxy | Not needed: its agent connects to the server | Needed, from the server or a gateway near the host |
| On the host | An agent, usually as root | The SSH service | No agent; Python for most modules | An agent, or OpenSSH set up for it | An agent, or none for SSH, RDP and VNC in its network | No agent: it uses SSH, RDP, VNC and others |
| Repeated configuration | Scripts by hand or on a schedule; no desired state | Your own scripts | What it is made for: playbooks with the desired state | Made for access | Made for remote control | Scripts and playbooks, also on a schedule |
| Terminal in the browser, recordings | Both | A program in your own terminal | A command line; AWX adds a web interface, but its releases are paused | Both | Both | Both |
| Remote desktop | RDP and VNC, off by default | – | – | Windows and Linux | Yes | RDP and VNC |
| Inventory, alerts, usage | All three; most of the inventory is for Linux only | What your scripts collect | Facts about a host while a playbook runs | A list of the resources, and audit events | Hardware and network; mail when a device connects or goes | A list of the assets with hardware; audits |
| Who may do what | Roles for each project, also for some hosts or as one user of the host | Accounts and keys on each host | The account it signs in with | Roles, and requests for more rights | Rights for each user and device group | Roles and authorizations; own roles in the paid edition |
| Licence | LGPL-3.0, no paid edition | BSD-style (OpenSSH) | GPL-3.0; Red Hat sells a platform around it | Source AGPL-3.0; the ready-made Community Edition is for companies with fewer than 100 employees and less than 10 million dollars of revenue; has a paid edition | Apache-2.0 | GPL-3.0, up to 5,000 assets; has a paid edition |
| Since, and by whom | Version 2: December 2026; one maintainer | 1999, OpenBSD project | 1.0 in 2013; more than 5,000 contributors, sponsored by Red Hat | 2015, a company | On npm since 2017; a community | 2014, a company (FIT2CLOUD) |

## Plain SSH

With keys, `tmux` and a few scripts, SSH needs no further server, and nothing new that has to be protected.

- **Use SSH when** you have a few hosts that you can reach, and few people sign in.
- **Use Platypus when** hosts cannot be reached from outside, or when you want to see what is on them, who did
  what, and what changed.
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
single sign-on. It only [forwards](port-forwarding.md) the port of a database, and does not record the queries.

- **Use Teleport when** access itself is the task: identities, short-lived rights, audits, many protocols.
- **Use Platypus when** the hosts are the task: what runs on them, what fails, what is out of date.
- **Both together:** people sign in to hosts through Teleport. In Platypus they get a
  [role](permissions.md#built-in-roles) that sees inventory and alerts and opens no terminals.

## MeshCentral

MeshCentral also has an agent that connects to your own server. It is made for remote control of computers, and can switch
machines with Intel AMT on and off without their operating system.

- **Use MeshCentral when** you help people at their Windows, macOS or Linux computers.
- **Use Platypus when** most hosts are Linux servers, and inventory, security checks and alerts count more than the desktop.
- **Both together:** MeshCentral for the workplaces, Platypus for the servers.

## JumpServer

JumpServer is a bastion host: people reach hosts, network devices, databases and Kubernetes through it, and it records the
sessions. It keeps the accounts of these systems and can reject commands. Platypus does neither.

- **Use JumpServer when** all access has to go through one controlled place with audits, or you have many network devices and databases.
- **Use Platypus when** the server cannot reach the hosts, or you want to know more about them than who signed in.
- **Both together:** as with Teleport, access through JumpServer, and inventory and alerts in Platypus.

## Monitoring

Prometheus with Grafana, and Zabbix, collect values of many kinds of systems, also of your own applications, and have rules
for alerts on any of them. Platypus records CPU, memory, disks and network of its hosts, with [fixed kinds of alert rules](alerts.md#rules). It does not
replace monitoring. It does not make backups either: it only [checks that they are there](inventory/health.md#backups).

## What to know about Platypus

- **It is young.** Version 2 came out in December 2026 and is a new program. One maintainer looks after it.
  [Only the latest minor release](../SECURITY.md#supported-versions) gets fixes.
- **Its server can run commands on every host.** Whoever controls it controls the hosts. Protect it like a jump host:
  [hardening](hardening.md).
- **Without the server there is no access** through Platypus. Keep a second way to important hosts.
- **Most of the inventory is for Linux only.** [Compatibility](https://platypus.overflow.host/platforms/) shows what works on Windows and macOS.
- **More than 1,000 hosts** have [not been measured](performance.md).

## Sources

- SSH: [ssh(1)](https://man.openbsd.org/ssh.1), [OpenSSH](https://www.openssh.org/), [its history](https://www.openssh.org/history.html)
- Ansible: [introduction](https://docs.ansible.com/projects/ansible/latest/getting_started/introduction.html),
  [requirements](https://docs.ansible.com/projects/ansible/latest/installation_guide/intro_installation.html),
  [batches](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_strategies.html),
  [facts](https://docs.ansible.com/projects/ansible/latest/playbook_guide/playbooks_vars_facts.html),
  [repository](https://github.com/ansible/ansible), [AWX](https://github.com/ansible/awx),
  [Red Hat's platform](https://www.redhat.com/en/technologies/management/ansible/pricing), [versions](https://pypi.org/project/ansible/#history)
- Teleport: [features by edition](https://goteleport.com/docs/feature-matrix/), [agents](https://goteleport.com/docs/reference/architecture/agents/),
  [without an agent](https://goteleport.com/docs/enroll-resources/server-access/openssh/openssh-agentless/),
  [recordings](https://goteleport.com/docs/reference/architecture/session-recording/), [desktops](https://goteleport.com/docs/enroll-resources/desktop-access/),
  [licence](https://goteleport.com/blog/teleport-community-license/), [repository](https://github.com/gravitational/teleport)
- MeshCentral: [documentation](https://docs.meshcentral.com/), [guide](https://docs.meshcentral.com/meshcentral/), [design](https://docs.meshcentral.com/design/),
  [views of a device](https://docs.meshcentral.com/meshcentral/devicetabs/), [rights](https://docs.meshcentral.com/meshctrl/),
  [settings](https://github.com/Ylianst/MeshCentral/blob/master/meshcentral-config-schema.json), [versions](https://www.npmjs.com/package/meshcentral)
- JumpServer: [repository](https://github.com/jumpserver/jumpserver), [architecture](https://www.jumpserver.com/docs/operations/architecture),
  [zones and gateways](https://www.jumpserver.com/docs/features/console/assets/zones), [connections](https://www.jumpserver.com/docs/features/workbench/web-terminal/asset-connection),
  [jobs](https://www.jumpserver.com/docs/features/workbench/job-center/jobs), [roles](https://www.jumpserver.com/docs/features/system-settings/general/roles),
  [accounts](https://www.jumpserver.com/docs/features/console/accounts), [command filter](https://www.jumpserver.com/docs/features/console/policies/acls/command-filter),
  [editions](https://www.jumpserver.com/docs/reference/compare-editions)
- Monitoring: [Prometheus](https://prometheus.io/docs/introduction/overview/), [with Grafana](https://prometheus.io/docs/visualization/grafana/),
  [Zabbix](https://www.zabbix.com/documentation/current/en/manual/introduction/about)
