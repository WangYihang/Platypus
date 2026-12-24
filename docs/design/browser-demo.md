# The demo in the browser: its world

The data of the demo on the website ([#666](https://github.com/WangYihang/Platypus/issues/666)). **Status: proposal.** The preview has part of it; the last column of the [table](#highlights) says which. How the demo is built is in `desktop/frontend/demo/README.md`.

One rule: everything follows from the hosts, people and events below. A deployment is in the command history, the changed files, the timeline, the logins and the recording, because all of them read the same event.

## The company

An online shop for bicycle parts, without a name: its domain is `example.com`. About twenty people work in an office with a warehouse in Amsterdam. The shop runs at a hosting company in Frankfurt, with a proxy in Singapore. A pickup point in São Paulo has one small computer behind a home router.

| Person | Role in the project | What they do |
|---|---|---|
| ada | Admin; the visitor is signed in as ada | Runs the hosts |
| ben | Operator | Develops the shop, deploys it |
| chloe | Viewer | Runs the warehouse, looks at the file server |

The preview signs ada in as an operator. As an admin, ada can also open the channels, members, roles and data collection.

## The hosts

| Host | System | Place | What it does | In the preview |
|---|---|---|---|---|
| web-01, web-02 | Ubuntu 24.04 | Frankfurt | nginx and the shop, in containers | yes |
| api-01 | Ubuntu 24.04 | Frankfurt | Orders, stock and a worker, in containers | yes |
| db-01 | Debian 12 | Frankfurt | PostgreSQL | yes |
| db-02 | Debian 12, a physical server | Amsterdam | Second PostgreSQL, on a RAID 1 | yes, as a virtual machine |
| files-01 | Debian 12 | Amsterdam | Shared files and their backup | yes |
| mail-01 | Rocky Linux 9 | Amsterdam | Mail | yes, as Debian |
| metrics-01 | Ubuntu 24.04 | Frankfurt | Prometheus | yes |
| ci-01 | Ubuntu 24.04 | Amsterdam | Builds; offline for three hours | yes |
| edge-01 | Alpine | Singapore | Proxy in front of the shop | yes, as Debian |
| pi-store | Raspberry Pi OS, arm64 | São Paulo | Label printer of the pickup point, behind NAT | no, edge-02 is in its place |
| win-office | Windows Server | Amsterdam | Accounting | no |
| mac-design | macOS | Amsterdam | Product pictures | no |

This drops cache-01, queue-01 and edge-02 of the preview. Windows and macOS have fewer pages than Linux; before they go in, each of their pages has to be looked at.

## What happened

Times are counted from the moment the page is opened, so the demo does not age. Weekdays and hours are those of each place.

| When | Event |
|---|---|
| 21 months ago | Before a migration, ada copies the shared files to `/srv/backup/old` on files-01. Nobody deletes the copy |
| 26 days ago | A disk of the RAID in db-02 fails |
| 9 days ago | ben deploys version 2.14.0 to web-01 and api-01. web-02 was being restarted and stays at 2.13.2 |
| 6 days ago | ada allows passwords for SSH on mail-01, for a phone that cannot use a key, and forgets it |
| Last Tuesday | ben changes the nginx configuration on web-01, in a recorded terminal session |
| Last two nights | An address tries passwords on mail-01, some 1,400 times. None is right |
| Last night, 02:30 | The backup on files-01 fails: the disk is full |
| 3 hours ago | ci-01 loses its connection |

## The stories

Each starts on the overview, can be found without help, and changes the pages when the visitor acts.

1. **The full disk.** Alert → usage → disk space or `du` → delete the old copy. The use falls from 99% to 69%, and the alert ends. *In the preview.*
2. **The failed backup.** Problem → service and its log ("No space left on device") → story 1 → start `backup.service` again. It succeeds, a new file is there and the problem is gone. *The preview has it in the terminal and in the services.*
3. **The failed logins.** Alert → logins of mail-01 → SSH check, which names the setting → change it in the file and reload `ssh`. The finding is gone after the next check.
4. **The old version.** Two hosts show different pages of the shop. A bulk command on `role=web` prints the version on each: web-02 has the old one. Comparing the two hosts shows the same. A bulk command on all hosts also fails on one and waits for ci-01.
5. **The missing disk.** Problem on db-02 → hardware shows the RAID with one of two disks. The visitor acknowledges the alert and leaves a note and a tag.

## Highlights

Taken from the first page and the features page of the website and from the navigation of the web UI. "Story" is one of the five above.

| Highlight | Where | Host and event | Now |
|---|---|---|---|
| Overview | Overview | All | yes |
| Map, globe, topology | Hosts | Four places; pi-store behind NAT | yes, without pi-store |
| Tags and notes | Hosts, a host's header | Story 5 | yes |
| Terminal | Every host | Stories 1 to 3 | yes, Linux |
| Recording and playback | Activity, Recordings | ben on web-01, last Tuesday | no |
| Files: preview, editing, upload | Files | files-01, the nginx files of web-01 | yes |
| Transfers | Activity, Transfers | An upload that waits, one that failed on the full disk | no |
| Resource usage | Usage | Shop hours on web-01; nightly peaks on db-01 | yes |
| Processes, services, logs, network | Host pages | All | yes, Linux |
| Disk space | Disk space | Story 1 | yes |
| Containers | Containers | web-01, web-02, api-01 | yes |
| Problems | Inventory, Problems | Stories 2 and 5 | the failed service only |
| Backups | Inventory, Backups | files-01 failed, db-01 good | no |
| Hardware | Hardware | db-02 | no |
| Alerts | Alerts | Stories 1 to 3 and 5; ci-01 offline | three of them |
| Alert rules and channels | Alerts | A chat and a ticket system, by their kind only | no |
| Bulk task | Hosts, Activity, Tasks | Story 4 | no |
| Compare two hosts | Inventory, Compare | web-01 and web-02 | no |
| Logins | Logins | Story 3 | no |
| SSH check | SSH | Story 3 | no |
| Security scan, passwords in files | Findings, Credential files | A password in the compose file of api-01 | no |
| Reachable ports, certificates | Network security | A certificate on edge-01 that ends in 12 days | no |
| Changed files | File integrity, File changes | `nginx.conf` on web-01, `sshd_config` on mail-01 | no |
| Timeline | Timeline | web-01, last Tuesday | no |
| Command history | History, Inventory search | The deployments of ben | no |
| Updates and vulnerabilities | Updates & trust | web-02; a CVE number only after checking that package and version fit | no |
| Packages, users, tasks, autostart, environment | Host pages | All Linux hosts | no |
| Git repositories, developer tools | Host pages | ci-01, web-01 | no |
| Inspections | Security, Inspections | A weekly check of all hosts | no |
| Machines without an agent | Inventory, Machines | Printer and camera in the warehouse | no |
| Report on a host | Report, Reports | files-01 | no |
| Port forwarding | Port forwarding | PostgreSQL on db-01; shown, not connected | no |
| Members and roles | Settings, Admin | ada, ben, chloe | no |
| Activity log | Activity, Events | All of the above | no |
| Plugins | Marketplace, a host's plugins | The signed plugins of the project | no |
| AI client | AI agents | The page to connect one; shown, not connected | no |

## What makes it believable

- **Numbers agree.** `df`, `du`, the pages and the alerts are computed from the same files.
- **Usage follows work.** Hours of a shop or an office, weekends, bursts, a job every hour, a backup at night. There is no peak in the night in which the backup failed.
- **Versions belong together.** Kernel, distribution, packages and dates are checked against the distribution before they go in. That check has not been done for the preview yet.
- **Addresses** are from the ranges for documentation, names from `example.com`.
- **Files** that a visitor is likely to open have readable content.
- **Size.** The data of a page is loaded with that page.

## To decide

1. Is the visitor an admin? Recommended: yes, otherwise channels, roles and data collection are closed.
2. Do Windows and macOS go in? Recommended: yes, with the pages that look complete.
